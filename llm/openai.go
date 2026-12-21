// SPDX-License-Identifier: AGPL-3.0-or-later

package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Debug logging.
//
// We write to a file rather than stderr because stderr in a TUI-driven
// terminal session interleaves with the UI's own draw calls and visibly
// corrupts the screen. Tail the file in another pane during diagnosis.
//
// Opt-in per app: call SetDebug with a path (e.g. from a --debug flag or
// a debug env var the app defines).
var (
	debugMu     sync.RWMutex
	debugWriter io.Writer = io.Discard
	// debugEnabled mirrors "debugWriter != io.Discard" as a lock-free
	// flag so hot paths (per-SSE-chunk, per-request-body) can skip the
	// fmt.Fprintf entirely — formatting a discarded line per token is
	// pure waste at local-model token rates.
	debugEnabled atomic.Bool
)

// SetDebug enables debug-log writing to `path`. Pass "" to disable.
// Idempotent and concurrency-safe; the previously opened log file (if
// any) is closed when the writer is replaced.
func SetDebug(path string) error {
	if path == "" {
		debugEnabled.Store(false)
		debugMu.Lock()
		closeDebugWriterLocked()
		debugWriter = io.Discard
		debugMu.Unlock()
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("mkdir %s: %w", filepath.Dir(path), err)
	}
	// debug.log captures full chat request bodies (system prompt, user
	// turns, tool args) — clamp the parent dir mode on every enable in
	// case it predates the 0700 tightening.
	_ = os.Chmod(filepath.Dir(path), 0o700)
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("open %s: %w", path, err)
	}
	debugMu.Lock()
	closeDebugWriterLocked()
	debugWriter = f
	debugMu.Unlock()
	debugEnabled.Store(true)
	return nil
}

// closeDebugWriterLocked closes the current debug writer if it is one
// SetDebug opened itself. Only files SetDebug opens are ever closed —
// io.Discard isn't an io.Closer, and os.Stderr is excluded defensively
// in case a future change routes debug output there. Caller must hold
// debugMu.
func closeDebugWriterLocked() {
	if c, ok := debugWriter.(io.Closer); ok && debugWriter != io.Writer(os.Stderr) {
		_ = c.Close()
	}
}

func debugLog() io.Writer {
	debugMu.RLock()
	defer debugMu.RUnlock()
	return debugWriter
}

// Debugf writes a formatted line to the debug log when debug logging is
// enabled (see SetDebug), and no-ops otherwise. It is the one-call form of the
// enabled-check + Fprintf(debugLog(), …) idiom, exported so out-of-package
// vendor adapters log through the same file without reimplementing the guard.
//
// The atomic flag is checked before taking the lock or formatting, so a
// disabled call is cheap. Note it is not free: the variadic args are still
// boxed into an []any at the call site. On genuinely per-token hot paths
// (per-SSE-chunk) prefer the explicit `if DebugEnabled()` guard to skip even
// that; for per-request logging Debugf is the right tool.
func Debugf(format string, args ...any) {
	if !debugEnabled.Load() {
		return
	}
	debugMu.RLock()
	w := debugWriter
	debugMu.RUnlock()
	fmt.Fprintf(w, format, args...)
}

// DebugEnabled reports whether debug logging is currently on. Exported for
// adapters that want to gate an expensive-to-format per-token log line the way
// OpenAIClient's SSE loop does, avoiding even the variadic boxing Debugf costs.
func DebugEnabled() bool { return debugEnabled.Load() }

// EventType identifies the kind of streaming event.
type EventType int

const (
	EventTextDelta EventType = iota
	EventReasoningDelta
	EventToolCallComplete
	// EventUsage carries provider-reported token counts for the turn
	// that's about to finish. Adapters emit at most one per Chat()
	// call, after the final content/tool-call events and before
	// EventDone. Consumers that don't track usage may safely ignore
	// it — Type checks default-fall-through.
	EventUsage
	EventDone
	EventError
)

// Event is a single item emitted by the streaming Chat loop.
//
// Usage is populated only when Type == EventUsage; for all other
// kinds it carries the zero value and should not be inspected.
type Event struct {
	Type      EventType
	Text      string
	ToolCalls []ToolCall
	Usage     MessageUsage
	Error     error
	// FinishReason is set only on EventDone. It carries the provider's
	// reported reason ("stop", "length", "tool_calls") plus two synthetic
	// values the OpenAI adapter raises itself: "repetition" when the loop
	// guard tripped and "stall" when the stream went silent past the
	// configured timeout. The agent uses it to drive auto-recovery; other
	// adapters leave it "" and recovery is a no-op for them.
	FinishReason string
	// Timings is set only on EventDone, and only by the OpenAI adapter. It
	// says where the time of the call went, for a person working out why
	// an answer was slow.
	Timings *Timings
}

// Timings is where the time of one streamed call went.
//
// FirstChunk and Elapsed are measured here, from when the request was sent.
// The rest is the server's own account, which llama.cpp gives in a
// "timings" object on its last chunk; Reported is false when the server gave
// none, and those fields are then zero.
type Timings struct {
	// FirstChunk is the wait for the first piece of the reply: loading the
	// model, waiting behind other requests at the server, and reading the
	// prompt. Zero when nothing arrived.
	FirstChunk time.Duration
	// Elapsed is the whole call, up to the end of the stream.
	Elapsed time.Duration

	Reported bool
	// PromptTokens were read for this call; CachedTokens were reused from
	// the server's cache and not read again.
	PromptTokens int
	CachedTokens int
	PromptTime   time.Duration
	// OutputTokens were written, reasoning included, in OutputTime.
	OutputTokens int
	OutputTime   time.Duration
}

// ErrFirstTokenTimeout matches, with errors.Is, the error for a server that
// sent no part of a reply within FirstTokenTimeout. The error itself is a
// *FirstTokenTimeoutError, which says how long that was.
var ErrFirstTokenTimeout = errors.New("the model server sent no reply")

// FirstTokenTimeoutError is the error for a call given up under
// FirstTokenTimeout.
type FirstTokenTimeoutError struct {
	Wait time.Duration
}

func (e *FirstTokenTimeoutError) Error() string {
	return fmt.Sprintf("%s in %s", ErrFirstTokenTimeout, e.Wait)
}

// Is makes errors.Is(err, ErrFirstTokenTimeout) hold.
func (e *FirstTokenTimeoutError) Is(target error) bool { return target == ErrFirstTokenTimeout }

// Finish-reason values the OpenAI adapter raises beyond the provider's
// own "stop" / "length" / "tool_calls". Kept as constants so the agent's
// recovery switch and the adapter stay in lockstep.
const (
	FinishLength     = "length"     // provider hit the max_tokens cap
	FinishRepetition = "repetition" // loop guard tripped mid-stream
	FinishStall      = "stall"      // no token for StallTimeout
	// FinishReasoningBudget: the model streamed more reasoning
	// (chain-of-thought) than ReasoningBudget without starting to act —
	// no answer text and no tool call. Aborted so the agent can nudge it
	// to commit instead of deliberating toward the max_tokens cap.
	FinishReasoningBudget = "reasoning_budget"
)

// ChatClient is the streaming-chat interface the agent and compaction
// loop use. *OpenAIClient is one production implementation (alongside
// other vendor adapters like *AnthropicClient); tests substitute a fake
// via the llmtest package.
type ChatClient interface {
	Chat(ctx context.Context, req ChatRequest) (<-chan Event, error)
}

// OpenAIClient wraps one OpenAI-compatible HTTP endpoint.
type OpenAIClient struct {
	Endpoint string
	APIKey   string
	Model    string

	// MaxTokens caps a single generation (sent as max_tokens / n_predict).
	// Zero means "send no cap" — the server's own default applies. The
	// hard backstop against runaway generation.
	MaxTokens int

	// Temperature, when non-nil, is applied to requests that don't set
	// their own. nil sends nothing, leaving the server's default. Note
	// ChatRequest marshals temperature with omitempty, so an explicit
	// 0 cannot reach the wire — a server-side default of 0 is the only
	// way to run fully greedy.
	Temperature *float64

	// StallTimeout aborts a stream that produces no token for this long.
	// Rate-independent by design: it fires on silence, not slowness, so
	// the same value works across a fast GPU and a slow large-context box.
	// Zero disables the watchdog.
	StallTimeout time.Duration

	// FirstTokenTimeout bounds the wait from sending a request to the first
	// piece of its reply, the one wait StallTimeout leaves open. Past it the
	// request is abandoned with ErrFirstTokenTimeout: as an error from Chat
	// when the server has not even begun its response, and as an EventError
	// when it began one and sent nothing in it, either way a
	// *FirstTokenTimeoutError. A server that has stopped answering otherwise
	// holds the call for ever.
	//
	// The wait includes loading a model and reading the whole prompt, and a
	// long prompt read again from the start can take minutes on a local
	// server, so it must be set well above the slowest healthy start. Zero,
	// the default, waits as long as it takes.
	FirstTokenTimeout time.Duration

	// LoopGuard enables mid-stream repetition detection — when the tail of
	// the output collapses into a short repeating cycle, the stream is
	// aborted with FinishRepetition so the agent can recover before the
	// max_tokens cap is even reached.
	LoopGuard bool

	// ReasoningBudget caps how many reasoning (chain-of-thought) runes a
	// model may stream before it starts acting — emitting answer text or a
	// tool call. Exceeding it aborts the stream with FinishReasoningBudget
	// so the agent can nudge the model to commit. Targets the local-model
	// failure mode where a reasoning model deliberates for minutes without
	// deciding. Zero disables it (the default); the novelty loop guard is
	// the primary defense and this is an opt-in hard backstop.
	ReasoningBudget int

	// HTTPClient is the transport used for both /chat/completions and
	// the recovery probe. nil means http.DefaultClient — production
	// leaves it unset; tests inject a custom RoundTripper to drive
	// retry/probe state transitions deterministically.
	HTTPClient *http.Client

	// ConnectHint, when non-empty, is appended to transport-failure
	// messages (ConnectError) so each app can point the user at its own
	// config ("check base_url in ~/.config/<app>/config.toml"). Purely
	// cosmetic; the error category and cause are unaffected.
	ConnectHint string

	// StatusRetries is the number of additional attempts after a
	// retryable HTTP-status response (429, 502, 503, 504). Zero — the
	// default — disables status retry: interactive apps want the error
	// surfaced immediately so the user can decide. Unattended daemons
	// set it to ride out a briefly busy or restarting server. The wait
	// honors the response's Retry-After header when present; without
	// one it falls back to the transport backoff schedule.
	StatusRetries int

	// StatusRetryMaxWait caps a single Retry-After-driven wait. Zero
	// means the 30s default. When a server demands a longer wait than
	// the cap, the APIError is surfaced instead of sleeping toward it —
	// a long Retry-After is the server saying "come back much later",
	// which the caller should decide about, not this loop.
	StatusRetryMaxWait time.Duration

	// RetryBackoff and ProbeInterval are test seams. Production leaves
	// both nil/zero and falls back to the package defaults
	// (retryBackoff / probeInterval). Tests use tight values so a full
	// retry-and-probe cycle finishes in milliseconds.
	RetryBackoff  func(attempt int) time.Duration
	ProbeInterval time.Duration

	// conn tracks the last-known transport state for this endpoint so
	// the TUI can render a "reconnecting / disconnected" indicator. Only
	// transport-class errors (DNS, refused, reset, timeout, …) move the
	// state — HTTP-status errors leave it Connected because TLS+TCP did
	// succeed.
	conn ConnTracker
}

func (c *OpenAIClient) httpClient() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return http.DefaultClient
}

// LLMConnState satisfies ConnStateReporter. Returning by value keeps the
// reader path lock-light — callers don't need to hold any reference to
// the tracker itself.
func (c *OpenAIClient) LLMConnState() ConnState { return c.conn.Get() }

// retryBackoff returns the wait between attempt N and attempt N+1. Two
// retries (500ms, 1.5s) cover the vast majority of transient blips —
// DHCP renews, restart of a local llama.cpp, momentary upstream 502s on
// a hosted API — without piling up wait time when the endpoint is
// genuinely down.
func retryBackoff(attempt int) time.Duration {
	switch attempt {
	case 0:
		return 500 * time.Millisecond
	case 1:
		return 1500 * time.Millisecond
	default:
		return 3 * time.Second
	}
}

// maxChatRetries is the number of *additional* attempts after the
// initial request fails on a transport error. Total request budget is
// maxChatRetries + 1.
const maxChatRetries = 2

// doChatRequest performs the HTTP request with transport-only retry.
// Non-transport errors (HTTP status, body marshal, context cancel) bypass
// the retry loop and surface immediately — only network-class failures
// are worth retrying.
func (c *OpenAIClient) doChatRequest(ctx context.Context, body []byte) (*http.Response, error) {
	var lastErr error
	for attempt := 0; attempt <= maxChatRetries; attempt++ {
		req, err := http.NewRequestWithContext(ctx, "POST", strings.TrimSuffix(c.Endpoint, "/")+"/chat/completions", bytes.NewReader(body))
		if err != nil {
			return nil, fmt.Errorf("create request: %w", err)
		}
		req.Header.Set("Content-Type", "application/json")
		if c.APIKey != "" {
			req.Header.Set("Authorization", "Bearer "+c.APIKey)
		}

		resp, err := c.httpClient().Do(req)
		if err == nil {
			return resp, nil
		}

		// User-cancellation isn't a transport problem — surface as-is so
		// callers using errors.Is(ctx.Err()) still match.
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}

		// Non-transport errors don't benefit from retry.
		if ClassifyTransportError(err) == "" {
			return nil, FriendlyHTTPError(c.Endpoint, c.ConnectHint, err)
		}

		lastErr = err
		// We're going to retry — surface that on the indicator before
		// the user-visible delay starts. Probe goroutine isn't spawned
		// here; that only happens once retries are exhausted.
		c.conn.Set(StateReconnecting)

		if attempt == maxChatRetries {
			break
		}
		backoff := retryBackoff
		if c.RetryBackoff != nil {
			backoff = c.RetryBackoff
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(backoff(attempt)):
		}
	}
	return nil, FriendlyHTTPError(c.Endpoint, c.ConnectHint, lastErr)
}

// retryableStatus reports whether a status code is worth re-attempting:
// rate limiting (429) and the gateway-transient trio (502/503/504). A
// 500 is excluded — providers use it for genuine request-triggered
// faults, where re-sending the same body just repeats the fault.
func retryableStatus(code int) bool {
	switch code {
	case http.StatusTooManyRequests, http.StatusBadGateway,
		http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

// doChatRequestRetryingStatus wraps doChatRequest with the opt-in
// HTTP-status retry loop (StatusRetries). It owns the whole
// response-or-APIError decision: a 2xx response is returned with its
// body open; any other status is drained (1 KiB cap), closed, and
// either retried or returned as *APIError. Transport errors pass
// through from doChatRequest (which has its own retry) untouched.
func (c *OpenAIClient) doChatRequestRetryingStatus(ctx context.Context, body []byte) (*http.Response, error) {
	for attempt := 0; ; attempt++ {
		resp, err := c.doChatRequest(ctx, body)
		if err != nil {
			return nil, err
		}

		// We got *some* HTTP response — TCP+TLS were healthy enough.
		// Even a 500 means the endpoint is reachable, so clear any
		// prior degraded state.
		c.conn.Set(StateConnected)

		if resp.StatusCode <= 299 {
			return resp, nil
		}

		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		retryAfter := parseRetryAfter(resp.Header)
		resp.Body.Close()
		apiErr := &APIError{
			StatusCode: resp.StatusCode,
			Body:       string(snippet),
			RetryAfter: retryAfter,
		}

		if attempt >= c.StatusRetries || !retryableStatus(resp.StatusCode) {
			return nil, apiErr
		}

		maxWait := c.StatusRetryMaxWait
		if maxWait == 0 {
			maxWait = 30 * time.Second
		}
		if retryAfter > maxWait {
			return nil, apiErr
		}
		wait := retryAfter
		if wait == 0 {
			backoff := retryBackoff
			if c.RetryBackoff != nil {
				backoff = c.RetryBackoff
			}
			wait = backoff(attempt)
		}
		Debugf("status retry %d/%d after HTTP %d, waiting %s\n", attempt+1, c.StatusRetries, resp.StatusCode, wait)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(wait):
		}
	}
}

// Chat sends a streaming chat completion request and yields events on the returned channel.
func (c *OpenAIClient) Chat(ctx context.Context, req ChatRequest) (<-chan Event, error) {
	req.Stream = true
	req.Model = c.Model
	req.Messages = FilterForRequest(req.Messages)
	if c.MaxTokens > 0 {
		req.MaxTokens = c.MaxTokens
	}
	if c.Temperature != nil && req.Temperature == 0 {
		req.Temperature = *c.Temperature
	}

	// Wrap with stream_options.include_usage=true so the provider sends
	// a trailing usage chunk we can translate to EventUsage. OpenAI and
	// vLLM honour this; servers that don't (some llama.cpp builds) treat
	// it as an unknown field and ignore it — we'll fall back to the
	// heuristic estimate on the agent side when no usage arrives.
	type streamOptions struct {
		IncludeUsage bool `json:"include_usage"`
	}
	wrapped := struct {
		ChatRequest
		StreamOptions streamOptions `json:"stream_options"`
	}{ChatRequest: req, StreamOptions: streamOptions{IncludeUsage: true}}

	data, err := json.Marshal(wrapped)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}
	Debugf("POST %s/chat/completions\nbody: %s\n", c.Endpoint, data)

	// noReply closes when FirstTokenTimeout passes with nothing received.
	// Until the response begins, the request's context is what stops the
	// wait; after that, the stream loop watches noReply itself, since a body
	// is not closed by every transport when its context ends.
	sent := time.Now()
	ctx, cancel := context.WithCancelCause(ctx)
	noReply := make(chan struct{})
	var timer *time.Timer
	if c.FirstTokenTimeout > 0 {
		timer = time.AfterFunc(c.FirstTokenTimeout, func() {
			close(noReply)
			cancel(ErrFirstTokenTimeout)
		})
	}
	timedOut := func() error {
		return &FirstTokenTimeoutError{Wait: c.FirstTokenTimeout}
	}

	resp, err := c.doChatRequestRetryingStatus(ctx, data)
	if err != nil {
		if timer != nil {
			timer.Stop()
		}
		cancel(nil)
		if errors.Is(context.Cause(ctx), ErrFirstTokenTimeout) {
			return nil, timedOut()
		}
		// All retries (if any) exhausted on a transport error: flip the
		// indicator to Disconnected and start the recovery probe so the
		// TUI clears the marker once the endpoint is back, even if the
		// user never sends another turn.
		if ClassifyTransportError(err) != "" {
			if c.conn.Set(StateDisconnected) != StateDisconnected {
				c.startRecoveryProbe()
			}
		}
		return nil, err
	}

	eventCh := make(chan Event, 32)

	go func() {
		defer close(eventCh)
		defer cancel(nil)
		defer resp.Body.Close()
		if timer != nil {
			defer timer.Stop()
		}

		acc := NewToolCallAccumulator()
		sseDone := make(chan []byte)
		var sseErr error
		go ParseSSE(resp.Body, sseDone, &sseErr)

		var detector *repetitionDetector
		if c.LoopGuard {
			detector = newRepetitionDetector()
		}

		var lastUsage *ChunkUsage
		var lastTimings *ChunkTimings
		var firstChunk time.Duration
		finishReason := ""

		// drainSSE lets ParseSSE finish any pending send and exit instead
		// of leaking. The parser is typically parked on `done <- data`
		// (with later chunks already buffered in its scanner), and the
		// deferred resp.Body.Close() does NOT unblock a channel send — so
		// every path that stops reading sseDone before it closes must
		// drain it.
		drainSSE := func() {
			go func() {
				for range sseDone {
				}
			}()
		}

		// abort tears down a stream we've decided to stop reading early
		// (stall watchdog, loop guard, or reasoning budget). Closing the
		// body unblocks ParseSSE's in-flight Read; draining sseDone lets it
		// finish any pending send and exit. First reason wins.
		aborted := false
		abort := func(reason string) {
			if aborted {
				return
			}
			aborted = true
			finishReason = reason
			resp.Body.Close()
			drainSSE()
		}

		// started flips once the first chunk arrives. The stall watchdog
		// only guards the gap BETWEEN chunks, never the initial wait — a
		// hybrid-attention model (Qwen3.6 etc.) re-prefills the whole
		// prompt each turn and at a high context fill that prefill can run
		// far longer than StallTimeout while emitting nothing. Arming
		// before the first token would kill those healthy turns. Prefill
		// can take as long as it takes; once we're decoding, a long
		// silence genuinely means hung. Rate-independent: keys off
		// inter-token silence, not throughput.
		started := false

		// reasoningRunes counts chain-of-thought emitted before the model
		// starts acting; acting flips true on the first content or tool-call
		// delta, after which the budget no longer applies (the thinking
		// phase is over and a long answer is legitimate).
		reasoningRunes := 0
		acting := false
	stream:
		for {
			var raw []byte
			var ok bool
			switch {
			case c.StallTimeout > 0 && started:
				timer := time.NewTimer(c.StallTimeout)
				select {
				case raw, ok = <-sseDone:
					timer.Stop()
				case <-timer.C:
					abort(FinishStall)
					break stream
				}
			case !started && timer != nil:
				select {
				case raw, ok = <-sseDone:
				case <-noReply:
				}
			default:
				raw, ok = <-sseDone
			}
			if !started && timer != nil && !timer.Stop() {
				// The limit passed before anything arrived, or as the
				// first chunk did. Either way the call is given up: its
				// context is already cancelled.
				resp.Body.Close()
				drainSSE()
				eventCh <- Event{Type: EventError, Error: timedOut()}
				return
			}
			if !ok {
				break
			}
			if !started {
				firstChunk = time.Since(sent)
			}
			started = true

			if debugEnabled.Load() {
				fmt.Fprintf(debugLog(), "sse: %s\n", raw)
			}
			var chunk ChatCompletionChunk
			if err := json.Unmarshal(raw, &chunk); err != nil {
				drainSSE()
				eventCh <- Event{Type: EventError, Error: fmt.Errorf("unmarshal chunk: %w", err)}
				return
			}

			for _, ch := range chunk.Choices {
				if ch.FinishReason != "" {
					finishReason = ch.FinishReason
				}
				delta := ch.Delta
				if delta.ReasoningContent != "" {
					eventCh <- Event{Type: EventReasoningDelta, Text: delta.ReasoningContent}
					if detector != nil && detector.addReasoning(delta.ReasoningContent) {
						abort(FinishRepetition)
						break stream
					}
					if c.ReasoningBudget > 0 && !acting {
						for range delta.ReasoningContent {
							reasoningRunes++
						}
						if reasoningRunes > c.ReasoningBudget {
							abort(FinishReasoningBudget)
							break stream
						}
					}
				}
				if delta.Content != "" {
					acting = true
					eventCh <- Event{Type: EventTextDelta, Text: delta.Content}
					if detector != nil && detector.add(delta.Content) {
						abort(FinishRepetition)
						break stream
					}
				}
				if len(delta.ToolCalls) > 0 {
					acting = true
					if err := acc.Merge(delta); err != nil {
						drainSSE()
						eventCh <- Event{Type: EventError, Error: fmt.Errorf("merge tool call: %w", err)}
						return
					}
				}
			}
			// OpenAI sends usage on the trailing chunk (Choices empty).
			// vLLM matches the shape; non-supporting servers leave Usage
			// nil and we silently fall back to heuristic on the agent
			// side.
			if chunk.Usage != nil {
				lastUsage = chunk.Usage
			}
			if chunk.Timings != nil {
				lastTimings = chunk.Timings
			}
		}

		// A scan/read error (truncated body, or a line past maxSSELineBytes)
		// must NOT masquerade as a clean finish — otherwise a partial
		// assistant message gets persisted as final. Skip when we tore the
		// stream down ourselves (abort closes resp.Body, which surfaces as a
		// read error that's expected, not a fault). The channel close
		// happens-after ParseSSE's write to sseErr, so reading it here is safe.
		if !aborted && sseErr != nil {
			eventCh <- Event{Type: EventError, Error: fmt.Errorf("sse stream: %w", sseErr)}
			return
		}

		// An aborted stream (stall / repetition / reasoning budget) may have
		// cut a tool call off mid-arguments. Finalizing it would hand the
		// agent a call with truncated JSON — and any tool call at all makes
		// agent.turn skip maybeRecover, so the abort reason would be
		// discarded and the corrupted call persisted into history. Drop the
		// partial instead: the turn reaches the agent with no tool calls and
		// goes through the designed retry-with-nudge recovery.
		if !aborted {
			if calls := acc.Finalize(); len(calls) > 0 {
				eventCh <- Event{Type: EventToolCallComplete, ToolCalls: calls}
				if finishReason == "" {
					finishReason = "tool_calls"
				}
			}
		}

		if lastUsage != nil {
			usage := MessageUsage{
				InputTokens:  lastUsage.PromptTokens,
				OutputTokens: lastUsage.CompletionTokens,
				TotalTokens:  lastUsage.TotalTokens,
			}
			// OpenAI counts cached_tokens as a sub-line of prompt_tokens
			// (not additive). Surface separately so downstream
			// observability can show cache hit ratio, but don't add to
			// TotalTokens — that would double-count.
			if lastUsage.PromptTokensDetails != nil {
				usage.CacheReadTokens = lastUsage.PromptTokensDetails.CachedTokens
			}
			eventCh <- Event{Type: EventUsage, Usage: usage}
		}

		timings := &Timings{FirstChunk: firstChunk, Elapsed: time.Since(sent)}
		if t := lastTimings; t != nil {
			timings.Reported = true
			timings.PromptTokens, timings.CachedTokens = t.PromptN, t.CacheN
			timings.PromptTime = msDuration(t.PromptMS)
			timings.OutputTokens = t.PredictedN
			timings.OutputTime = msDuration(t.PredictedMS)
		}
		eventCh <- Event{Type: EventDone, FinishReason: finishReason, Timings: timings}
	}()

	return eventCh, nil
}

// msDuration turns a server's count of milliseconds into a duration.
func msDuration(ms float64) time.Duration {
	return time.Duration(ms * float64(time.Millisecond))
}

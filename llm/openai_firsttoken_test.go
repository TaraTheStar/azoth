// SPDX-License-Identifier: AGPL-3.0-or-later

package llm

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// A server that never begins its response is given up on, and Chat says why.
func TestOpenAI_FirstTokenTimeoutBeforeHeaders(t *testing.T) {
	c := &OpenAIClient{Endpoint: "http://x", FirstTokenTimeout: 50 * time.Millisecond,
		HTTPClient: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			<-req.Context().Done()
			return nil, req.Context().Err()
		})}}

	start := time.Now()
	_, err := c.Chat(context.Background(), ChatRequest{Model: "m"})
	if !errors.Is(err, ErrFirstTokenTimeout) {
		t.Fatalf("err = %v, want ErrFirstTokenTimeout", err)
	}
	var te *FirstTokenTimeoutError
	if !errors.As(err, &te) || te.Wait != 50*time.Millisecond {
		t.Errorf("err = %#v, want a *FirstTokenTimeoutError saying 50ms", err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("took %s to give up", d)
	}
	if c.LLMConnState() != StateConnected {
		t.Errorf("a server that is slow to answer is not a lost connection: state %v", c.LLMConnState())
	}
}

// A response that begins and then sends nothing is given up on too, even
// when the transport does not close its body.
func TestOpenAI_FirstTokenTimeoutSilentBody(t *testing.T) {
	pr, pw := io.Pipe()
	defer pw.Close()
	c := &OpenAIClient{Endpoint: "http://x", FirstTokenTimeout: 50 * time.Millisecond,
		HTTPClient: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			hdr := make(http.Header)
			hdr.Set("Content-Type", "text/event-stream")
			return &http.Response{StatusCode: 200, Body: pr, Header: hdr}, nil
		})}}

	events, err := c.Chat(context.Background(), ChatRequest{Model: "m"})
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	got := make(chan []Event, 1)
	go func() { got <- drainEvents(events) }()
	select {
	case evs := <-got:
		last := evs[len(evs)-1]
		if last.Type != EventError || !errors.Is(last.Error, ErrFirstTokenTimeout) {
			t.Fatalf("last event = %+v, want an EventError wrapping ErrFirstTokenTimeout", last)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the stream was never given up on")
	}
}

// Once the first chunk is in, the limit is over: a long gap afterwards is
// StallTimeout's to judge, and with that off the reply finishes.
func TestOpenAI_FirstTokenTimeoutEndsAtFirstChunk(t *testing.T) {
	c := &OpenAIClient{Endpoint: "http://x", FirstTokenTimeout: 60 * time.Millisecond,
		HTTPClient: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			hdr := make(http.Header)
			hdr.Set("Content-Type", "text/event-stream")
			pr, pw := io.Pipe()
			go func() {
				_, _ = io.WriteString(pw, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"a\"}}]}\n\n")
				time.Sleep(150 * time.Millisecond)
				_, _ = io.WriteString(pw, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"b\"},\"finish_reason\":\"stop\"}]}\n\n")
				_, _ = io.WriteString(pw, "data: [DONE]\n\n")
				_ = pw.Close()
			}()
			return &http.Response{StatusCode: 200, Body: pr, Header: hdr}, nil
		})}}

	events, err := c.Chat(context.Background(), ChatRequest{Model: "m"})
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	var text strings.Builder
	var last Event
	for e := range events {
		if e.Type == EventError {
			t.Fatalf("error after the first chunk: %v", e.Error)
		}
		if e.Type == EventTextDelta {
			text.WriteString(e.Text)
		}
		last = e
	}
	if text.String() != "ab" || last.Type != EventDone || last.FinishReason != "stop" {
		t.Errorf("text %q, last %+v", text.String(), last)
	}
}

// The caller stopping the call is still the caller's cancellation, not a
// timeout.
func TestOpenAI_FirstTokenTimeoutKeepsCallerCancel(t *testing.T) {
	c := &OpenAIClient{Endpoint: "http://x", FirstTokenTimeout: time.Minute,
		HTTPClient: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			<-req.Context().Done()
			return nil, req.Context().Err()
		})}}
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(20*time.Millisecond, cancel)
	_, err := c.Chat(ctx, ChatRequest{Model: "m"})
	if !errors.Is(err, context.Canceled) || errors.Is(err, ErrFirstTokenTimeout) {
		t.Fatalf("err = %v, want context.Canceled only", err)
	}
}

// llama.cpp's own timings come out on EventDone beside what the client
// measured; a server that sends none leaves Reported false.
func TestOpenAI_TimingsOnDone(t *testing.T) {
	sse := strings.Join([]string{
		`data: {"choices":[{"index":0,"delta":{"content":"hi"}}]}`,
		`data: {"choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"timings":{"cache_n":900,"prompt_n":120,"prompt_ms":250.5,"predicted_n":40,"predicted_ms":1000,"predicted_per_second":40}}`,
		`data: [DONE]`,
		``,
	}, "\n\n")
	run := func(body string) *Timings {
		c := &OpenAIClient{Endpoint: "http://x", HTTPClient: &http.Client{Transport: roundTripFunc(
			func(req *http.Request) (*http.Response, error) { return sseResponse(body), nil })}}
		events, err := c.Chat(context.Background(), ChatRequest{Model: "m"})
		if err != nil {
			t.Fatalf("Chat: %v", err)
		}
		evs := drainEvents(events)
		done := evs[len(evs)-1]
		if done.Type != EventDone || done.Timings == nil {
			t.Fatalf("last event %+v carries no timings", done)
		}
		return done.Timings
	}

	got := run(sse)
	if !got.Reported || got.CachedTokens != 900 || got.PromptTokens != 120 || got.OutputTokens != 40 {
		t.Errorf("counts: %+v", got)
	}
	if got.PromptTime != 250500*time.Microsecond || got.OutputTime != time.Second {
		t.Errorf("times: prompt %s, output %s", got.PromptTime, got.OutputTime)
	}
	if got.FirstChunk <= 0 || got.Elapsed < got.FirstChunk {
		t.Errorf("measured: first %s, elapsed %s", got.FirstChunk, got.Elapsed)
	}

	plain := run("data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"hi\"}}]}\n\ndata: [DONE]\n\n")
	if plain.Reported || plain.PromptTokens != 0 {
		t.Errorf("no timings sent, got %+v", plain)
	}
}

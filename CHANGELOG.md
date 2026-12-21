# Changelog

All notable changes to azoth are recorded here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project
follows [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

Every release is an annotated tag whose message carries the same notes as
its entry below. Entries are written for the consumers, ensō,
familiar/grimoire and fintan among them, so anything that changes an import
path, a type name, or an egress/IPC behaviour is called out explicitly.

**Everything through v1.1.0 is retracted** (`retract [v0.1.0, v1.1.0]` in
`go.mod`): those tags carried a machine-specific absolute path inside a
test fixture, and the fix was a history rewrite rather than a patch.
v1.1.1 republishes v1.1.0's library content, scrubbed. Their tags no
longer exist in the repository; the entries below are reconstructed from
the module proxy and the rewritten history, kept for the record.

## [Unreleased]

## [1.3.0] — 2026-12-21

Feature release. Adds to `llm`; nothing is removed or renamed.

### Added

- **`llm.OpenAIClient.FirstTokenTimeout`** bounds the wait for the first
  piece of a reply, which `StallTimeout` leaves open. Past it the call ends
  with a `*llm.FirstTokenTimeoutError`, which matches the new
  `llm.ErrFirstTokenTimeout` and says how long it waited. Zero, the default,
  keeps the unbounded wait.
- **`llm.Event.Timings`** on `EventDone` from the OpenAI adapter: the wait
  for the first chunk and the whole call as measured by the client, and
  llama.cpp's own `timings` (tokens read, reused and written, and how long
  each took) when the server sends them. New wire type `llm.ChunkTimings`.

### Other

- Dependency bumps collected since v1.2.0, all via Dependabot:
  `aws-sdk-go-v2/config` 1.33.23 → 1.34.2,
  `aws-sdk-go-v2/service/bedrockruntime` 1.64.3 → 1.66.2,
  `google.golang.org/genai` 1.80.0 → 1.84.0, `modernc.org/sqlite` 1.63.0 →
  1.64.0, `golang.org/x/net` 0.64.0 → 0.65.0, `golang.org/x/crypto` 0.60.0 →
  0.62.0, `golang.org/x/text` 0.44.0 → 0.45.0, and the transitive AWS, Google
  Cloud, OpenTelemetry and gRPC packages. Dependabot now groups minor and
  patch bumps into one PR.

## [1.2.0] — 2026-12-16

Security release, and one behaviour change in `store`. Adds
`store.ErrNewerDatabase`; nothing is removed or renamed.

### Security

- **`golang.org/x/net` 0.62.0 → 0.64.0.** Fixes GO-2026-7051, excessive CPU
  in IDNA processing, reachable in v1.1.8 from `llm.OpenAIClient`, and
  GO-2026-7052.

### Changed

- **`store.Migrate` refuses a database newer than the program.** It used to
  skip the versions it did not know and return nil, so an older build ran
  against a schema it had never seen. It now returns the new
  `store.ErrNewerDatabase` and leaves the database alone. A consumer that is
  rolled back past a migration stops at start-up instead of running.

### Other

- Dependency bumps collected since v1.1.8, all via Dependabot:
  `aws-sdk-go-v2/config` 1.33.10 → 1.33.23,
  `aws-sdk-go-v2/service/bedrockruntime` 1.63.7 → 1.64.3,
  `golang.org/x/sys` 0.49.0 → 0.51.0, `google.golang.org/genai` 1.76.0 → 1.80.0,
  `modernc.org/sqlite` 1.61.0 → 1.63.0, and the transitive AWS, Google
  Cloud, OpenTelemetry and gRPC packages.

## [1.1.8] — 2026-10-31

Security release. No API change.

### Security

- **`golang.org/x/net` 0.58.0 → 0.62.0.** v1.1.7 pinned a version with
  five called HTTP/2 findings reachable from `llm.OpenAIClient.Chat` and the
  `netsec` error path — GO-2026-6603, GO-2026-6610, GO-2026-6611,
  GO-2026-6612, GO-2026-6617 — and two required-only `x/net/html` findings,
  GO-2026-6860 and GO-2026-6866. All are fixed at 0.62.0. Consumers that pin
  a higher `x/net` themselves were never affected; the module's own minimum
  now is not vulnerable either.

### Other

- Dependency bumps collected since v1.1.7, all via Dependabot:
  `anthropic-sdk-go` 1.76.0 → 1.84.0, `aws-sdk-go-v2/config` 1.33.6 → 1.33.10,
  `aws-sdk-go-v2/service/bedrockruntime` 1.63.1 → 1.63.7,
  `golang.org/x/sys` 0.48.0 → 0.49.0, `google.golang.org/genai` 1.71.0 → 1.76.0,
  `modernc.org/sqlite` 1.59.0 → 1.61.0, and the transitive AWS, Google
  Cloud, OpenTelemetry and gRPC packages.

## [1.1.7] — 2026-10-03

Bug fix. No API change.

### Fixed

- **`llm.Message` decodes the multimodal `content` array it encodes.** A
  message carrying `Parts` marshalled `content` as a block array that
  `UnmarshalJSON` rejected, so any JSON hop — ensō's host-proxied inference,
  a stored session — failed once an image or document entered the history.
  A leading text block decodes into `Content`, the rest into `Parts`.

## [1.1.6] — 2026-10-02

Dependency refresh. No API change.

### Other

- Dependency bumps collected since v1.1.5, all via Dependabot:
  `anthropic-sdk-go` 1.71.0 → 1.76.0, `aws-sdk-go-v2/config` 1.33.3 → 1.33.6,
  `aws-sdk-go-v2/service/bedrockruntime` 1.61.0 → 1.63.1,
  `golang.org/x/sys` 0.47.0 → 0.48.0, `modernc.org/sqlite` 1.58.0 → 1.59.0,
  and the transitive AWS SDK core packages.

## [1.1.5] — 2026-09-10

Security release. No API change.

### Security

- `golang.org/x/crypto` 0.52.0 → 0.56.0, closing the advisories carried
  indirectly through the AWS and Google SDKs, including GO-2026-6303,
  GO-2026-6354 and GO-2026-6355. GO-2026-5932 remains, with no fixed version
  published upstream yet.
- `google.golang.org/grpc` 1.82.1 → 1.83.2, via Dependabot's security group.
- `golang.org/x/net` 0.55.0 → 0.58.0.

### Other

- Dependency bumps collected since v1.1.4, all via Dependabot:
  `anthropic-sdk-go` 1.71.0, `google.golang.org/genai` 1.71.0,
  `modernc.org/sqlite` 1.58.0, `aws-sdk-go-v2/config` 1.33.3,
  `aws-sdk-go-v2/service/bedrockruntime` 1.61.0, OpenTelemetry 1.44.0, and
  the transitive AWS and Google SDK core packages.

## [1.1.4] — 2026-08-22

Docs only. No API or behavior change, so consumers need not re-pin.

### Documentation

- `llm` and the three cloud backends had no package comment, so they rendered
  with a blank synopsis on pkg.go.dev — the four packages a newcomer arrives
  at first. Adds those plus five compiled examples on `llm`'s entry points.
- README states the license as an invitation, not a caveat.

### Other

- Dependency bumps collected since v1.1.3, all via Dependabot:
  `anthropic-sdk-go`, `google.golang.org/genai` 1.68.0,
  `aws-sdk-go-v2/config`, `aws-sdk-go-v2/service/bedrockruntime`.

## [1.1.3] — 2026-08-01

Security release. No API change.

### Security

- `golang.org/x/text` 0.36.0 → 0.40.0. GO-2026-5970 was reachable from
  `llm/openai.go`'s chat path — every consumer's request reaches
  `norm.Form` through `http.Client.Do` — so this is callable, not merely
  present in the graph. Lands azoth on the version its consumers already
  use.
- `golang.org/x/crypto` 0.50.0 → 0.52.0, closing thirteen advisories
  carried indirectly through the AWS and Google SDKs.
- `golang.org/x/net` 0.53.0 → 0.55.0.

### Other

- Dependency bumps collected since v1.1.1, all via Dependabot:
  `golang.org/x/sys` 0.47.0, `golang.org/x/sync` 0.22.0 (via `go mod
  tidy`), `modernc.org/sqlite` 1.55.0, `anthropic-sdk-go` 1.61.0,
  `aws-sdk-go-v2/service/bedrockruntime` 1.56.2, `aws-sdk-go-v2/config`
  1.32.32, and the transitive AWS SDK core packages.
- Lineage repair: v1.1.2 was cut on a pull-request branch and is not
  reachable from `main` (it lacks the `x/sys` 0.47.0 bump that merged
  alongside it). This tag sits on `main` and its content is a superset, so
  `main` describes itself correctly again from here.

## [1.1.2] — 2026-07-23

### Changed

- `go.mod` declares `retract [v0.1.0, v1.1.0]`, so `go list -m -versions`
  and `go get` stop offering the pre-scrub line. No code change.

> Not reachable from `main` — see the lineage note under v1.1.3. Prefer
> v1.1.3.

## [1.1.1] — 2026-07-23

Republication of v1.1.0 with the offending test fixture path scrubbed.
Library content is otherwise identical to v1.1.0 — no API or behaviour
change between the two.

## 1.1.0 — 2026-07-23 — retracted

Three additions, each extracted from a place where two consumers had
independently duplicated it.

### Added

- `netsec.Dialer` / `netsec.GuardedClient` / `netsec.DeniedError` — the
  resolve-check-pin dial path that turns `IsDeniedIP` into an enforcing
  dialer. Refuses if any resolved address is denied, then dials the vetted
  IP literals in order, so DNS cannot rebind between check and connect.
  `Exempt` is the operator-configured opt-out seam; `DeniedError` lets a
  caller reword the refusal with app-specific remediation. `GuardedClient`
  wraps a no-exemptions `Dialer` in a ready `*http.Client`.
- `ipc` — length-prefixed `{kind, body}` `Envelope` framing (`Pack` /
  `Write` / `Read`, 8 MiB cap, truncated-frame detection) plus
  `CheckPeerUID`, the unix-socket `SO_PEERCRED` admission check (no-op off
  Linux). Apps keep their own typed `Kind` vocabulary and adapt at the
  seam; only the byte-level framing is shared.
- `llm/llmtest.Call(id, name, args)` — compact tool-call literal
  constructor for scripted-mock tests.

### Changed

- `golang.org/x/sys` is promoted from indirect to a direct dependency
  (required by `ipc`'s peercred path).

### Other

- CI (gofmt / vet / test with read-only workflow permissions), weekly
  Dependabot for gomod and github-actions, and a `SECURITY.md` scoped to
  the library's packages.
- Dependency bumps: `google.golang.org/genai` 1.65.0,
  `anthropic-sdk-go` 1.59.0, `modernc.org/sqlite` 1.54.0,
  `aws-sdk-go-v2/service/bedrockruntime` 1.56.0.
- README records why prefix-gated config env-expansion was evaluated for
  sharing and held back (common threat model, divergent integration).

## 1.0.0 — 2026-07-22 — retracted

API freeze. Pure rename plus documentation — no dependency or behaviour
change.

### Changed

- **Breaking.** Cloud clients take package-qualified names:
  `AnthropicClient` → `anthropic.Client`, `AnthropicBedrockClient` →
  `anthropic.BedrockClient`, `AnthropicVertexClient` →
  `anthropic.VertexClient`, `BedrockClient` → `bedrock.Client`,
  `VertexClient` → `vertex.Client`. Inside `llm/anthropic` the SDK import
  is aliased to `anthropicsdk` so the vendor's own `anthropic.Client`
  never reads ambiguously against ours.
- README promotes `netsec` and `tools` out of "Planned" (both shipped),
  documents the `llm/{anthropic,bedrock,vertex}` backends and their
  SDK-isolation design, and records the bus skip under "not shared".

## 0.6.1 — 2026-07-22 — retracted

### Security

- `google.golang.org/grpc` → v1.82.1 (CVE fix), reached transitively
  through the Vertex backend.

## 0.6.0 — 2026-07-22 — retracted

### Added

- `llm/anthropic` — direct Messages API, plus the anthropic-bedrock and
  anthropic-vertex routing variants (all `anthropic-sdk-go` based).
- `llm/bedrock` — native Converse API (`aws bedrockruntime`).
- `llm/vertex` — Gemini generate-content (`google genai`).

  Subpackages, not `llm` proper, so the three heavy cloud SDKs stay out of
  the dependency graph of consumers that import only `azoth/llm`: `go list
  -deps ./llm` pulls none of them, and each subpackage pulls only its own
  SDK.

## 0.5.0 — 2026-07-22 — retracted

### Added

- `tools` — the shared tool contract, generic over each app's request
  context: `Tool[Ctx]`, `Result`, `ResultMeta`, and a goroutine-safe
  `Registry[Ctx]` (`Register` / `Unregister` / `Get` / `List` / `Filter` /
  `Without` / `ToolDefs`) whose `ToolDefs` is memoized and name-sorted for
  prompt-prefix-cache stability. Opt-in helpers: typed arg extractors
  (`StrArg` / `IntArg` / `FloatArg` / `BoolArg` and `Opt` variants) with a
  typed `ArgError`, JSON-schema builders, and an `MCPTool` adapter shape.
  Imports only `azoth/llm` — no new external dependencies.

### Changed

- **Breaking.** `llm` exports the transport machinery out-of-package
  adapters lean on: `connTracker` → `ConnTracker` (methods `Get` / `Set` /
  `ClaimProbe` / `ReleaseProbe`; fields stay unexported and `OpenAIClient`
  embeds the exported type), plus `ClassifyTransportError`,
  `FriendlyHTTPError`, `Debugf`, and `DebugEnabled`.

## 0.4.0 — 2026-07-22 — retracted

### Added

- `netsec.IsDeniedIP` — the address-class classification deciding whether
  a model-supplied name may become an outbound TCP connection, extracted
  from the copies in two consumers so a newly recognised dangerous range
  closes on every egress path at once. Covers loopback, RFC1918 and
  RFC4193 ULA, link-local including cloud metadata, multicast,
  unspecified, CGNAT 100.64/10, 0.0.0.0/8, and broadcast; nil fails
  closed. Resolve-and-pin stays per-app at this point — it carries
  application-specific policy.

## 0.3.0 — 2026-07-22 — retracted

### Added

- `store` — `Open` creates the parent directory 0700 (clamping a looser
  pre-existing one), opens the pure-Go modernc driver with the standard
  WAL / foreign_keys / busy_timeout pragmas, pings, and returns a raw
  `*sql.DB`. `Migrate` applies embedded `NNNN_name.sql` files newer than
  `PRAGMA user_version` in ascending numeric order, each body plus its
  version bump in one transaction; duplicate versions and non-numeric
  prefixes are rejected. Takes an `fs.FS`, so the runner is
  `fstest`-testable. Schema-agnostic by design: each app keeps its own
  wrapper, query surface, and migrations tree.
- First external dependency: `modernc.org/sqlite` (pure Go, no cgo).

## 0.2.0 — 2026-07-22 — retracted

### Added

- `paths` — XDG base-directory resolver bound to one application name that
  suffixes every base dir; each helper honours the matching `XDG_*` env
  var first and falls back to the spec default under `$HOME`.
  `ConfigDir` / `DataDir` / `StateDir` / `RuntimeDir`. `RuntimeDir`'s
  behaviour when `$XDG_RUNTIME_DIR` is unset — which the spec leaves to
  the application — is selectable: `FallbackToState` (default) or
  `FallbackToTemp` (`$TMPDIR/<app>-<uid>`). An empty `Layout.App` is a
  hard error, never a silent app-less XDG path.

## 0.1.0 — 2026-07-22 — retracted

Initial extraction of ensō's OpenAI-compatible LLM client.

### Added

- `llm` — SSE streaming chat with truncated-stream detection, streamed
  tool-call reassembly with deterministic synthesized IDs, transport-only
  retry with backoff, categorized network errors, `Retry-After`-aware API
  errors, stall watchdog, mid-stream repetition guard, recovery of tool
  calls leaked into assistant text or the reasoning channel,
  connection-state tracking with a background recovery probe, and usage
  reporting.
- `llm.Stream` — an `iter.Seq2` surface over any `ChatClient`,
  cancel-and-drain safe on early break, alongside the channel-based
  `Chat`.
- `ConnectError.Hint`, fed by `OpenAIClient.ConnectHint`, so each app
  supplies its own config-path remediation text.
- `Complete(ctx, client, req)` — stream internally, return collected text
  and usage; rejects tool calls as misuse rather than dropping them.
- `Pool` (FIFO direct hand-off with queue timeout) and `PooledClient`,
  which wraps any `ChatClient` so each `Chat` holds a slot until its event
  stream closes.
- `OpenAIClient.StatusRetries` / `StatusRetryMaxWait` — bounded retry of
  429/502/503/504 honouring `Retry-After` (capped, default 30s; over-cap
  surfaces the `APIError` instead of sleeping). 500 is deliberately
  excluded. Off by default, so interactive apps keep fail-fast behaviour.
- `OpenAIClient.Temperature *float64` — per-client default applied to
  requests that don't set their own; nil sends nothing.
- `ToolCall.Function` gets a named `FunctionCall` type so downstream code
  can write tool-call literals.
- `llm/llmtest` — programmable `ChatClient` mock: scheduled `Script`
  turns, recorded `Calls`, and `NewT` for leftover-script assertions.

[Unreleased]: https://github.com/TaraTheStar/azoth/compare/v1.3.0...HEAD
[1.3.0]: https://github.com/TaraTheStar/azoth/releases/tag/v1.3.0
[1.2.0]: https://github.com/TaraTheStar/azoth/releases/tag/v1.2.0
[1.1.8]: https://github.com/TaraTheStar/azoth/releases/tag/v1.1.8
[1.1.7]: https://github.com/TaraTheStar/azoth/releases/tag/v1.1.7
[1.1.6]: https://github.com/TaraTheStar/azoth/releases/tag/v1.1.6
[1.1.5]: https://github.com/TaraTheStar/azoth/releases/tag/v1.1.5
[1.1.4]: https://github.com/TaraTheStar/azoth/releases/tag/v1.1.4
[1.1.3]: https://github.com/TaraTheStar/azoth/releases/tag/v1.1.3
[1.1.2]: https://github.com/TaraTheStar/azoth/releases/tag/v1.1.2
[1.1.1]: https://github.com/TaraTheStar/azoth/releases/tag/v1.1.1

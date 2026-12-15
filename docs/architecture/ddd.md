# 4-Layer Hexagonal Clean DDD Architecture

`llm2zeta` adopts the same inward-pointing 4-layer Hexagonal Clean DDD architecture used in `teamie`, scaled cleanly for a single-module stateless Go service and reusable Go library.

## Dependency Graph

```text
cmd/llm2zeta/main.go ──► internal/adapter/{http,cli} ──► internal/app ──► internal/domain ◄── internal/infra/{upstream,config,observability,service}
                                                                                ▲
pkg/llm2zeta ───────────────────────────────────────────────────────────────────┘
```

## Layer Contracts

1. **`internal/domain`** (Zero external dependencies):
   - Holds core domain models (`CompletionRequest`, `CompletionResult`, `Protocol`, `Zeta1Prompt`, `UpstreamRequest`, `UpstreamResponse`), coded `*domain.Error`, Zeta1 prompt parsing/formatting/rebuilding, output sanitization, IP policy (`IsPublicIP`), and outbound port interfaces (`UpstreamClient`, `Observer`).
   - Allowed imports: **Go standard library only**.

2. **`internal/app`** (Pure orchestration):
   - Implements `CompletionService`: validates requests, enforces bounded concurrency with context-aware admission, converts inbound requests to upstream payloads via `domain`, calls `domain.UpstreamClient`, cleans model output, and emits structured boundary telemetry through `domain.Observer`.
   - Allowed imports: **Go standard library + `internal/domain` only**.

3. **`internal/adapter`** (Inbound driving adapters):
   - `internal/adapter/http`: `net/http` handlers (`/v1/completions`, `/healthz`, `/readyz`, `/version`), gzip decoding, request body caps, constant-time bearer auth, W3C trace propagation hooks, error mapping, and graceful shutdown drain.
   - `internal/adapter/cli`: Subcommands (`serve`, `init`, `check`, `zed-config`, `service`, `version`) delegating configuration, runtime wiring, and OS service hooks through injected callbacks/factories.
   - Forbidden imports: `internal/infra/*`.

4. **`internal/infra`** (Outbound driven adapters & technical mechanisms):
   - `internal/infra/upstream`: Concrete HTTP adapters for `completions`, `messages`, `responses`, and `chat_completions`, plus DNS-pinned SSRF-safe transport.
   - `internal/infra/config`: Layered configuration loader (`CLI Flags > Env > YAML > Defaults`).
   - `internal/infra/observability`: Native Zap + `ecszap` structured logger with redaction policy hook, W3C Trace Context manager, and optional loopback-only `pprof`.
   - `internal/infra/service`: Per-user background daemon installer and controller for macOS `LaunchAgent` and Linux `systemd --user`.
   - Forbidden imports: `internal/app`, `internal/adapter/*`.

5. **`pkg/llm2zeta`** (Public Go package facade):
   - Thin, stable public wrapper exposing `Config`, `NewHandler`, `NewServer`, and pure Zeta helper functions without exposing `internal/` packages.

## Automated Architecture Enforcement

- `internal/arch_test.go` parses every non-test Go file's imports via `go/parser` and fails `go test` on any layer violation or flat non-test file in `internal/`.
- `ops/check-architecture.sh` independently validates `go list` dependency graphs across all layers in CI and local `make check-arch`.

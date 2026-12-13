# llm2zeta engineering instructions

- Keep `llm2zeta` lightweight, stateless, and usable both as an importable Go package (`github.com/zzqDeco/llm2zeta/pkg/llm2zeta`) and as a standalone single-binary HTTP service (`cmd/llm2zeta`). Use Go standard library `net/http` for HTTP transport without introducing heavyweight web frameworks.
- Enforce the 4-layer Hexagonal Clean DDD structure under `internal/`: `cmd/llm2zeta/main.go -> internal/adapter -> internal/app -> internal/domain <- internal/infra`.
  - `internal/domain` must import Go standard library only.
  - `internal/app` must import Go standard library and `internal/domain` only.
  - `internal/adapter` must never import `internal/infra`.
  - `internal/infra` must never import `internal/app` or `internal/adapter`.
  - Flat non-test `.go` files directly inside `internal/` are forbidden; keep `internal/arch_test.go` and `ops/check-architecture.sh` green at all times.
- `main` is the only ongoing development branch. `release/vMAJOR.MINOR.PATCH` branches and `vMAJOR.MINOR.PATCH` tags are permanent immutable archives—never rewrite, force-push, append to, or delete them. Fixes require a new version cut from checked `main`.
- Read `docs/contracts/http-v1.md` before modifying inbound Zed `/v1/completions` or upstream protocol (`completions`, `messages`, `responses`, `chat_completions`) contracts.
- Propagate request context cancellation from inbound HTTP connections straight to outbound upstream calls so superseded Zed keystrokes immediately abort in-flight inference.
- Application logging uses native Zap and the official `ecszap` encoder through `internal/infra/observability` with W3C Trace Context propagation (without requiring an external exporter).
- Log only stable boundary events, integer nanosecond durations, opaque request/trace IDs, protocol/model metadata, byte/token counts, HTTP status codes, and safe diagnostic codes/fingerprints. **Never log** source code excerpts, user diffs, Zeta prompts, model completions, API keys, `Authorization` / `x-api-key` headers, raw provider URLs, or unrestricted structs.
- Never commit API keys, `.env` files, local YAML configs containing credentials, private keys, or `.runtime/` artifacts.
- Outbound upstream HTTP transport disables automatic redirects and supports DNS-pinned public-IP SSRF enforcement (`allow_private_upstream=false` for remote deployments; `true` allowed explicitly for local Ollama/llama.cpp/vLLM workflows). Inbound authentication uses constant-time comparison when configured.
- Meaningful tests must exercise Zeta1 prompt parsing/rebuilding, output sanitization, all four upstream protocol adapters, request cancellation propagation, SSRF blocking, inbound auth, graceful drain, and strict log redaction. CI never calls live external model providers automatically; keep live model acceptance explicitly opt-in (`llm2zeta check --probe` or `LLM2ZETA_REAL_MODEL_ACCEPTANCE=1`).

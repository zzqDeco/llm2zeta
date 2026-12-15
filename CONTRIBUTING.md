# Contributing to llm2zeta

Before changing behavior or wire contracts, read:
- [`AGENTS.md`](AGENTS.md) — non-negotiable engineering and security invariants
- [`docs/architecture/overview.md`](docs/architecture/overview.md) — system topology and data flow
- [`docs/architecture/ddd.md`](docs/architecture/ddd.md) — 4-layer Hexagonal Clean DDD rules
- [`docs/architecture/logging.md`](docs/architecture/logging.md) — ECS logging, trace correlation, and strict redaction
- [`docs/contracts/http-v1.md`](docs/contracts/http-v1.md) — Zed inbound and upstream outbound wire contracts

---

## 1. 4-Layer Hexagonal Clean DDD Rules

`llm2zeta` follows the inward dependency rule:

```text
cmd/llm2zeta/main.go ──► internal/adapter/{http,cli} ──► internal/app ──► internal/domain ◄── internal/infra/{upstream,config,observability,service}
```

| Layer | Responsibility | Allowed Imports |
| :--- | :--- | :--- |
| `internal/domain/` | Value objects, Zeta1 prompt parsing/formatting, output sanitization, coded `*domain.Error`, IP policy, and outbound port interfaces (`UpstreamClient`, `Logger`) | **Go standard library only** |
| `internal/app/` | Use-case orchestration (`CompletionService`), bounded concurrency limiter, context cancellation propagation | **Go standard library + `internal/domain` only** |
| `internal/adapter/` | Inbound `net/http` handlers/middleware and CLI commands | `internal/app`, `internal/domain` (and stdlib; **never imports `internal/infra`**) |
| `internal/infra/` | Outbound HTTP protocol adapters (`completions`, `messages`, `responses`, `chat_completions`), config loader, ECS Zap observability & loopback `pprof` | `internal/domain` and infrastructure packages (**never imports `internal/app` or `internal/adapter`**) |
| `pkg/llm2zeta/` | Stable public Go library facade for embedding `llm2zeta` as a Go package | Composes `internal/*` without exposing internal types |

- **No Flat Legacy Files**: `internal/` may contain only `{domain,app,adapter,infra}` subdirectories and test files (`arch_test.go`, `integration_test.go`).
- **Automated Architecture Gates**: Both `internal/arch_test.go` (AST import inspection) and `ops/check-architecture.sh` (`go list` verification) fail CI on any layer boundary violation.

---

## 2. Observability & Secret Hygiene

- Configure structured ECS logging once via `internal/infra/observability` (Zap + official `ecszap` encoder + W3C Trace Context).
- **Strict Redaction**: Never log prompts, code excerpts, diffs, completions, API keys, auth headers, or raw provider URLs. Redaction policy tests verify actual `ecszap` output.
- **No Committed Secrets**: Never commit `.env`, `llm2zeta.yaml`, credentials, or `.runtime/` files.

---

## 3. Local Verification Matrix

A build, unit tests, mock integration tests, and live provider probes are distinct claims—report the exact checks you ran:

```sh
# 1. Architecture & static checks
make check-arch
go vet ./...

# 2. Race-enabled unit, architecture, redaction, SSRF, and protocol integration tests
go test -race -v ./...

# 3. Binary build
make build

# 4. Delivery manifest & Compose security checks
make check-ops
```

Opt-in live upstream verification (never executed automatically in CI):

```sh
LLM2ZETA_PROTOCOL=messages \
  LLM2ZETA_UPSTREAM_URL="https://api.example.com/v1/messages" \
  LLM2ZETA_MODEL="your-model" \
  LLM2ZETA_API_KEY="sk-..." \
  ./bin/llm2zeta check --probe
```

---

## 4. Branching, Pull Requests & Immutable Releases

1. **Trunk-Based Development**: `main` is the only ongoing development branch. Open focused `feat/*`, `fix/*`, or `refactor/*` pull requests targeting `main` and ensure all CI checks pass before squash-merging.
2. **Immutable Releases**: Cut releases by pushing a newly created `release/vMAJOR.MINOR.PATCH` branch from the exact verified `main` commit. Published `release/v*` branches and `v*` tags are permanent archives—never delete, force-push, or append commits to them. Any fix requires merging to `main` and cutting a new version.

---

## 5. License

`llm2zeta` is licensed under the [MIT License](LICENSE).

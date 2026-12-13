# Architecture Overview

`llm2zeta` is a lightweight, stateless Go package and HTTP service bridging **Zed Editor's native Edit Prediction (`open_ai_compatible_api` `/v1/completions`)** to any upstream LLM protocol:

- OpenAI Legacy Completions (`POST .../v1/completions`)
- Anthropic Messages (`POST .../v1/messages`)
- OpenAI Responses (`POST .../v1/responses`)
- OpenAI Chat Completions (`POST .../v1/chat/completions`)

## System Topology

```mermaid
flowchart LR
  Zed["Zed Editor (open_ai_compatible_api)"] -->|"POST /v1/completions"| HTTP["internal/adapter/http (net/http)"]
  HTTP -->|"Auth, Gzip, Size Limit, Drain"| App["internal/app.CompletionService"]
  App -->|"Parse/Rebuild Zeta Prompt & Clean Output"| Domain["internal/domain (Pure Stdlib)"]
  App -->|"UpstreamClient Port"| Upstream["internal/infra/upstream"]

  Upstream -->|"completions"| C["/v1/completions"]
  Upstream -->|"messages"| M["/v1/messages"]
  Upstream -->|"responses"| R["/v1/responses"]
  Upstream -->|"chat_completions"| CC["/v1/chat/completions"]
```

## Key Design Decisions

1. **Pure `net/http` & Embeddable Go Package**:
   - External Go services can import `github.com/zzqDeco/llm2zeta/pkg/llm2zeta` and mount `http.Handler` directly into any standard router (`http.ServeMux`, Chi, Gin, Echo, Hertz adapters) or call pure Zeta prompt helpers directly.
2. **Request Cancellation Propagation**:
   - Zed cancels superseded edit prediction requests aggressively while typing. `llm2zeta` propagates `r.Context()` directly into outbound upstream HTTP calls so cancelled requests terminate immediately.
3. **Thinking / Reasoning Suppression for Low Latency**:
   - Modern reasoning models default to extended thinking when called via `/v1/messages` or `/v1/chat/completions`, adding seconds of latency unsuitable for inline autocomplete. `llm2zeta` defaults `disable_thinking=true` (and supports optional `reasoning_effort` for `/v1/responses`) to deliver fast, direct code completions.
4. **Dual-Mode Network Safety**:
   - Outbound HTTP disables automatic redirects and supports DNS-pinned public unicast IP checks (`allow_private_upstream=false`) to prevent SSRF on remote deployments, while permitting `allow_private_upstream=true` locally for Ollama, llama.cpp, or LAN vLLM servers.
5. **Graceful Readiness Drain**:
   - On `SIGTERM` / `SIGINT`, `/readyz` immediately transitions to `503 Service Unavailable` while active requests drain within a bounded grace window.

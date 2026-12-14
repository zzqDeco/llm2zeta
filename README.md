# llm2zeta

**Lightweight Go package and HTTP bridge connecting Zed Editor's native Edit Predictions (`open_ai_compatible_api` `/v1/completions`) to modern LLM APIs (`/v1/completions`, Anthropic `/v1/messages`, OpenAI `/v1/responses`, and `/v1/chat/completions`).**

[![Go 1.24](https://img.shields.io/badge/Go-1.24-00ADD8?logo=go&logoColor=white)](go.mod)
[![License: MIT](https://img.shields.io/badge/License-MIT-0f766e)](LICENSE)

---

## Why llm2zeta

Zed's built-in custom edit prediction provider (`edit_predictions.provider = "open_ai_compatible_api"`) only sends OpenAI legacy **`POST /v1/completions`** requests—yet most modern cloud LLM providers and coding plans only expose **`/v1/messages`**, **`/v1/responses`**, or **`/v1/chat/completions`** (often with extended thinking enabled by default, which adds unacceptable latency for inline Tab completions).

`llm2zeta` bridges this gap with a tiny, zero-framework Go binary and embeddable Go package:

- **Zeta1-Aware Prompt Translation**: Detects Zed's `prompt_format: "zeta"` prompts, splits `User Edits` and `User Excerpt`, and rebuilds strict editable-region instructions for chat/messages/responses models (falling back cleanly for raw FIM/Zeta2 prompts).
- **Low-Latency First**: Propagates client cancellations directly to upstream HTTP calls, defaults `disable_thinking=true` on `/v1/messages`, and supports `reasoning_effort` on `/v1/responses`.
- **Clean Output Sanitization**: Strips leaked `<think>...</think>` blocks, accidental Markdown code fences, commentary, and `<|user_cursor_is_here|>` markers while preserving exact indentation and `<|editable_region_start|>...<|editable_region_end|>` boundaries.
- **Zero-Leak Observability & Security**: Native Zap + `ecszap` structured JSON logs with strict prompt/secret redaction, W3C Trace Context propagation, optional constant-time Bearer inbound auth, and DNS-pinned SSRF protection for remote deployments.
- **Run Anywhere**: Single static binary, Go library (`github.com/zzqDeco/llm2zeta/pkg/llm2zeta`), Docker/Compose, systemd, or macOS LaunchAgent.

---

## Architecture

```mermaid
flowchart LR
  Zed["Zed Editor (open_ai_compatible_api)"] -->|"POST /v1/completions"| HTTP["internal/adapter/http (net/http)"]
  HTTP -->|"Auth, Gzip, Drain"| App["internal/app (CompletionService)"]
  App -->|"Zeta1 Parse / Rebuild & Clean"| Domain["internal/domain (Pure Stdlib)"]
  App -->|"UpstreamClient Port"| Infra["internal/infra/upstream"]

  Infra -->|"completions"| C["/v1/completions"]
  Infra -->|"messages"| M["/v1/messages"]
  Infra -->|"responses"| R["/v1/responses"]
  Infra -->|"chat_completions"| CC["/v1/chat/completions"]
```

Structured under `teamie`-aligned **4-layer Hexagonal Clean DDD** (`internal/{domain,app,adapter,infra}`) enforced by AST tests ([internal/arch_test.go](internal/arch_test.go)) and [ops/check-architecture.sh](ops/check-architecture.sh).

---

## Quick Start (Local)

### 1. Install or Build

```sh
go install github.com/zzqDeco/llm2zeta/cmd/llm2zeta@latest
# or build locally
make build
```

### 2. Start the Bridge

```sh
# Example 1: Anthropic Messages (or Volcengine Ark / Aliyun compatible /v1/messages)
LLM2ZETA_API_KEY="$ANTHROPIC_API_KEY" \
./bin/llm2zeta serve \
  --listen 127.0.0.1:8787 \
  --protocol messages \
  --upstream-url https://api.anthropic.com/v1/messages \
  --model claude-haiku-4-5

# Example 2: OpenAI Responses API
LLM2ZETA_API_KEY="$OPENAI_API_KEY" \
./bin/llm2zeta serve \
  --protocol responses \
  --upstream-url https://api.openai.com/v1/responses \
  --model gpt-4.1-mini

# Example 3: Local Ollama / llama.cpp / vLLM (/v1/completions passthrough)
./bin/llm2zeta serve \
  --protocol completions \
  --upstream-url http://127.0.0.1:11434/v1/completions \
  --model qwen2.5-coder:7b
```

Or persist settings in `~/.config/llm2zeta/config.yaml` (see [deploy/config.example.yaml](deploy/config.example.yaml)) and run:

```sh
./bin/llm2zeta check --probe   # verify config + test one live synthetic Zeta1 edit
./bin/llm2zeta serve
```

### 3. Configure Zed (`~/.config/zed/settings.json`)

Print a ready-to-paste snippet with `./bin/llm2zeta zed-config`, or add:

```json
{
  "edit_predictions": {
    "mode": "eager",
    "provider": "open_ai_compatible_api",
    "open_ai_compatible_api": {
      "api_url": "http://127.0.0.1:8787/v1/completions",
      "model": "deepseek-v4.1-flash",
      "prompt_format": "zeta",
      "max_output_tokens": 256,
      "prediction_debounce": 200
    }
  }
}
```

---

## Remote Self-Hosting

When exposing `llm2zeta` remotely, set `LLM2ZETA_INBOUND_API_KEY` and place HTTPS in front (e.g. Caddy, Nginx, Tailscale, or Cloudflare Tunnel). Non-loopback bindings automatically enforce DNS-pinned public-IP SSRF protection (`allow_private_upstream=false`).

```sh
cp deploy/.env.example deploy/.env
# edit deploy/.env with LLM2ZETA_PROTOCOL, LLM2ZETA_UPSTREAM_URL, LLM2ZETA_MODEL, LLM2ZETA_API_KEY, LLM2ZETA_INBOUND_API_KEY
docker compose -f deploy/compose.yaml --env-file deploy/.env up -d
```

See [deploy/Caddyfile.example](deploy/Caddyfile.example), [deploy/local/llm2zeta.service](deploy/local/llm2zeta.service), and [deploy/local/com.llm2zeta.agent.plist](deploy/local/com.llm2zeta.agent.plist) for turnkey reverse-proxy and background daemon templates.

---

## Use as a Go Package

```go
package main

import (
	"log"
	"net/http"
	"os"

	"github.com/zzqDeco/llm2zeta/pkg/llm2zeta"
)

func main() {
	handler, err := llm2zeta.NewHandler(llm2zeta.Config{
		Protocol:    llm2zeta.ProtocolMessages,
		UpstreamURL: "https://api.anthropic.com/v1/messages",
		Model:       "claude-haiku-4-5",
		ForceModel:  true,
		APIKey:      os.Getenv("ANTHROPIC_API_KEY"),
	})
	if err != nil {
		log.Fatal(err)
	}
	log.Fatal(http.ListenAndServe("127.0.0.1:8787", handler))
}
```

Pure Zeta1 helpers (`llm2zeta.FormatZeta1Prompt`, `llm2zeta.ParseZeta1Prompt`, `llm2zeta.CleanZeta1Output`) are also exported directly from `pkg/llm2zeta`.

---

## Development & Verification

```sh
make verify
```

Runs `ops/check-architecture.sh`, `go vet ./...`, `go test -race -v ./...`, `go build`, `python3 ops/test_manifest.py`, and `bash ops/check-compose.sh`. See [CONTRIBUTING.md](CONTRIBUTING.md) and [ops/README.md](ops/README.md) for engineering invariants, ECS log inspection, and immutable `release/v*` publishing.

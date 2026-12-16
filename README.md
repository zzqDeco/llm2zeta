<div align="center">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/hero-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="docs/assets/hero-light.svg">
  <img alt="llm2zeta — Zed Edit Predictions to Modern LLM Wire Protocols" src="docs/assets/hero-light.svg" width="880">
</picture>

<br/>

<p>
  <strong>A lightweight Go package and standalone <code>net/http</code> bridge connecting Zed Editor's native Edit Predictions<br/>
  (<code>POST /v1/completions</code>) to modern LLM wire protocols.</strong>
</p>

<p>
  <a href="https://github.com/zzqDeco/llm2zeta/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/zzqDeco/llm2zeta/ci.yml?branch=main&style=flat-square&label=CI" alt="CI"></a>
  <a href="https://github.com/zzqDeco/llm2zeta/releases"><img src="https://img.shields.io/github/v/release/zzqDeco/llm2zeta?style=flat-square&color=0284c7" alt="Release"></a>
  <a href="https://pkg.go.dev/github.com/zzqDeco/llm2zeta/pkg/llm2zeta"><img src="https://img.shields.io/badge/pkg.go.dev-reference-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go Reference"></a>
  <a href="go.mod"><img src="https://img.shields.io/badge/Go-1.24-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go 1.24"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-0d9488?style=flat-square" alt="License: MIT"></a>
</p>

<p>
  <a href="#why-llm2zeta">Why llm2zeta</a> &nbsp;·&nbsp;
  <a href="#supported-protocols">Protocols</a> &nbsp;·&nbsp;
  <a href="#quick-start">Quick Start</a> &nbsp;·&nbsp;
  <a href="#configuration">Configuration</a> &nbsp;·&nbsp;
  <a href="#self-hosting">Self-Hosting</a> &nbsp;·&nbsp;
  <a href="#go-package">Go Package</a> &nbsp;·&nbsp;
  <a href="#architecture">Architecture</a>
</p>

</div>

---

## Why llm2zeta

Zed's custom edit prediction provider (`edit_predictions.provider = "open_ai_compatible_api"`) only sends legacy OpenAI **`POST /v1/completions`** requests carrying Zeta1 prompts (`prompt_format: "zeta"`). Modern LLM endpoints, however, commonly expose **`/v1/messages`**, **`/v1/responses`**, or **`/v1/chat/completions`**—and often enable extended thinking or wrap code in Markdown fences and commentary that break inline Tab predictions and hurt latency.

`llm2zeta` closes that protocol gap without heavy frameworks or external dependencies. Run it as a tiny static binary on localhost, self-host it behind TLS for remote use, or embed it directly into any Go HTTP server.

<table>
<tr>
<td width="50%" valign="top">

**Protocol Translation**
Translates Zed's `/v1/completions` into `/v1/messages`, `/v1/responses`, `/v1/chat/completions`, or raw `/v1/completions` passthrough with automatic URL normalization.

</td>
<td width="50%" valign="top">

**Zeta1 Prompt & Output Hygiene**
Parses `### User Edits:` and `### User Excerpt:` safely (line-anchored against diff literals), rebuilds strict editable-region instructions, and strips `<think>` blocks, Markdown fences, trailing prose, and cursor markers while preserving indentation.

</td>
</tr>
<tr>
<td width="50%" valign="top">

**Tuned for Tab-Completion Latency**
Propagates inbound HTTP cancellations straight to upstream calls the instant a new keystroke arrives, defaults `disable_thinking=true` on `messages`, supports `reasoning_effort`, and bounds concurrency queue waits.

</td>
<td width="50%" valign="top">

**Zero-Leak Observability & Security**
Structured ECS JSON logs (Zap + `ecszap`) with strict redaction of prompts, completions, secrets, and error payloads; W3C Trace Context propagation; optional constant-time Bearer inbound auth; and DNS-pinned SSRF protection.

</td>
</tr>
</table>

---

## Supported Protocols

`llm2zeta` is organized purely around **wire protocols**. Any compatible endpoint—remote HTTPS or local loopback—works out of the box.

| Protocol (`--protocol`) | Canonical Path | Default Auth (`auth_mode: auto`) | Request Mapping | Latency Controls | Usage Telemetry |
| :--- | :--- | :--- | :--- | :--- | :--- |
| **`messages`** | `/v1/messages` | `x-api-key` + `anthropic-version` | Zeta1 → `system` + `messages[user]`, `stop_sequences` | `disable_thinking` (default `true`) | `input`, `output`, `cache_read`, `cache_creation` |
| **`responses`** | `/v1/responses` | `Authorization: Bearer` | Zeta1 → `instructions` + `input`, `store: false` | `reasoning_effort` (`none` / `minimal` / `low`) | `input`, `output`, `total`, `cached_tokens` |
| **`chat_completions`** | `/v1/chat/completions` | `Authorization: Bearer` | Zeta1 → `messages: [system, user]`, `stop` | `reasoning_effort` (optional) | `prompt`, `completion`, `total`, `cached_tokens` |
| **`completions`** | `/v1/completions` | `Authorization: Bearer` *(or `none`)* | Direct passthrough (`prompt`, `stop`, `max_tokens`) | Native Zeta1 / FIM passthrough | `prompt`, `completion`, `total` |

> [!TIP]
> **Endpoint & Auth Auto-Resolution**
> Pass either a base URL (`https://api.example.com` or `https://api.example.com/v1`) or a full endpoint URL (`https://api.example.com/v1/messages`)—`llm2zeta` appends the canonical suffix without duplicating `/v1` and infers `--protocol` from recognized path suffixes. Override header conventions anytime with `--auth-mode auto | bearer | x-api-key | none`.

### Protocol Examples

#### 1. `messages` (`/v1/messages`)

```sh
LLM2ZETA_API_KEY="your-upstream-key" \
llm2zeta serve \
  --protocol messages \
  --upstream-url https://api.example.com/v1/messages \
  --model your-model \
  --disable-thinking=true
```

#### 2. `responses` (`/v1/responses`)

```sh
LLM2ZETA_API_KEY="your-upstream-key" \
llm2zeta serve \
  --protocol responses \
  --upstream-url https://api.example.com/v1/responses \
  --model your-model \
  --reasoning-effort minimal
```

#### 3. `chat_completions` (`/v1/chat/completions`)

```sh
LLM2ZETA_API_KEY="your-upstream-key" \
llm2zeta serve \
  --protocol chat_completions \
  --upstream-url https://api.example.com/v1/chat/completions \
  --model your-model
```

#### 4. `completions` (`/v1/completions` passthrough)

```sh
llm2zeta serve \
  --protocol completions \
  --upstream-url http://127.0.0.1:11434/v1/completions \
  --model your-local-model \
  --auth-mode none
```

<details>
<summary><strong>Equivalent YAML configuration examples by protocol</strong></summary>

Copy [deploy/config.example.yaml](deploy/config.example.yaml) to `~/.config/llm2zeta/config.yaml` (`chmod 600`) and adjust `protocol`, `upstream_url`, and `model`:

```yaml
# ~/.config/llm2zeta/config.yaml
listen: 127.0.0.1:8787
protocol: messages                           # messages | responses | chat_completions | completions
upstream_url: https://api.example.com/v1/messages
model: your-model
force_model: true

api_key: ${LLM2ZETA_API_KEY}                 # strict ${ENV_VAR} expansion; bare $ is never altered
auth_mode: auto                              # auto | bearer | x-api-key | none
anthropic_version: "2023-06-01"              # used by messages protocol

max_tokens: 256
disable_thinking: true                       # used by messages protocol
# reasoning_effort: minimal                  # optional for responses / chat_completions
upstream_timeout: 15s
max_concurrency: 8
log_level: info
```

</details>

---

## Quick Start

### 1. Install

| Method | Command |
| :--- | :--- |
| **Homebrew** *(recommended)* | `brew install zzqDeco/tap/llm2zeta` |
| **Prebuilt binary** | Download `darwin`/`linux` (`arm64`/`amd64`) + `SHA256SUMS` from [GitHub Releases](https://github.com/zzqDeco/llm2zeta/releases) |
| **Go toolchain** | `go install github.com/zzqDeco/llm2zeta/cmd/llm2zeta@latest` |
| **Container image** | `docker pull ghcr.io/zzqdeco/llm2zeta:latest` *(multi-arch `amd64`/`arm64`)* |
| **Build from source** | `make build` *(outputs `./bin/llm2zeta`)* |

### 2. Initialize, Validate & Start

Generate a protocol-specific config file (`~/.config/llm2zeta/config.yaml`, mode `0600`), verify it with a live synthetic Zeta1 probe, and start the bridge:

```sh
# Generate a config tailored to your upstream wire protocol
llm2zeta init \
  --protocol messages \
  --upstream-url https://api.example.com/v1/messages \
  --model your-model

# Validate merged config and send one synthetic Zeta1 edit prediction
export LLM2ZETA_API_KEY="your-upstream-key"
llm2zeta check --probe

# Start in the foreground — or install as a persistent background daemon
llm2zeta serve
# llm2zeta service install
```

### 3. Configure Zed

Print a ready-to-paste snippet derived from your active config:

```sh
llm2zeta zed-config
```

Add the output to `~/.config/zed/settings.json`:

```json
{
  "edit_predictions": {
    "mode": "eager",
    "provider": "open_ai_compatible_api",
    "open_ai_compatible_api": {
      "api_url": "http://127.0.0.1:8787/v1/completions",
      "model": "your-model",
      "prompt_format": "zeta",
      "max_output_tokens": 256,
      "prediction_debounce": 200
    }
  }
}
```

> [!NOTE]
> When `force_model: true` (the default), `llm2zeta` always forwards your configured upstream `model`, so Zed's `model` field can be any display name (or `"zeta"` when using `prompt_format: "infer"`).

---

## Configuration

Settings merge in strict precedence order: **`CLI flags` > `Environment variables` > `YAML config file` > `Safe defaults`**.

When `--config` / `-c` is omitted, `llm2zeta` checks `$LLM2ZETA_CONFIG`, `./llm2zeta.yaml`, `./llm2zeta.yml`, `$XDG_CONFIG_HOME/llm2zeta/config.yaml`, and `~/.config/llm2zeta/config.yaml`. YAML files support strict `${ENV_VAR}` placeholder expansion without altering bare `$` characters.

<details>
<summary><strong>CLI Subcommands</strong></summary>

| Command | Purpose |
| :--- | :--- |
| `llm2zeta [serve] [flags]` | Start the HTTP bridge server (default subcommand) |
| `llm2zeta init [flags]` | Generate a protocol-specific YAML config (`0600`, `--output -` to preview) |
| `llm2zeta check [flags]` | Validate configuration; add `--probe` to send one live synthetic Zeta1 completion |
| `llm2zeta zed-config [flags]` | Print a ready-to-paste `~/.config/zed/settings.json` snippet |
| `llm2zeta service <action>` | Install, inspect, restart, or uninstall macOS LaunchAgent / Linux `systemd --user` service |
| `llm2zeta version` | Print build version and commit SHA |

</details>

<details>
<summary><strong>Full Configuration Reference (YAML, Environment Variables &amp; CLI Flags)</strong></summary>

| YAML Key | Environment Variable | CLI Flag | Default | Description |
| :--- | :--- | :--- | :--- | :--- |
| `listen` | `LLM2ZETA_LISTEN` (`PORT`) | `--listen` | `127.0.0.1:8787` | HTTP bind address |
| `inbound_api_key` | `LLM2ZETA_INBOUND_API_KEY` | `--inbound-api-key` | *(empty)* | Optional constant-time Bearer key required on `/v1/completions` |
| `protocol` | `LLM2ZETA_PROTOCOL` | `--protocol` | *(inferred from URL)* | `messages`, `responses`, `chat_completions`, or `completions` |
| `upstream_url` | `LLM2ZETA_UPSTREAM_URL` | `--upstream-url` | *(required)* | Upstream base URL or full endpoint URL |
| `model` | `LLM2ZETA_MODEL` | `--model` | *(optional)* | Default upstream model identifier |
| `force_model` | `LLM2ZETA_FORCE_MODEL` | `--force-model` | `true` | Always forward configured `model` instead of Zed's `model` field |
| `api_key` | `LLM2ZETA_API_KEY` | `--api-key` | *(empty)* | Upstream API credential |
| `auth_mode` | `LLM2ZETA_AUTH_MODE` | `--auth-mode` | `auto` | `auto`, `bearer`, `x-api-key`, or `none` |
| `anthropic_version` | `LLM2ZETA_ANTHROPIC_VERSION` | `--anthropic-version` | `2023-06-01` | `anthropic-version` header for `messages` |
| `extra_headers` | *(YAML only)* | *(YAML only)* | *(empty)* | Extra upstream headers (protected transport headers are blocked) |
| `system_prompt` / `_file` | `LLM2ZETA_SYSTEM_PROMPT` / `_FILE` | `--system-prompt-file` | *(built-in Zeta1 prompt)* | Custom instruction system prompt for non-completions protocols |
| `max_tokens` | `LLM2ZETA_MAX_TOKENS` | `--max-tokens` | `512` | Default max output tokens when omitted by client |
| `max_allowed_tokens` | `LLM2ZETA_MAX_ALLOWED_TOKENS` | `--max-allowed-tokens` | `4096` | Upper bound clamped on client `max_tokens` |
| `temperature` | `LLM2ZETA_TEMPERATURE` | `--temperature` | *(unset)* | Optional default sampling temperature (`0`–`2`) |
| `disable_thinking` | `LLM2ZETA_DISABLE_THINKING` | `--disable-thinking` | `true` | Sends `thinking: {"type":"disabled"}` on `messages` |
| `reasoning_effort` | `LLM2ZETA_REASONING_EFFORT` | `--reasoning-effort` | *(empty)* | Optional reasoning effort for `responses` / `chat_completions` |
| `upstream_timeout` | `LLM2ZETA_UPSTREAM_TIMEOUT` | `--timeout` | `15s` | End-to-end per-request timeout (including queue wait) |
| `max_concurrency` | `LLM2ZETA_MAX_CONCURRENCY` | `--max-concurrency` | `8` | Max concurrent in-flight upstream calls (`0` = unbounded) |
| `max_body_bytes` | `LLM2ZETA_MAX_BODY_BYTES` | `--max-body-bytes` | `2097152` (2 MiB) | Max inbound JSON / gzip-decompressed request size |
| `drain_grace` | `LLM2ZETA_DRAIN_GRACE` | `--drain-grace` | `2s` | Grace period after `/readyz` flips to `503` on shutdown |
| `allow_private_upstream` | `LLM2ZETA_ALLOW_PRIVATE_UPSTREAM` | `--allow-private-upstream` | `true` (loopback) / `false` (remote) | Controls DNS-pinned SSRF guard on private/loopback upstream IPs |
| `log_level` | `LLM2ZETA_LOG_LEVEL` (`LOG_LEVEL`) | `--log-level` | `info` | `debug`, `info`, `warn`, or `error` |
| `environment` | `LLM2ZETA_ENV` | `--env` | `local` | `service.environment` ECS log label |
| `pprof_addr` | `LLM2ZETA_PPROF_ADDR` (`PPROF_ADDR`) | `--pprof-addr` | *(disabled)* | Optional loopback-only guarded `pprof` address (e.g. `127.0.0.1:6060`) |

</details>

<details>
<summary><strong>HTTP Endpoints &amp; Operational Probes</strong></summary>

| Route | Method | Behavior |
| :--- | :--- | :--- |
| `/v1/completions` *(alias `/completions`)* | `POST` | Zed edit prediction endpoint; supports bounded `gzip`, rejects `stream: true` (`400`), enforces optional Bearer auth (`401`) |
| `/healthz` | `GET` | Liveness probe → `200 {"status":"ok"}` |
| `/readyz` | `GET` | Readiness probe → `200 {"status":"ready"}`, switches to `503` during graceful shutdown drain |
| `/version` | `GET` | Build metadata → `200 {"version","sha","protocol","model"}` |

See [docs/contracts/http-v1.md](docs/contracts/http-v1.md) for full request/response schemas and error status codes.

</details>

---

## Self-Hosting

### Local Background Daemons

Manage a persistent per-user background daemon on **macOS (`LaunchAgent`)** and **Linux (`systemd --user`)** directly from the CLI:

```sh
llm2zeta service install --dry-run   # preview generated plist / systemd unit
llm2zeta service install             # validate config, install, and start on login
llm2zeta service status              # check running state and log path
llm2zeta service restart             # reload after config edit or binary upgrade
llm2zeta service uninstall           # stop and remove the user service
```

- **macOS**: installs `~/Library/LaunchAgents/com.llm2zeta.agent.plist` (`ProcessType: Interactive` to avoid App Nap throttling) with redacted logs in `~/Library/Logs/llm2zeta/stderr.log`.
- **Linux**: installs `~/.config/systemd/user/llm2zeta.service` (`NoNewPrivileges=true`, `PrivateTmp=true`) with logs via `journalctl --user -u llm2zeta.service -f`.
- Manual templates are also available in [deploy/local/com.llm2zeta.agent.plist](deploy/local/com.llm2zeta.agent.plist) and [deploy/local/llm2zeta.service](deploy/local/llm2zeta.service).

### Remote Deployment (Docker Compose + Reverse Proxy)

When exposing `llm2zeta` beyond loopback:

1. **Enable inbound auth**: set `LLM2ZETA_INBOUND_API_KEY` on the server and export `ZED_OPEN_AI_COMPATIBLE_EDIT_PREDICTION_API_KEY` for Zed.
2. **Terminate TLS in front**: place Caddy ([deploy/Caddyfile.example](deploy/Caddyfile.example)), Nginx, or a private tunnel in front of `127.0.0.1:8787`.
3. **SSRF protection is automatic**: binding to a non-loopback address automatically defaults `allow_private_upstream=false`, enforcing DNS-pinned public-IP validation and disabling HTTP redirects.

```sh
cp deploy/.env.example deploy/.env
# Configure LLM2ZETA_PROTOCOL, LLM2ZETA_UPSTREAM_URL, LLM2ZETA_MODEL, LLM2ZETA_API_KEY, LLM2ZETA_INBOUND_API_KEY
docker compose -f deploy/compose.yaml --env-file deploy/.env up -d
```

The Compose stack runs the distroless image read-only (`cap_drop: ALL`, `no-new-privileges`, `mem_limit: 96m`, built-in `/readyz` healthcheck). Filter redacted ECS JSON logs without inspecting secrets using [ops/logs.py](ops/logs.py):

```sh
docker logs llm2zeta 2>&1 | python3 ops/logs.py --action completion
```

---

## Go Package

Embed `llm2zeta` directly in any Go `net/http` service via `github.com/zzqDeco/llm2zeta/pkg/llm2zeta`. Use `NewManagedHandler` when enabling ECS logging so logger and tracer resources flush cleanly on shutdown (all OpenTelemetry state is strictly instance-scoped and never mutates process globals):

```go
package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/zzqDeco/llm2zeta/pkg/llm2zeta"
)

func main() {
	handler, err := llm2zeta.NewManagedHandler(llm2zeta.Config{
		Protocol:         llm2zeta.ProtocolMessages,
		UpstreamURL:      "https://api.example.com/v1/messages",
		Model:            "your-model",
		ForceModel:       true,
		APIKey:           os.Getenv("LLM2ZETA_API_KEY"),
		EnableECSLogging: true,
	})
	if err != nil {
		log.Fatal(err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = handler.Shutdown(ctx)
	}()

	log.Fatal(http.ListenAndServe("127.0.0.1:8787", handler))
}
```

Also exported from `pkg/llm2zeta`: `NewHandler`, `NewServer`, and pure Zeta1 helpers (`FormatZeta1Prompt`, `ParseZeta1Prompt`, `CleanZeta1Output`, plus Zeta1 marker constants).

---

## Architecture

`llm2zeta` enforces a strict **4-layer Hexagonal Clean DDD** architecture verified on every build by AST tests ([internal/arch_test.go](internal/arch_test.go)) and `go list` gates ([ops/check-architecture.sh](ops/check-architecture.sh)):

```mermaid
flowchart LR
  Zed["Zed Editor<br/>(open_ai_compatible_api)"] -->|"POST /v1/completions"| HTTP["internal/adapter/http<br/>(Auth, Gzip, Drain)"]
  HTTP --> App["internal/app<br/>(CompletionService, Limiter)"]
  App --> Domain["internal/domain<br/>(Stdlib Only: Zeta1, Policy)"]
  App -->|"UpstreamClient Port"| Infra["internal/infra/upstream<br/>(DNS-Pinned HTTP Client)"]

  Infra -->|"messages"| M["/v1/messages"]
  Infra -->|"responses"| R["/v1/responses"]
  Infra -->|"chat_completions"| CC["/v1/chat/completions"]
  Infra -->|"completions"| C["/v1/completions"]
```

### Performance Snapshot

Measured on Apple Silicon (`go1.24`, `make bench` + local mock upstream):

| Benchmark / Metric | Result |
| :--- | :--- |
| Zeta1 prompt parse & instruction rebuild (`BenchmarkBuildInstructionPromptZeta1`) | `~830 ns/op` |
| Output sanitization (`BenchmarkCleanCompletionOutputZeta1`) | `~124 ns/op` |
| In-process HTTP round-trip (`BenchmarkEndToEndCompletionsMessages`) | `~32 µs/op` |
| Proxy overhead & memory footprint under load (`log_level=info`) | `~1 ms` overhead · `~25 MiB` RSS · `100%` cancel propagation |

---

## Documentation & Development

Run the full local verification suite (architecture gates, `go vet`, `-race` tests, binary build, manifest tests, and Compose checks):

```sh
make verify
make bench
```

| Document | Contents |
| :--- | :--- |
| [docs/contracts/http-v1.md](docs/contracts/http-v1.md) | Inbound `/v1/completions` and outbound wire-protocol contracts |
| [docs/architecture/overview.md](docs/architecture/overview.md) | System topology, request lifecycle, and cancellation flow |
| [docs/architecture/ddd.md](docs/architecture/ddd.md) | 4-layer Clean DDD boundaries and enforcement gates |
| [docs/architecture/logging.md](docs/architecture/logging.md) | ECS Zap log schema, trace correlation, and strict redaction rules |
| [ops/README.md](ops/README.md) | Log filtering, opt-in live model acceptance, and immutable `release/v*` governance |
| [CONTRIBUTING.md](CONTRIBUTING.md) | Development workflow, verification matrix, and PR guidelines |
| [CHANGELOG.md](CHANGELOG.md) | Release history and notable changes |

---

## License

Released under the [MIT License](LICENSE).

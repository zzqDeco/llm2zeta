<div align="center">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/hero-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="docs/assets/hero-light.svg">
  <img alt="llm2zeta — Zed Edit Predictions to Modern LLM Wire Protocols" src="docs/assets/hero-light.svg" width="880">
</picture>

<p><strong>Stateless Go HTTP bridge and library connecting Zed Editor's Edit Predictions (<code>POST /v1/completions</code>) to modern LLM wire protocols.</strong></p>

<p>
  <a href="https://github.com/zzqDeco/llm2zeta/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/zzqDeco/llm2zeta/ci.yml?branch=main&style=flat-square&label=CI" alt="CI"></a>
  <a href="https://github.com/zzqDeco/llm2zeta/releases"><img src="https://img.shields.io/github/v/release/zzqDeco/llm2zeta?style=flat-square&color=0284c7" alt="Release"></a>
  <a href="https://pkg.go.dev/github.com/zzqDeco/llm2zeta/pkg/llm2zeta"><img src="https://img.shields.io/badge/pkg.go.dev-reference-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go Reference"></a>
  <a href="go.mod"><img src="https://img.shields.io/badge/Go-1.24-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go 1.24"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-0d9488?style=flat-square" alt="License: MIT"></a>
</p>

<p>
  <a href="#overview">Overview</a> &nbsp;·&nbsp;
  <a href="#installation">Installation</a> &nbsp;·&nbsp;
  <a href="#quick-start">Quick Start</a> &nbsp;·&nbsp;
  <a href="#how-it-works">How It Works</a> &nbsp;·&nbsp;
  <a href="#wire-protocols">Wire Protocols</a> &nbsp;·&nbsp;
  <a href="#configuration">Configuration</a> &nbsp;·&nbsp;
  <a href="#deployment--operations">Operations</a> &nbsp;·&nbsp;
  <a href="#go-library">Go Library</a> &nbsp;·&nbsp;
  <a href="#troubleshooting">Troubleshooting</a>
</p>

</div>

---

## Overview

Zed Editor's custom edit-prediction provider (`edit_predictions.provider = "open_ai_compatible_api"`) sends synchronous legacy OpenAI `POST /v1/completions` requests containing Zeta1 prompts (`prompt_format: "zeta"`). Many modern inference endpoints instead expose `/v1/messages`, `/v1/responses`, or `/v1/chat/completions`, default to non-zero sampling temperatures or extended reasoning, and emit Markdown fences, commentary, or echoed surrounding lines that corrupt inline editor diffs.

`llm2zeta` bridges Zed's `/v1/completions` contract to all four wire protocols as a single static Go `net/http` binary or an embeddable Go package (`github.com/zzqDeco/llm2zeta/pkg/llm2zeta`).

### Key Capabilities

- **Four Outbound Wire Protocols**: Translates Zeta1 prompts to `/v1/messages`, `/v1/responses`, and `/v1/chat/completions`, or passes raw prompts through to `/v1/completions` with automatic endpoint normalization.
- **Zeta1 Safety & Sanitization Guardrails**: Line-anchored prompt parsing, dynamic `max_tokens` safety floor sizing, deterministic default `temperature = 0.0`, automatic `<|editable_region_end|>` stop injection, and four post-output sanitization guardrails (`SanitizeZeta1Output`).
- **Keystroke-Driven Cancellation**: Propagates inbound HTTP context cancellation directly to in-flight upstream TCP connections when newer keystrokes supersede prior predictions.
- **Security & Zero-Leak Telemetry**: Optional constant-time Bearer inbound auth, automatic DNS-pinned public-IP SSRF enforcement on non-loopback binds, disabled HTTP redirects, and structured ECS JSON logs (`ecszap`) that never record source code, diffs, prompts, completions, or credentials.
- **Minimal Runtime Footprint**: Zero web frameworks, ~25 MiB RSS under load, ~1 ms proxy overhead, and strictly instance-scoped OpenTelemetry tracing when embedded as a Go library.

### Design Scope & Non-Goals

- **Stateless single-upstream bridge**: `llm2zeta` maintains no local prompt cache, request deduplication table, database, or disk state. Every request is independent and retains zero user code.
- **Synchronous `/v1/completions` contract**: Matches Zed's non-streaming `open_ai_compatible_api` transport. Requests with `stream: true` are explicitly rejected with HTTP `400 invalid_request`.
- **Protocol-level abstraction**: Configuration and adapters target wire-protocol specifications rather than vendor-specific SDKs.

---

## Installation

| Method | Command |
| :--- | :--- |
| **Homebrew** *(macOS & Linux)* | `brew install zzqDeco/tap/llm2zeta` *(upgrade with `brew upgrade llm2zeta`)* |
| **Prebuilt static binary** | Download `darwin`/`linux` (`arm64`/`amd64`) + `SHA256SUMS` from [GitHub Releases](https://github.com/zzqDeco/llm2zeta/releases) |
| **Go toolchain** | `go install github.com/zzqDeco/llm2zeta/cmd/llm2zeta@latest` |
| **Container image (GHCR)** | `docker pull ghcr.io/zzqdeco/llm2zeta:latest` *(multi-arch `linux/amd64`, `linux/arm64` distroless)* |
| **Build from source** | `make build` *(outputs `./bin/llm2zeta`)* |

---

## Quick Start

### 1. Generate a Protocol Configuration

Scaffold `~/.config/llm2zeta/config.yaml` with `0600` permissions for your target wire protocol (`messages`, `responses`, `chat_completions`, or `completions`):

```sh
llm2zeta init \
  --protocol messages \
  --upstream-url https://api.example.com/v1/messages \
  --model your-model
```

### 2. Validate & Probe Upstream

Verify the merged configuration and execute one synthetic Zeta1 edit prediction to check connectivity, latency, token usage, and output sanitization:

```sh
export LLM2ZETA_API_KEY="your-upstream-key"
llm2zeta check --probe
```

### 3. Start the Bridge

Run in the foreground:

```sh
llm2zeta serve
```

Or install as a persistent per-user background service (macOS `LaunchAgent` / Linux `systemd --user`):

```sh
llm2zeta service install
```

### 4. Configure Zed (`~/.config/zed/settings.json`)

Print a configuration snippet derived from your active config:

```sh
llm2zeta zed-config
```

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
> When `force_model: true` (the default), `llm2zeta` always forwards your configured upstream `model`, allowing Zed's `model` field to be any display label (or `"zeta"` with `prompt_format: "infer"`). When `inbound_api_key` is enabled, export `ZED_OPEN_AI_COMPATIBLE_EDIT_PREDICTION_API_KEY` in the environment that launches Zed.

---

## How It Works

```mermaid
flowchart LR
  Zed["Zed Editor<br/>(open_ai_compatible_api)"] -->|"POST /v1/completions"| HTTP["internal/adapter/http<br/>(Auth, Gzip, Drain)"]
  HTTP --> App["internal/app<br/>(CompletionService, Limiter)"]
  App --> Domain["internal/domain<br/>(Zeta1 Parse, Guardrails, Policy)"]
  App -->|"UpstreamClient Port"| Infra["internal/infra/upstream<br/>(DNS-Pinned HTTP Transport)"]

  Infra -->|"messages"| M["POST /v1/messages"]
  Infra -->|"responses"| R["POST /v1/responses"]
  Infra -->|"chat_completions"| CC["POST /v1/chat/completions"]
  Infra -->|"completions"| C["POST /v1/completions"]
```

Every `POST /v1/completions` request flows through five deterministic stages:

1. **Inbound Admission & Concurrency Control (`internal/adapter/http`, `internal/app`)**
   Enforces bounded body and `gzip` decompression (`max_body_bytes`, default 2 MiB), validates optional constant-time Bearer authentication, sanitizes `X-Request-Id` (`[A-Za-z0-9._-]`, 1–64 chars), propagates W3C `traceparent` / `tracestate` headers, and admits requests through a bounded concurrency limiter (`max_concurrency`) whose queue wait is covered by `upstream_timeout`.
2. **Line-Anchored Zeta1 Parsing (`internal/domain`)**
   Detects Zed Zeta1 sections (`### User Edits:`, `### User Excerpt:`, `### Response:`) using line-anchored backward scanning anchored on `<|editable_region_start|>`, preventing mis-splits when user diffs contain literal `### User Excerpt:` headers. Extracts `EditableRegion`, read-only `ExcerptPrefix` / `ExcerptSuffix`, and `ResponsePrefill`; non-Zeta1 or FIM inputs fall back cleanly to raw completion mode.
3. **Budget & Parameter Normalization (`internal/app`, `internal/domain`)**
   - **Dynamic `max_tokens` floor**: In Zeta1 rewrite mode, raises `max_tokens` to `max(requested, len(cleanRegion)/3 + 160)` and clamps to `max_allowed_tokens` (default `4096`), preventing large editable regions from truncating mid-function when client `max_tokens` is small.
   - **Deterministic sampling**: Defaults `temperature` to `0.0` in Zeta1 mode when neither request nor config specifies one; automatically skips injecting `temperature` when `reasoning_effort` is non-empty and not `"none"`.
   - **Stop-sequence injection**: Appends `<|editable_region_end|>` to `stop` when absent (respecting the 4-stop wire limit).
4. **Protocol Adaptation & Cancellation (`internal/infra/upstream`)**
   Rebuilds instruction payloads (using a static few-shot `DefaultZeta1SystemPrompt` unless overridden) and dispatches over a redirect-disabled, optionally DNS-pinned `http.Transport`. Client disconnects cancel the outbound context immediately.
5. **Four-Stage Output Sanitization (`SanitizeZeta1Output`)**
   Strips `<think>...</think>` blocks, wrapping Markdown code fences (including trailing prose after closing fences), and leaked `<|user_cursor_is_here|>` / `<|user_cursor|>` markers while preserving exact indentation, plus four guardrails against original `Zeta1Parts`:
   - **Mid-block truncation fallback**: If `finish_reason == "length"` and `<|editable_region_end|>` is missing, returns the cursor-stripped original `EditableRegion` (no-op) rather than a half-deleted code block.
   - **Unmarked refusal interception**: Intercepts conversational refusals when neither Zeta1 markers nor code fences are present and returns the original region unchanged.
   - **Anchored boundary-echo trimming**: Removes read-only `ExcerptPrefix` / `ExcerptSuffix` lines echoed inside the editable region only when verified against the original boundary anchor lines (preserving legitimate repeated braces).
   - **Whitespace jitter normalization**: Collapses diffs consisting solely of trailing horizontal whitespace or boundary blank-line drift back to the original region.

---

## Wire Protocols

`llm2zeta` routes purely by **wire protocol**. Any remote HTTPS endpoint or local loopback server implementing one of the four contracts below is supported.

### Protocol Matrix

| Protocol (`--protocol`) | Canonical Path | Default Auth (`auth_mode: auto`) | Request Mapping | Latency & Reasoning Controls | Usage Telemetry |
| :--- | :--- | :--- | :--- | :--- | :--- |
| **`messages`** | `/v1/messages` | `x-api-key` + `anthropic-version` | Zeta1 → `system` + `messages[user]`, `stop_sequences` | `disable_thinking` (default `true`) | `input`, `output`, `cache_read`, `cache_creation` |
| **`responses`** | `/v1/responses` | `Authorization: Bearer` | Zeta1 → `instructions` + `input`, `store: false` | `reasoning_effort` (`none` / `minimal` / `low`) | `input`, `output`, `total`, `cached_tokens` |
| **`chat_completions`** | `/v1/chat/completions` | `Authorization: Bearer` | Zeta1 → `messages: [system, user]`, `stop` | `reasoning_effort` (optional) | `prompt`, `completion`, `total`, `cached_tokens` |
| **`completions`** | `/v1/completions` | `Authorization: Bearer` *(or `none`)* | Raw passthrough (`prompt`, `stop`, `max_tokens`) | Native Zeta1 / FIM passthrough | `prompt`, `completion`, `total` |

### Endpoint & Auth Resolution

- **URL normalization**: Supply either a base URL (`https://api.example.com`, `https://api.example.com/v1`) or a full endpoint URL (`https://api.example.com/v1/messages`). `llm2zeta` appends the canonical suffix without duplicating version segments and infers `--protocol` from recognized suffixes (`/messages`, `/responses`, `/chat/completions`, `/completions`).
- **Authentication modes (`--auth-mode`)**:
  - `auto` *(default)*: sends `x-api-key` for `messages` and `Authorization: Bearer` for `responses`, `chat_completions`, and `completions`.
  - `bearer`: forces `Authorization: Bearer <api_key>` (for `/v1/messages` gateways expecting Bearer auth).
  - `x-api-key`: forces `x-api-key: <api_key>`.
  - `none`: omits upstream auth headers (for unauthenticated loopback runtimes).

### Protocol CLI Examples

```sh
# 1. messages (/v1/messages)
LLM2ZETA_API_KEY="your-key" llm2zeta serve \
  --protocol messages \
  --upstream-url https://api.example.com/v1/messages \
  --model your-model \
  --disable-thinking=true

# 2. responses (/v1/responses)
LLM2ZETA_API_KEY="your-key" llm2zeta serve \
  --protocol responses \
  --upstream-url https://api.example.com/v1/responses \
  --model your-model \
  --reasoning-effort minimal

# 3. chat_completions (/v1/chat/completions)
LLM2ZETA_API_KEY="your-key" llm2zeta serve \
  --protocol chat_completions \
  --upstream-url https://api.example.com/v1/chat/completions \
  --model your-model

# 4. completions (/v1/completions passthrough)
llm2zeta serve \
  --protocol completions \
  --upstream-url http://127.0.0.1:11434/v1/completions \
  --model your-local-model \
  --auth-mode none
```

### YAML Configuration Example

See [deploy/config.example.yaml](deploy/config.example.yaml) or generate per-protocol files via `llm2zeta init --protocol <protocol> --output -`:

```yaml
# ~/.config/llm2zeta/config.yaml (chmod 600)
listen: 127.0.0.1:8787
protocol: messages
upstream_url: https://api.example.com/v1/messages
model: your-model
force_model: true

api_key: ${LLM2ZETA_API_KEY}      # strict ${ENV_VAR} expansion; bare $ is never altered
auth_mode: auto                   # auto | bearer | x-api-key | none
anthropic_version: "2023-06-01"

max_tokens: 256
disable_thinking: true
# reasoning_effort: minimal       # optional for responses / chat_completions
upstream_timeout: 15s
max_concurrency: 8
log_level: info
```

---

## Configuration

### CLI Subcommands

| Command | Description |
| :--- | :--- |
| `llm2zeta [serve] [flags]` | Start the HTTP bridge server (default subcommand) |
| `llm2zeta init [flags]` | Scaffold a protocol-specific YAML config (`0600`, `--output -` to print to stdout) |
| `llm2zeta check [flags]` | Validate configuration; add `--probe` to run one live synthetic Zeta1 completion |
| `llm2zeta zed-config [flags]` | Print a `~/.config/zed/settings.json` snippet derived from the active config |
| `llm2zeta service <action>` | Manage per-user background service (`install`, `status`, `restart`, `uninstall`) |
| `llm2zeta version` | Print build version and commit SHA |

### Inbound HTTP Endpoints

| Route | Method | Behavior |
| :--- | :--- | :--- |
| `/v1/completions` *(alias `/completions`)* | `POST` | Zed edit-prediction endpoint; bounded `gzip`, optional Bearer auth (`401`), rejects `stream: true` (`400`) |
| `/healthz` | `GET` | Liveness probe → `200 {"status":"ok"}` |
| `/readyz` | `GET` | Readiness probe → `200 {"status":"ready"}`; switches to `503` immediately during graceful drain |
| `/version` | `GET` | Build metadata → `200 {"version","sha","protocol","model"}` |

Optional loopback-only diagnostics (`--pprof-addr 127.0.0.1:6060`) expose guarded `pprof` handlers that reject `?debug>=2`, bound `seconds`, and single-flight `profile` / `trace` captures. Full wire schemas and error codes are specified in [docs/contracts/http-v1.md](docs/contracts/http-v1.md).

### Precedence & File Discovery

Configuration merges in strict precedence order: **`CLI flags` > `Environment variables` > `YAML config file` > `Safe defaults`**.

When `--config` / `-c` is omitted, `llm2zeta` checks in order:
1. `$LLM2ZETA_CONFIG`
2. `./llm2zeta.yaml` or `./llm2zeta.yml`
3. `$XDG_CONFIG_HOME/llm2zeta/config.yaml`
4. `~/.config/llm2zeta/config.yaml`

YAML files expand strictly `${ENV_VAR}` placeholders (`[A-Za-z_][A-Za-z0-9_]*`); bare `$` characters in secrets or prompts are preserved verbatim.

### Full Configuration Reference

| YAML Key | Environment Variable | CLI Flag | Default | Description |
| :--- | :--- | :--- | :--- | :--- |
| `listen` | `LLM2ZETA_LISTEN` (`PORT`) | `--listen` | `127.0.0.1:8787` | HTTP listen address |
| `inbound_api_key` | `LLM2ZETA_INBOUND_API_KEY` | `--inbound-api-key` | *(empty)* | Constant-time Bearer token required on `/v1/completions` |
| `protocol` | `LLM2ZETA_PROTOCOL` | `--protocol` | *(inferred from URL)* | `messages`, `responses`, `chat_completions`, or `completions` |
| `upstream_url` | `LLM2ZETA_UPSTREAM_URL` | `--upstream-url` | *(required)* | Upstream base URL or full endpoint URL |
| `model` | `LLM2ZETA_MODEL` | `--model` | *(optional)* | Default upstream model identifier |
| `force_model` | `LLM2ZETA_FORCE_MODEL` | `--force-model` | `true` | Always forward configured `model` instead of Zed's `model` field |
| `api_key` | `LLM2ZETA_API_KEY` | `--api-key` | *(empty)* | Upstream API credential |
| `auth_mode` | `LLM2ZETA_AUTH_MODE` | `--auth-mode` | `auto` | `auto`, `bearer`, `x-api-key`, or `none` |
| `anthropic_version` | `LLM2ZETA_ANTHROPIC_VERSION` | `--anthropic-version` | `2023-06-01` | `anthropic-version` header for `messages` |
| `extra_headers` | *(YAML only)* | *(YAML only)* | *(empty)* | Additional upstream headers (protected transport headers blocked) |
| `system_prompt` / `_file` | `LLM2ZETA_SYSTEM_PROMPT` / `_FILE` | `--system-prompt-file` | *(built-in Zeta1 prompt)* | Override instruction system prompt for non-completions protocols |
| `max_tokens` | `LLM2ZETA_MAX_TOKENS` | `--max-tokens` | `512` | Default max output tokens when omitted by client |
| `max_allowed_tokens` | `LLM2ZETA_MAX_ALLOWED_TOKENS` | `--max-allowed-tokens` | `4096` | Hard ceiling clamped on client and dynamic `max_tokens` |
| `temperature` | `LLM2ZETA_TEMPERATURE` | `--temperature` | `0.0` (Zeta1) / *(unset)* | Sampling temperature (`0`–`2`); Zeta1 defaults to `0.0` unless `reasoning_effort` is set |
| `disable_thinking` | `LLM2ZETA_DISABLE_THINKING` | `--disable-thinking` | `true` | Sends `thinking: {"type":"disabled"}` on `messages` |
| `reasoning_effort` | `LLM2ZETA_REASONING_EFFORT` | `--reasoning-effort` | *(empty)* | Optional reasoning effort for `responses` / `chat_completions` |
| `upstream_timeout` | `LLM2ZETA_UPSTREAM_TIMEOUT` | `--timeout` | `15s` | End-to-end per-request timeout including concurrency queue wait |
| `max_concurrency` | `LLM2ZETA_MAX_CONCURRENCY` | `--max-concurrency` | `8` | Max concurrent in-flight upstream requests (`0` = unbounded) |
| `max_body_bytes` | `LLM2ZETA_MAX_BODY_BYTES` | `--max-body-bytes` | `2097152` (2 MiB) | Max inbound JSON / gzip-decompressed request size |
| `drain_grace` | `LLM2ZETA_DRAIN_GRACE` | `--drain-grace` | `2s` | Grace period after `/readyz` flips to `503` on shutdown |
| `allow_private_upstream` | `LLM2ZETA_ALLOW_PRIVATE_UPSTREAM` | `--allow-private-upstream` | `true` (loopback) / `false` (remote) | Controls DNS-pinned SSRF guard on private/loopback upstream IPs |
| `log_level` | `LLM2ZETA_LOG_LEVEL` (`LOG_LEVEL`) | `--log-level` | `info` | `debug`, `info`, `warn`, or `error` |
| `environment` | `LLM2ZETA_ENV` | `--env` | `local` | `service.environment` ECS log label |
| `pprof_addr` | `LLM2ZETA_PPROF_ADDR` (`PPROF_ADDR`) | `--pprof-addr` | *(disabled)* | Optional loopback-only guarded `pprof` bind address |

---

## Deployment & Operations

### Local Background Daemons

`llm2zeta service` installs and manages a per-user background service on macOS (`LaunchAgent`) and Linux (`systemd --user`):

```sh
llm2zeta service install --dry-run   # inspect generated plist or systemd unit
llm2zeta service install             # validate config, install, and start on login
llm2zeta service status              # report installation state, PID, and log path
llm2zeta service restart             # reload after editing config or upgrading binary
llm2zeta service uninstall           # stop and remove the user service
```

- **macOS**: Writes `~/Library/LaunchAgents/com.llm2zeta.agent.plist` with `ProcessType: Interactive` (prevents App Nap latency throttling), preserves stable package-manager symlinks (e.g. `/opt/homebrew/bin/llm2zeta`), waits for asynchronous `launchctl bootout` draining on reinstall, and logs to `~/Library/Logs/llm2zeta/stderr.log` (`0700` directory).
- **Linux**: Writes `~/.config/systemd/user/llm2zeta.service` (`NoNewPrivileges=true`, `PrivateTmp=true`) and streams logs to `journalctl --user -u llm2zeta.service -f`.
- Static reference templates are also maintained in [deploy/local/com.llm2zeta.agent.plist](deploy/local/com.llm2zeta.agent.plist) and [deploy/local/llm2zeta.service](deploy/local/llm2zeta.service).

### Remote Self-Hosting & Security Model

When deploying `llm2zeta` on a remote host behind TLS (see [deploy/Caddyfile.example](deploy/Caddyfile.example)):

```sh
cp deploy/.env.example deploy/.env
# Configure LLM2ZETA_PROTOCOL, LLM2ZETA_UPSTREAM_URL, LLM2ZETA_MODEL, LLM2ZETA_API_KEY, LLM2ZETA_INBOUND_API_KEY
docker compose -f deploy/compose.yaml --env-file deploy/.env up -d
```

Security defaults enforced automatically:
- **Constant-time inbound auth**: `inbound_api_key` uses `crypto/subtle.ConstantTimeCompare`.
- **DNS-pinned SSRF protection**: Non-loopback bindings automatically default `allow_private_upstream=false`, rejecting private/loopback/link-local/CGNAT IPs at dial time and disabling HTTP redirects.
- **Transport header isolation**: `extra_headers` cannot override protected transport headers (`Host`, `Content-Length`, `Transfer-Encoding`, `Connection`, `TE`, `Trailer`, `Upgrade`).
- **Hardened container baseline**: [deploy/compose.yaml](deploy/compose.yaml) runs the distroless image read-only with `cap_drop: ALL`, `no-new-privileges`, `mem_limit: 96m`, `pids_limit: 64`, and a `/readyz` healthcheck.
- **Graceful drain**: `SIGINT`/`SIGTERM` immediately flips `/readyz` to `503` for `drain_grace` while letting in-flight requests finish cleanly.

### Observability & Log Inspection

All runtime logs emit structured ECS JSON (`ecszap`) through `redactingCore`, which records boundary timings (integer nanoseconds), trace/request IDs, protocol/model metadata, byte/token counts, HTTP statuses, and safe diagnostic codes/fingerprints—never source code, diffs, prompts, completions, credentials, or unredacted `error` structs.

Filter logs locally or from Docker with [ops/logs.py](ops/logs.py):

```sh
python3 ops/logs.py --file ~/Library/Logs/llm2zeta/stderr.log --action completion
python3 ops/logs.py --file ~/Library/Logs/llm2zeta/stderr.log --errors-only
docker logs llm2zeta 2>&1 | python3 ops/logs.py --trace <TRACE_ID>
```

---

## Go Library

Embed `llm2zeta` inside any Go HTTP server via `github.com/zzqDeco/llm2zeta/pkg/llm2zeta`. All logging and OpenTelemetry tracer state is instance-scoped and never mutates process globals:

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

### Public Package Exports (`pkg/llm2zeta`)

| Symbol | Purpose |
| :--- | :--- |
| `NewManagedHandler(Config)` / `(*ManagedHandler).Shutdown(ctx)` | Embeddable `http.Handler` with explicit logger/tracer flush on shutdown |
| `NewHandler(Config)` | Standard `http.Handler` constructor |
| `NewServer(Config)` / `(*Server).ListenAndServe(ctx)` | Standalone `net/http` server with graceful `/readyz` drain |
| `FormatZeta1Prompt(edits, excerpt)` | Build a canonical Zeta1 prompt string |
| `ParseZeta1Prompt(raw)` | Parse Zeta1 prompt into `Zeta1Parts` (`UserEdits`, `UserExcerpt`, `EditableRegion`, `ExcerptPrefix`, `ExcerptSuffix`, `ResponsePrefill`) |
| `SanitizeZeta1Output(raw, parts, finishReason, wrapMarkers)` | Full four-stage Zeta1 sanitizer with truncation, refusal, boundary-echo, and whitespace guardrails |
| `CleanZeta1Output(raw, wrapMarkers)` | Stateless marker/fence/cursor cleaner when original `Zeta1Parts` are unavailable |

---

## Benchmarks & Evaluation

### Runtime Performance

Measured on Apple Silicon (`go1.24`, `make bench` and local mock upstream):

| Benchmark / Metric | Result |
| :--- | :--- |
| Zeta1 prompt parse & instruction rebuild (`BenchmarkBuildInstructionPromptZeta1`) | `~830 ns/op` |
| Output sanitization (`BenchmarkCleanCompletionOutputZeta1`) | `~124 ns/op` |
| In-process HTTP round-trip (`BenchmarkEndToEndCompletionsMessages`) | `~32 µs/op` |
| Proxy overhead & memory under load (`log_level=info`) | `~1 ms` overhead · `~25 MiB` RSS · `100%` cancel propagation |

### Golden Zeta1 Evaluation Harness

[ops/eval_zeta1.py](ops/eval_zeta1.py) runs 16 curated multi-language Zeta1 cases ([ops/eval_cases.json](ops/eval_cases.json) — Go, TypeScript, Python, Rust) across six categories (`cursor_completion`, `edit_propagation`, `indentation_fidelity`, `noop_stability`, `large_region_no_truncation`, `adversarial_boundaries`), scoring format compliance, untouched-line preservation, boundary hygiene, edit accuracy, and P50/P95 latency:

```sh
# Evaluate a running llm2zeta server and save a baseline report
python3 ops/eval_zeta1.py --url http://127.0.0.1:8787 --json-out /tmp/eval-baseline.json

# Compare another model, prompt, or build against the saved baseline
python3 ops/eval_zeta1.py --url http://127.0.0.1:18787 --compare /tmp/eval-baseline.json
```

---

## Troubleshooting

| Symptom | Likely Cause | Resolution |
| :--- | :--- | :--- |
| Zed shows no inline predictions | Bridge not running, wrong `api_url`, or upstream error | Run `llm2zeta check --probe`, verify `api_url` is `http://127.0.0.1:8787/v1/completions` and `provider` is `"open_ai_compatible_api"`, then inspect logs with `python3 ops/logs.py --file ~/Library/Logs/llm2zeta/stderr.log --errors-only`. |
| HTTP `401 unauthorized` on `/v1/completions` | `inbound_api_key` is enabled on the server, but Zed did not send a matching Bearer token | Export `ZED_OPEN_AI_COMPATIBLE_EDIT_PREDICTION_API_KEY` in the environment that launches Zed and restart Zed. |
| HTTP `502 upstream_error` on `/v1/messages` | Gateway requires `Authorization: Bearer` instead of `x-api-key` | Set `auth_mode: bearer` in config (or `--auth-mode bearer`) and verify with `llm2zeta check --probe`. |
| HTTP `400` parameter error on reasoning models | Explicit `temperature` rejected by an upstream reasoning model | Set `reasoning_effort` (`minimal` or `low`) and remove explicit `temperature` from config; `llm2zeta` skips auto-injecting `temperature = 0.0` automatically. |
| Upstream connection blocked when listening on `0.0.0.0` | Non-loopback bindings enforce `allow_private_upstream=false` (DNS-pinned SSRF guard) | Set `allow_private_upstream: true` explicitly only when forwarding to a trusted local or LAN inference server. |
| Config edits or binary upgrade did not take effect | Background daemon still running prior process | Run `llm2zeta service restart` and confirm the active version and model via `curl http://127.0.0.1:8787/version`. |

---

## Architecture & Contributing

`llm2zeta` enforces a 4-layer Hexagonal Clean DDD dependency rule verified automatically by AST tests ([internal/arch_test.go](internal/arch_test.go)) and `go list` gates ([ops/check-architecture.sh](ops/check-architecture.sh)):

```text
cmd/llm2zeta/main.go ──► internal/adapter/{http,cli} ──► internal/app ──► internal/domain ◄── internal/infra/{upstream,config,observability,service}
```

- `internal/domain` imports the Go standard library only.
- `internal/app` imports the Go standard library and `internal/domain` only.
- `internal/adapter` never imports `internal/infra`; `internal/infra` never imports `internal/app` or `internal/adapter`.

Run the full verification and benchmark suites locally:

```sh
make verify
make bench
```

### Documentation Index

| Document | Contents |
| :--- | :--- |
| [docs/contracts/http-v1.md](docs/contracts/http-v1.md) | Inbound `/v1/completions` and outbound wire-protocol contracts |
| [docs/architecture/overview.md](docs/architecture/overview.md) | System topology, request lifecycle, and cancellation flow |
| [docs/architecture/ddd.md](docs/architecture/ddd.md) | 4-layer Clean DDD boundaries and enforcement gates |
| [docs/architecture/logging.md](docs/architecture/logging.md) | ECS Zap log schema, trace correlation, and strict redaction policy |
| [ops/README.md](ops/README.md) | Log filtering, live acceptance, golden evaluation, and immutable `release/v*` publishing |
| [CONTRIBUTING.md](CONTRIBUTING.md) | Development workflow, verification matrix, and PR guidelines |
| [CHANGELOG.md](CHANGELOG.md) | Release history and notable changes |

---

## License

Released under the [MIT License](LICENSE).

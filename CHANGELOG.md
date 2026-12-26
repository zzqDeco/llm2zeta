# Changelog

All notable changes to `llm2zeta` are documented in this file.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [0.3.0] - 2026-12-26

### Added
- `SanitizeZeta1Output` post-output guardrails (also exported via `pkg/llm2zeta`) using parsed `Zeta1Parts` (`EditableRegion`, `ExcerptPrefix`, `ExcerptSuffix`) and `finish_reason`:
  - Mid-block `length` truncation fallback to cursor-stripped original `EditableRegion` (prevents deleting trailing code in Zed).
  - Unmarked conversational refusal/prose interception.
  - Anchor-verified trimming of echoed outer read-only excerpt lines.
  - Spurious trailing-whitespace and boundary blank-line jitter normalization.
- Dynamic Zeta1 `max_tokens` floor (`RecommendedZeta1MaxTokens`, clamped to `max_allowed_tokens`) so large editable regions are not cut off by small inbound `max_tokens` budgets.
- Automatic Zeta1 `<|editable_region_end|>` stop-sequence injection (`EnsureZeta1StopSequences`, respecting the 4-stop wire limit) and deterministic default `temperature = 0.0` (automatically skipped when `reasoning_effort` is active and no explicit temperature is set).
- Opt-in 16-case multi-language Zeta1 golden evaluation harness (`ops/eval_cases.json`, `ops/eval_zeta1.py`, `ops/test_eval_zeta1.py`) with 4-dimension deterministic scoring and `--compare` baseline diffing.

### Changed
- Upgraded `DefaultZeta1SystemPrompt` with surgical edit-propagation rules, strict outer-context boundary discipline, and two compact static few-shot examples.

## [0.2.1] - 2026-12-18

### Added
- Automated Homebrew Tap publishing (`ops/homebrew_formula.py`, `ops/test_homebrew_formula.py`, and isolated `homebrew` release job updating `zzqDeco/homebrew-tap`).

### Fixed
- Preserved stable package-manager binary symlinks (e.g. `/opt/homebrew/bin/llm2zeta`) during `llm2zeta service install` instead of resolving to version-pinned Cellar paths.
- Waited for asynchronous `launchctl bootout` unloading (with bounded retry on transient `exit status 5` bootstrap errors) when reinstalling a running macOS LaunchAgent.

## [0.2.0] - 2026-12-16

### Added
- `llm2zeta init` subcommand to scaffold protocol-specific YAML configurations (`messages`, `responses`, `chat_completions`, `completions`) with `0600` permissions and `--output -` preview mode.
- `llm2zeta service <install|status|restart|uninstall>` subcommands to manage persistent per-user background daemons on macOS (`LaunchAgent` with `ProcessType: Interactive`) and Linux (`systemd --user`), including `--dry-run` preview.
- Redesigned protocol-first `README.md` with dual-theme SVG hero banner (`docs/assets/hero-dark.svg`, `docs/assets/hero-light.svg`), full configuration matrix, background daemon guide, and performance snapshot.

### Fixed
- Handled top-level `--help` / `-h` and `--version` / `-v` flags before falling back to the default `serve` subcommand.

### Changed
- Aligned `deploy/local/com.llm2zeta.agent.plist`, `deploy/config.example.yaml`, `deploy/.env.example`, `docs/contracts/http-v1.md`, `docs/architecture/ddd.md`, and `CONTRIBUTING.md` with protocol-neutral defaults and `internal/infra/service`.

## [0.1.2] - 2026-12-14

### Fixed
- Restricted YAML environment expansion to explicit `${VAR_NAME}` placeholders so bare `$` characters in secrets or prompts are preserved verbatim; added bounds validation for `max_concurrency` and `temperature`.
- Hardened `ParseZeta1Prompt` with line-anchored header detection preferring the last `### User Excerpt:` preceding `<|editable_region_start|>`.
- Checked HTTP 200 error payloads and `failed`/`cancelled` statuses in OpenAI `/v1/responses` responses.
- Removed global OpenTelemetry `TracerProvider` / `TextMapPropagator` side effects for strictly instance-scoped embedding; added `pkg/llm2zeta.NewManagedHandler` and `ManagedHandler.Shutdown`.
- Truncated trailing commentary after closing Markdown code fences in `CleanCompletionOutput`.
- Explicitly rejected `stream: true` requests on `/v1/completions` with HTTP `400 invalid_request`.
- Redacted `zapcore.ErrorType` fields in `redactingCore` and validated `X-Request-Id` characters/length.
- Hardened loopback `pprof` endpoint against `?debug>=2`, out-of-range `seconds`, and concurrent `profile`/`trace` captures.
- Blocked `extra_headers` from overriding protected HTTP transport headers, logged serve lifecycle failures, and updated release workflow QEMU action to `v4.4.0`.

## [0.1.1] - 2026-12-14

### Fixed
- Enforced bounded per-request `upstream_timeout` across concurrency queue waiting as well as upstream I/O.
- Scaled outbound HTTP `MaxIdleConnsPerHost` with `max_concurrency` and aligned `http.Server.WriteTimeout` with `upstream_timeout`.

### Added
- Go micro-benchmarks and in-process end-to-end HTTP benchmarks (`make bench`).

## [0.1.0] - 2026-12-14

### Added
- Initial release of `llm2zeta` standalone CLI (`serve`, `check`, `zed-config`, `version`) and embeddable Go package (`github.com/zzqDeco/llm2zeta/pkg/llm2zeta`).
- Inbound Zed `POST /v1/completions` bridge to upstream `/v1/completions`, `/v1/messages`, `/v1/responses`, and `/v1/chat/completions` protocols.
- Zeta1 prompt parsing/rebuilding, output sanitization, cancellation propagation, DNS-pinned SSRF enforcement, constant-time inbound Bearer auth, and ECS Zap redacted logging.
- Multi-arch GHCR container images and cross-compiled static CLI binaries via immutable `release/v*` publishing.

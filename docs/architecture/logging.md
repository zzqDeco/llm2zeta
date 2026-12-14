# Application Logging, Tracing & Redaction

`llm2zeta` emits structured Elastic Common Schema (ECS) JSON logs to `stderr` using native Zap and Elastic's official `ecszap` encoder (`internal/infra/observability`).

## Format & Privacy Guarantees

- Each log record is a single ECS JSON line on `stderr` containing static service identity fields: `service.name`, `service.version`, `labels.commit_sha`, `service.node.name`, and `event.dataset`.
- An OpenTelemetry SDK tracer provider with W3C Trace Context (`traceparent` / `tracestate`) runs locally without requiring any external collector or exporter. Every inbound HTTP request extracts or creates a valid `trace.id` and `span.id` and enriches emitted log lines.
- **Strict Redaction Policy Hook**: A native Zap core wrapper enforces redaction of restricted keys (`prompt`, `completion`, `text`, `body`, `excerpt`, `events`, `api_key`, `authorization`, `x-api-key`, `secret`, `token`, `password`, `upstream_url`, `headers`, etc.) and redacts arbitrary reflected structs.
- **Never logged**: Source code excerpts, user diffs, Zeta prompts, LLM completions, API keys, auth headers, or raw upstream URLs. Unrecognized upstream/transport error messages are converted into stable SHA-256 fingerprints (`error.fingerprint`) rather than logged verbatim.

## Boundary Events

| `event.action` | Scope & Safe Metadata |
| :--- | :--- |
| `service-initializing`, `service-stopped` | Process lifecycle, listen mode, configured protocol, model name, version/SHA |
| `http-request` | Route template, HTTP method, status code, response bytes, nanosecond `event.duration` (fast successful `/healthz` and `/readyz` probes suppressed at `info` level) |
| `completion` | End-to-end prediction handling: `request_id`, prompt mode (`zeta1` / `raw`), protocol, model, prompt/output byte lengths, token counts (`prompt`, `completion`, `cache_read`, `cache_creation`), nanosecond duration, outcome & safe error code |
| `upstream-call` | Single upstream HTTP invocation: protocol, model, HTTP status, headers/total nanosecond duration, token counts (`prompt`, `completion`, `cache_read`, `cache_creation`), safe error code & error fingerprint |
| `pprof-listening`, `pprof-stopped`, `pprof-rejected` | Optional loopback-only runtime profiling lifecycle (`PPROF_ADDR=127.0.0.1:6060`; non-loopback addresses rejected) |

## Operator Log Inspection

Use the read-only helper `ops/logs.py` to filter ECS JSON log streams by `trace_id`, `request_id`, or `event.action` without loading credentials or config files:

```sh
./bin/llm2zeta serve 2>&1 | python3 ops/logs.py --action completion
docker logs llm2zeta 2>&1 | python3 ops/logs.py --trace <TRACE_ID>
```

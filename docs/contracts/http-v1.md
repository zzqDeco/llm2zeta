# HTTP & Upstream Protocol Contract (`v1`)

## 1. Inbound Endpoints

### `POST /v1/completions`
Compatible with Zed Editor's native `edit_predictions.provider = "open_ai_compatible_api"`.

**Headers**:
- `Content-Type: application/json`
- `Content-Encoding: gzip` (optional; transparently decompressed with bounded max size)
- `Authorization: Bearer <INBOUND_API_KEY>` (required only when `INBOUND_API_KEY` is configured)
- `traceparent` / `tracestate` (optional W3C trace propagation)

**Request JSON (`RawCompletionRequest`)**:
```json
{
  "model": "your-model",
  "prompt": "### Instruction:\n...\n\n### User Edits:\n\n...\n\n### User Excerpt:\n\n```main.go\n<|editable_region_start|>\n...<|user_cursor_is_here|>...\n<|editable_region_end|>\n```\n\n### Response:\n",
  "max_tokens": 256,
  "temperature": 0.0,
  "stop": ["<|editable_region_end|>", "<|editable_region_end|>\n"]
}
```
- `prompt` is required (non-empty, bounded by `MAX_BODY_BYTES`, default 2 MiB).
- `stream: true` is rejected with `400 invalid_request` (Zed's `/v1/completions` edit predictions use non-streaming responses).
- `model` is optional: when the server has a configured default `MODEL` and `FORCE_MODEL` is enabled (default `true`), the configured upstream model is used so Zed's `model` field can be an arbitrary display name (or `zeta` for `prompt_format: "infer"`).

**Response JSON (`RawCompletionResponse`, HTTP 200)**:
```json
{
  "id": "cmpl-...",
  "object": "text_completion",
  "created": 1765619000,
  "model": "your-model",
  "choices": [
    {
      "text": "<|editable_region_start|>\n...\n<|editable_region_end|>",
      "index": 0,
      "finish_reason": "stop"
    }
  ],
  "usage": {
    "prompt_tokens": 312,
    "completion_tokens": 48,
    "total_tokens": 360
  }
}
```

**Error Responses**:
Safe OpenAI-compatible JSON envelope (never leaks raw upstream keys or prompts):
```json
{
  "error": {
    "code": "upstream_timeout",
    "message": "upstream request timed out",
    "type": "upstream_error"
  }
}
```
HTTP status mapping:
- `400` (`invalid_request`) — malformed JSON, empty prompt, invalid content-encoding
- `401` (`unauthorized`) — missing or invalid `INBOUND_API_KEY`
- `413` (`payload_too_large`) — body exceeds `MAX_BODY_BYTES`
- `429` (`rate_limited` / `concurrency_limited`) — bounded concurrency saturated or upstream 429
- `499` / context canceled — client disconnected
- `502` (`upstream_error`) — upstream 4xx/5xx or malformed response
- `504` (`upstream_timeout`) — upstream deadline exceeded

### Operational Probes
- `GET /healthz` → `200 OK` `{"status":"ok"}`
- `GET /readyz` → `200 OK` `{"status":"ready"}` (immediately `503 Service Unavailable` once shutdown drain begins)
- `GET /version` → `200 OK` `{"version":"...","sha":"...","protocol":"...","model":"..."}`

---

## 2. Outbound Upstream Adapters

URL normalization rule: if `UPSTREAM_URL` already ends with the protocol's endpoint suffix (e.g. `/completions`, `/messages`, `/responses`, `/chat/completions`), it is used verbatim; otherwise the canonical suffix is appended cleanly without duplicating `/v1`.

| `UPSTREAM_PROTOCOL` | Canonical Suffix | Auth Header | Request Mapping | Output Extraction |
| :--- | :--- | :--- | :--- | :--- |
| `completions` | `/v1/completions` | `Authorization: Bearer <key>` (optional) | Passthrough raw `prompt`, `stop`, `max_tokens`, `temperature`, `stream: false` | `choices[0].text` |
| `messages` | `/v1/messages` | `x-api-key: <key>` (or `Bearer` if `auth_mode=bearer`) + `anthropic-version` | Rebuilt `system` + `messages[{role:"user"}]`, `stop_sequences`, optional `thinking: {"type":"disabled"}` | Concatenated `content[]` text blocks |
| `responses` | `/v1/responses` | `Authorization: Bearer <key>` | Rebuilt `instructions` + `input`, `max_output_tokens`, `store: false`, optional `reasoning: {"effort": ...}` | `output_text` or `output[].content[].text` (`type == "output_text"`) |
| `chat_completions` | `/v1/chat/completions` | `Authorization: Bearer <key>` | Rebuilt `messages: [system, user]`, `max_tokens`, `temperature`, `stop`, optional `thinking: {"type":"disabled"}` | `choices[0].message.content` |

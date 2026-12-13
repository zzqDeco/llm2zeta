#!/usr/bin/env python3
"""Opt-in live model acceptance test for a running llm2zeta instance.

Never executed automatically in CI. Requires LLM2ZETA_REAL_MODEL_ACCEPTANCE=1.
"""

from __future__ import annotations

import json
import os
import sys
import urllib.error
import urllib.request


def require_env(name: str, default: str = "") -> str:
    val = os.environ.get(name, default).strip()
    if not val:
        raise SystemExit(f"Missing required environment variable: {name}")
    return val


def request_json(method: str, url: str, headers: dict[str, str], body: dict | None = None) -> tuple[int, dict]:
    data = json.dumps(body).encode("utf-8") if body is not None else None
    req = urllib.request.Request(url, data=data, headers=headers, method=method)
    try:
        with urllib.request.urlopen(req, timeout=20) as resp:
            return resp.status, json.loads(resp.read().decode("utf-8"))
    except urllib.error.HTTPError as e:
        raw = e.read().decode("utf-8", errors="replace")
        try:
            parsed = json.loads(raw)
        except json.JSONDecodeError:
            parsed = {"raw": raw[:200]}
        return e.code, parsed


def main() -> None:
    if os.environ.get("LLM2ZETA_REAL_MODEL_ACCEPTANCE") != "1":
        print("Skipping live acceptance (set LLM2ZETA_REAL_MODEL_ACCEPTANCE=1 to run).")
        return

    base = require_env("LLM2ZETA_ACCEPTANCE_URL", "http://127.0.0.1:8787").rstrip("/")
    inbound_key = os.environ.get("LLM2ZETA_INBOUND_API_KEY", "").strip()

    for path in ("/healthz", "/readyz", "/version"):
        status, data = request_json("GET", base + path, {})
        if status != 200:
            raise SystemExit(f"Probe {path} failed with HTTP {status}: {data}")
        print(f"GET {path} -> {status} {data}")

    if inbound_key:
        status, _ = request_json("POST", base + "/v1/completions", {"Content-Type": "application/json"}, {"prompt": "hi"})
        if status != 401:
            raise SystemExit(f"Expected unauthenticated /v1/completions to return 401, got {status}")
        print("POST /v1/completions (unauth) -> 401 OK")

    headers = {"Content-Type": "application/json"}
    if inbound_key:
        headers["Authorization"] = f"Bearer {inbound_key}"

    prompt = (
        "### Instruction:\n"
        "You are a code completion assistant and your task is to analyze user edits and then rewrite an "
        "excerpt that the user provides, suggesting the appropriate edits within the excerpt, taking "
        "into account the cursor location.\n\n"
        "### User Edits:\n\n"
        "User edited math.go:\n```diff\n+func Multiply(a, b int) int\n```\n\n"
        "### User Excerpt:\n\n"
        "```math.go\npackage math\n\n<|editable_region_start|>\n"
        "func Multiply(a, b int) int {\n\treturn <|user_cursor_is_here|>\n}\n"
        "<|editable_region_end|>\n```\n\n### Response:\n"
    )
    status, data = request_json(
        "POST",
        base + "/v1/completions",
        headers,
        {
            "model": "zeta",
            "prompt": prompt,
            "max_tokens": 128,
            "stop": ["<|editable_region_end|>", "<|editable_region_end|>\n"],
        },
    )
    if status != 200:
        raise SystemExit(f"Live completion failed with HTTP {status}: {data}")

    text = (data.get("choices") or [{}])[0].get("text", "")
    if not text.strip():
        raise SystemExit(f"Live completion returned empty choice text: {data}")
    print(f"POST /v1/completions -> 200 OK (model={data.get('model')}, usage={data.get('usage')})")
    print("Cleaned output preview:")
    print(text)


if __name__ == "__main__":
    main()

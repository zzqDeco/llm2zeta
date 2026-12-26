#!/usr/bin/env python3
"""Opt-in offline golden evaluation harness for llm2zeta Zeta1 edit predictions.

Never executed against external providers in CI. Run manually against a local or
remote llm2zeta server to score format compliance, untouched-line fidelity,
boundary hygiene, edit accuracy, and latency across multi-language Zeta1 cases.
"""

from __future__ import annotations

import argparse
import json
import os
import pathlib
import statistics
import sys
import time
import urllib.error
import urllib.request
from typing import Any

START_MARKER = "<|editable_region_start|>"
END_MARKER = "<|editable_region_end|>"
CURSOR_MARKER = "<|user_cursor_is_here|>"
UNIVERSAL_CURSOR_MARKER = "<|user_cursor|>"

ZETA1_INSTRUCTION_HEADER = (
    "### Instruction:\n"
    "You are a code completion assistant and your task is to analyze user edits and then rewrite an "
    "excerpt that the user provides, suggesting the appropriate edits within the excerpt, taking "
    "into account the cursor location.\n\n"
    "### User Edits:\n\n"
)
ZETA1_EXCERPT_HEADER = "\n\n### User Excerpt:\n\n"
ZETA1_RESPONSE_HEADER = "\n\n### Response:\n"

DEFAULT_CASES_PATH = pathlib.Path(__file__).resolve().parent / "eval_cases.json"


def format_zeta1_prompt(user_edits: str, user_excerpt: str) -> str:
    return (
        ZETA1_INSTRUCTION_HEADER
        + user_edits
        + ZETA1_EXCERPT_HEADER
        + user_excerpt
        + ZETA1_RESPONSE_HEADER
    )


def extract_original_editable_region(user_excerpt: str) -> str:
    norm = user_excerpt.replace("\r\n", "\n")
    start_idx = norm.find(START_MARKER)
    if start_idx < 0:
        return ""
    after_start = start_idx + len(START_MARKER)
    if after_start < len(norm) and norm[after_start] == "\n":
        after_start += 1
    end_idx = norm.find(END_MARKER, after_start)
    if end_idx < 0:
        region = norm[after_start:]
    else:
        region = norm[after_start:end_idx]
        if region.endswith("\n"):
            region = region[:-1]
    return region.replace(CURSOR_MARKER, "").replace(UNIVERSAL_CURSOR_MARKER, "")


def extract_inner_from_completion(text: str) -> tuple[bool, str]:
    """Validate Zeta1 marker wrapping and return (format_ok, inner_text)."""
    norm = text.replace("\r\n", "\n")
    if CURSOR_MARKER in norm or UNIVERSAL_CURSOR_MARKER in norm:
        return False, norm
    if "<think>" in norm or "</think>" in norm:
        return False, norm
    stripped = norm.strip()
    if stripped.startswith("```"):
        return False, norm
    if not norm.startswith(START_MARKER + "\n"):
        return False, norm
    if not norm.endswith("\n" + END_MARKER) and norm != START_MARKER + "\n" + END_MARKER:
        return False, norm

    inner = norm[len(START_MARKER) + 1 : len(norm) - len(END_MARKER)]
    if inner.endswith("\n"):
        inner = inner[:-1]
    if START_MARKER in inner or END_MARKER in inner:
        return False, inner
    if inner.lstrip(" \t\n").startswith("```"):
        return False, inner
    return True, inner


def score_case(case: dict[str, Any], response_text: str) -> dict[str, Any]:
    format_ok, inner = extract_inner_from_completion(response_text)

    orig_region = extract_original_editable_region(case["user_excerpt"])
    must_preserve = case.get("must_preserve_lines") or []
    missing_preserve = [line for line in must_preserve if line not in inner]
    preserve_ok = len(missing_preserve) == 0

    must_not_contain = case.get("must_not_contain") or []
    forbidden_found = [tok for tok in must_not_contain if tok in inner]
    boundary_ok = len(forbidden_found) == 0

    expect_noop = bool(case.get("expect_noop", False))
    must_contain = case.get("must_contain") or []
    missing_contain: list[str] = []
    if expect_noop:
        edit_ok = inner == orig_region
    else:
        missing_contain = [tok for tok in must_contain if tok not in inner]
        edit_ok = len(missing_contain) == 0

    passed = format_ok and preserve_ok and boundary_ok and edit_ok
    reasons: list[str] = []
    if not format_ok:
        reasons.append("format")
    if not preserve_ok:
        reasons.append(f"preserve({len(missing_preserve)} missing)")
    if not boundary_ok:
        reasons.append(f"boundary({', '.join(forbidden_found[:2])})")
    if not edit_ok:
        if expect_noop:
            reasons.append("noop_changed")
        else:
            reasons.append(f"edit({len(missing_contain)} missing)")

    return {
        "format_ok": format_ok,
        "preserve_ok": preserve_ok,
        "boundary_ok": boundary_ok,
        "edit_ok": edit_ok,
        "passed": passed,
        "reasons": reasons,
    }


def request_json(
    method: str,
    url: str,
    headers: dict[str, str],
    body: dict[str, Any] | None,
    timeout: float,
) -> tuple[int, dict[str, Any], float]:
    data = json.dumps(body).encode("utf-8") if body is not None else None
    req = urllib.request.Request(url, data=data, headers=headers, method=method)
    t0 = time.perf_counter()
    try:
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            elapsed_ms = (time.perf_counter() - t0) * 1000.0
            return resp.status, json.loads(resp.read().decode("utf-8")), elapsed_ms
    except urllib.error.HTTPError as e:
        elapsed_ms = (time.perf_counter() - t0) * 1000.0
        raw = e.read().decode("utf-8", errors="replace")
        try:
            parsed = json.loads(raw)
        except json.JSONDecodeError:
            parsed = {"error": {"message": raw[:200]}}
        return e.code, parsed, elapsed_ms


def percentile(values: list[float], p: float) -> float:
    if not values:
        return 0.0
    ordered = sorted(values)
    idx = min(len(ordered) - 1, int(len(ordered) * p))
    return ordered[idx]


def summarize_results(results: list[dict[str, Any]], version_info: dict[str, Any]) -> dict[str, Any]:
    total = len(results)
    passed = sum(1 for r in results if r["passed"])
    format_passed = sum(1 for r in results if r["format_ok"])
    preserve_passed = sum(1 for r in results if r["preserve_ok"])
    boundary_passed = sum(1 for r in results if r["boundary_ok"])
    edit_passed = sum(1 for r in results if r["edit_ok"])
    latencies = [r["latency_ms"] for r in results if r.get("http_status") == 200]
    prompt_tokens = sum(r.get("prompt_tokens", 0) for r in results)
    completion_tokens = sum(r.get("completion_tokens", 0) for r in results)

    by_category: dict[str, dict[str, Any]] = {}
    for r in results:
        cat = r["category"]
        bucket = by_category.setdefault(cat, {"total": 0, "passed": 0})
        bucket["total"] += 1
        if r["passed"]:
            bucket["passed"] += 1

    return {
        "server": version_info,
        "summary": {
            "total": total,
            "passed": passed,
            "pass_rate": round(passed / total, 4) if total else 0.0,
            "format_ok": format_passed,
            "preserve_ok": preserve_passed,
            "boundary_ok": boundary_passed,
            "edit_ok": edit_passed,
            "latency_ms": {
                "min": round(min(latencies), 1) if latencies else 0.0,
                "p50": round(percentile(latencies, 0.50), 1),
                "avg": round(statistics.mean(latencies), 1) if latencies else 0.0,
                "p95": round(percentile(latencies, 0.95), 1),
                "max": round(max(latencies), 1) if latencies else 0.0,
            },
            "tokens": {
                "prompt": prompt_tokens,
                "completion": completion_tokens,
            },
        },
        "by_category": by_category,
        "cases": results,
    }


def run_eval(
    base_url: str,
    cases: list[dict[str, Any]],
    timeout: float,
    inbound_key: str = "",
) -> dict[str, Any]:
    base = base_url.rstrip("/")
    version_status, version_data, _ = request_json("GET", base + "/version", {}, None, timeout)
    version_info = version_data if version_status == 200 else {"status": version_status}

    headers = {"Content-Type": "application/json"}
    if inbound_key:
        headers["Authorization"] = f"Bearer {inbound_key}"

    results: list[dict[str, Any]] = []
    for case in cases:
        prompt = format_zeta1_prompt(case.get("user_edits", ""), case["user_excerpt"])
        payload: dict[str, Any] = {
            "model": "zeta",
            "prompt": prompt,
            "stop": [END_MARKER, END_MARKER + "\n"],
        }
        if "inbound_max_tokens" in case and case["inbound_max_tokens"]:
            payload["max_tokens"] = int(case["inbound_max_tokens"])

        status, data, latency_ms = request_json(
            "POST", base + "/v1/completions", headers, payload, timeout
        )
        if status != 200:
            results.append(
                {
                    "id": case["id"],
                    "category": case["category"],
                    "language": case["language"],
                    "http_status": status,
                    "latency_ms": round(latency_ms, 1),
                    "prompt_tokens": 0,
                    "completion_tokens": 0,
                    "format_ok": False,
                    "preserve_ok": False,
                    "boundary_ok": False,
                    "edit_ok": False,
                    "passed": False,
                    "reasons": [f"http_{status}"],
                }
            )
            continue

        text = (data.get("choices") or [{}])[0].get("text", "")
        usage = data.get("usage") or {}
        scored = score_case(case, text)
        results.append(
            {
                "id": case["id"],
                "category": case["category"],
                "language": case["language"],
                "http_status": status,
                "latency_ms": round(latency_ms, 1),
                "prompt_tokens": int(usage.get("prompt_tokens", 0)),
                "completion_tokens": int(usage.get("completion_tokens", 0)),
                **scored,
            }
        )

    return summarize_results(results, version_info)


def format_report(report: dict[str, Any], baseline: dict[str, Any] | None = None) -> str:
    srv = report.get("server", {})
    s = report["summary"]
    lat = s["latency_ms"]
    lines = [
        f"Server: version={srv.get('version', '?')} sha={srv.get('sha', '?')} protocol={srv.get('protocol', '?')} model={srv.get('model', '?')}",
        "",
        f"{'CASE':<32} {'CAT':<26} {'STATUS':<6} {'MS':>7}  {'DETAIL'}",
        "-" * 92,
    ]
    for r in report["cases"]:
        status = "PASS" if r["passed"] else "FAIL"
        detail = "ok" if r["passed"] else ", ".join(r["reasons"])
        lines.append(
            f"{r['id']:<32} {r['category']:<26} {status:<6} {r['latency_ms']:>7.1f}  {detail}"
        )

    lines.extend(["", "By Category:"])
    for cat, stats in sorted(report["by_category"].items()):
        lines.append(f"  {cat:<28} {stats['passed']}/{stats['total']}")

    lines.extend(
        [
            "",
            (
                f"Overall: {s['passed']}/{s['total']} ({s['pass_rate'] * 100:.1f}%) | "
                f"format={s['format_ok']}/{s['total']} "
                f"preserve={s['preserve_ok']}/{s['total']} "
                f"boundary={s['boundary_ok']}/{s['total']} "
                f"edit={s['edit_ok']}/{s['total']}"
            ),
            (
                f"Latency: p50={lat['p50']:.1f}ms avg={lat['avg']:.1f}ms p95={lat['p95']:.1f}ms max={lat['max']:.1f}ms | "
                f"tokens={s['tokens']['prompt']}/{s['tokens']['completion']}"
            ),
        ]
    )

    if baseline is not None:
        bs = baseline["summary"]
        blat = bs["latency_ms"]
        delta_pass = s["passed"] - bs["passed"]
        delta_rate = (s["pass_rate"] - bs["pass_rate"]) * 100.0
        delta_p50 = lat["p50"] - blat["p50"]
        delta_p95 = lat["p95"] - blat["p95"]
        lines.extend(
            [
                "",
                "Comparison vs Baseline:",
                f"  pass_rate: {bs['passed']}/{bs['total']} ({bs['pass_rate'] * 100:.1f}%) -> {s['passed']}/{s['total']} ({s['pass_rate'] * 100:.1f}%) [{delta_pass:+d} cases, {delta_rate:+.1f}pp]",
                f"  latency:   p50 {blat['p50']:.1f}ms -> {lat['p50']:.1f}ms ({delta_p50:+.1f}ms) | p95 {blat['p95']:.1f}ms -> {lat['p95']:.1f}ms ({delta_p95:+.1f}ms)",
            ]
        )
        base_map = {c["id"]: c["passed"] for c in baseline.get("cases", [])}
        improved = [c["id"] for c in report["cases"] if c["passed"] and base_map.get(c["id"]) is False]
        regressed = [c["id"] for c in report["cases"] if not c["passed"] and base_map.get(c["id"]) is True]
        if improved:
            lines.append(f"  improved:  {', '.join(improved)}")
        if regressed:
            lines.append(f"  regressed: {', '.join(regressed)}")

    return "\n".join(lines)


def load_cases(path: pathlib.Path, category: str = "", case_id: str = "") -> list[dict[str, Any]]:
    data = json.loads(path.read_text(encoding="utf-8"))
    cases = data.get("cases") or []
    if category:
        cases = [c for c in cases if c.get("category") == category]
    if case_id:
        cases = [c for c in cases if c.get("id") == case_id]
    return cases


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Offline Zeta1 edit prediction golden evaluator")
    parser.add_argument("--url", default="http://127.0.0.1:8787", help="Running llm2zeta base URL")
    parser.add_argument("--cases", default=str(DEFAULT_CASES_PATH), help="Path to eval_cases.json")
    parser.add_argument("--category", default="", help="Optional category filter")
    parser.add_argument("--case", default="", help="Optional single case ID filter")
    parser.add_argument("--timeout", type=float, default=20.0, help="Per-request HTTP timeout seconds")
    parser.add_argument("--json-out", default="", help="Optional path to write full JSON report")
    parser.add_argument("--compare", default="", help="Optional baseline JSON report for A/B diff")
    parser.add_argument("--fail-below", type=float, default=-1.0, help="Exit 1 if pass_rate < threshold (0.0-1.0)")
    args = parser.parse_args(argv)

    cases = load_cases(pathlib.Path(args.cases), category=args.category, case_id=args.case)
    if not cases:
        raise SystemExit("No evaluation cases matched the given filters.")

    inbound_key = os.environ.get("LLM2ZETA_INBOUND_API_KEY", "").strip()
    report = run_eval(args.url, cases, timeout=args.timeout, inbound_key=inbound_key)

    baseline = None
    if args.compare:
        baseline = json.loads(pathlib.Path(args.compare).read_text(encoding="utf-8"))

    print(format_report(report, baseline=baseline))

    if args.json_out:
        out_path = pathlib.Path(args.json_out)
        out_path.parent.mkdir(parents=True, exist_ok=True)
        out_path.write_text(json.dumps(report, indent=2) + "\n", encoding="utf-8")

    if args.fail_below >= 0.0 and report["summary"]["pass_rate"] < args.fail_below:
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())

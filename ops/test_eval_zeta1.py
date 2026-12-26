#!/usr/bin/env python3
"""Offline unit tests for ops/eval_cases.json and ops/eval_zeta1.py.

Uses an ephemeral in-process loopback HTTP mock server (zero external network calls).
"""

from __future__ import annotations

import http.server
import json
import pathlib
import subprocess
import sys
import tempfile
import threading
import unittest

OPS_DIR = pathlib.Path(__file__).resolve().parent
sys.path.insert(0, str(OPS_DIR))

import eval_zeta1  # noqa: E402

CASES_PATH = OPS_DIR / "eval_cases.json"
EVAL_SCRIPT = OPS_DIR / "eval_zeta1.py"


class TestEvalCasesSchema(unittest.TestCase):
    def test_all_16_cases_are_valid_and_consistent(self) -> None:
        data = json.loads(CASES_PATH.read_text(encoding="utf-8"))
        self.assertEqual(data.get("schemaVersion"), 1)
        cases = data.get("cases", [])
        self.assertEqual(len(cases), 16)

        seen_ids: set[str] = set()
        categories: dict[str, int] = {}
        for case in cases:
            cid = case["id"]
            self.assertNotIn(cid, seen_ids, f"duplicate case id {cid}")
            seen_ids.add(cid)
            categories[case["category"]] = categories.get(case["category"], 0) + 1

            excerpt = case["user_excerpt"]
            self.assertIn(eval_zeta1.START_MARKER, excerpt, cid)
            self.assertIn(eval_zeta1.END_MARKER, excerpt, cid)
            self.assertIn(eval_zeta1.CURSOR_MARKER, excerpt, cid)

            orig = eval_zeta1.extract_original_editable_region(excerpt)
            self.assertTrue(orig.strip(), f"empty original editable region in {cid}")
            for line in case.get("must_preserve_lines", []):
                self.assertIn(
                    line,
                    orig,
                    f"case {cid} must_preserve_lines entry not found in original region: {line!r}",
                )

        self.assertEqual(
            categories,
            {
                "cursor_completion": 4,
                "edit_propagation": 4,
                "indentation_fidelity": 2,
                "noop_stability": 2,
                "large_region_no_truncation": 2,
                "adversarial_boundaries": 2,
            },
        )


class TestEvalScoringAndCLI(unittest.TestCase):
    def test_score_case_dimensions(self) -> None:
        case = {
            "id": "demo",
            "category": "edit_propagation",
            "language": "go",
            "user_edits": "",
            "user_excerpt": (
                "```a.go\npackage a\n<|editable_region_start|>\n"
                "func f(accountID string) {\n\tlog(id<|user_cursor_is_here|>)\n}\n"
                "<|editable_region_end|>\n```"
            ),
            "must_preserve_lines": ["func f(accountID string) {"],
            "must_contain": ["log(accountID)"],
            "must_not_contain": ["package a", "log(id)"],
        }

        good = "<|editable_region_start|>\nfunc f(accountID string) {\n\tlog(accountID)\n}\n<|editable_region_end|>"
        res = eval_zeta1.score_case(case, good)
        self.assertTrue(res["passed"], res)

        cursor_leak = "<|editable_region_start|>\nfunc f(accountID string) {\n\tlog(accountID<|user_cursor_is_here|>)\n}\n<|editable_region_end|>"
        self.assertFalse(eval_zeta1.score_case(case, cursor_leak)["format_ok"])

        boundary_leak = "<|editable_region_start|>\npackage a\nfunc f(accountID string) {\n\tlog(accountID)\n}\n<|editable_region_end|>"
        res_b = eval_zeta1.score_case(case, boundary_leak)
        self.assertFalse(res_b["boundary_ok"])
        self.assertFalse(res_b["passed"])

        truncated = "<|editable_region_start|>\n\tlog(accountID)\n<|editable_region_end|>"
        res_t = eval_zeta1.score_case(case, truncated)
        self.assertFalse(res_t["preserve_ok"])
        self.assertFalse(res_t["passed"])

    def test_end_to_end_mock_server_and_compare(self) -> None:
        class MockHandler(http.server.BaseHTTPRequestHandler):
            def log_message(self, format: str, *args: object) -> None:  # noqa: A002
                return

            def do_GET(self) -> None:
                if self.path == "/version":
                    body = json.dumps(
                        {"version": "v0.3.0-test", "sha": "abc123", "protocol": "messages", "model": "mock"}
                    ).encode("utf-8")
                    self.send_response(200)
                    self.send_header("Content-Type", "application/json")
                    self.end_headers()
                    self.wfile.write(body)
                    return
                self.send_response(404)
                self.end_headers()

            def do_POST(self) -> None:
                length = int(self.headers.get("Content-Length", "0"))
                req = json.loads(self.rfile.read(length).decode("utf-8"))
                prompt = req["prompt"]
                # Return exact passing completion for go_noop_complete_func and go_cursor_return_expr.
                if "func Add(a, b int) int" in prompt:
                    text = "<|editable_region_start|>\nfunc Add(a, b int) int {\n\treturn a + b\n}\n<|editable_region_end|>"
                else:
                    text = (
                        "<|editable_region_start|>\n"
                        "func Clamp(val, minVal, maxVal int) int {\n"
                        "\tif val < minVal {\n"
                        "\t\treturn minVal\n"
                        "\t}\n"
                        "\tif val > maxVal {\n"
                        "\t\treturn maxVal\n"
                        "\t}\n"
                        "\treturn val\n"
                        "}\n"
                        "<|editable_region_end|>"
                    )
                resp = {
                    "id": "cmpl-mock",
                    "object": "text_completion",
                    "model": "mock",
                    "choices": [{"text": text, "index": 0, "finish_reason": "stop"}],
                    "usage": {"prompt_tokens": 100, "completion_tokens": 20, "total_tokens": 120},
                }
                body = json.dumps(resp).encode("utf-8")
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.end_headers()
                self.wfile.write(body)

        srv = http.server.ThreadingHTTPServer(("127.0.0.1", 0), MockHandler)
        port = srv.server_address[1]
        thread = threading.Thread(target=srv.serve_forever, daemon=True)
        thread.start()
        try:
            with tempfile.TemporaryDirectory() as tmp:
                base_report = pathlib.Path(tmp) / "base.json"
                base_report.write_text(
                    json.dumps(
                        {
                            "summary": {
                                "total": 1,
                                "passed": 0,
                                "pass_rate": 0.0,
                                "latency_ms": {"p50": 1500.0, "p95": 2000.0},
                            },
                            "cases": [{"id": "go_cursor_return_expr", "passed": False}],
                        }
                    ),
                    encoding="utf-8",
                )
                out_report = pathlib.Path(tmp) / "new.json"

                proc = subprocess.run(
                    [
                        sys.executable,
                        str(EVAL_SCRIPT),
                        "--url",
                        f"http://127.0.0.1:{port}",
                        "--case",
                        "go_cursor_return_expr",
                        "--json-out",
                        str(out_report),
                        "--compare",
                        str(base_report),
                        "--fail-below",
                        "1.0",
                    ],
                    check=True,
                    capture_output=True,
                    text=True,
                )
                self.assertIn("PASS", proc.stdout)
                self.assertIn("Comparison vs Baseline:", proc.stdout)
                self.assertIn("improved:  go_cursor_return_expr", proc.stdout)
                parsed = json.loads(out_report.read_text(encoding="utf-8"))
                self.assertEqual(parsed["summary"]["passed"], 1)

                # Also test noop_stability exact match.
                proc_noop = subprocess.run(
                    [
                        sys.executable,
                        str(EVAL_SCRIPT),
                        "--url",
                        f"http://127.0.0.1:{port}",
                        "--case",
                        "go_noop_complete_func",
                        "--fail-below",
                        "1.0",
                    ],
                    check=True,
                    capture_output=True,
                    text=True,
                )
                self.assertIn("PASS", proc_noop.stdout)
        finally:
            srv.shutdown()
            srv.server_close()


if __name__ == "__main__":
    unittest.main()

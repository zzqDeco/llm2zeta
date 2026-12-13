#!/usr/bin/env python3
"""Read-only ECS JSON log filter for llm2zeta (aligned with teamie/ops/logs.py)."""

from __future__ import annotations

import argparse
import json
import sys
from typing import Iterable


def iter_lines(path: str) -> Iterable[str]:
    if path == "-":
        yield from sys.stdin
    else:
        with open(path, "r", encoding="utf-8", errors="replace") as f:
            yield from f


def main() -> None:
    parser = argparse.ArgumentParser(description="Filter llm2zeta ECS JSON logs")
    parser.add_argument("--file", default="-", help="Log file path or '-' for stdin")
    parser.add_argument("--trace", default="", help="Filter by exact trace.id")
    parser.add_argument("--request-id", default="", help="Filter by exact custom.request_id")
    parser.add_argument("--action", default="", help="Filter by exact event.action")
    parser.add_argument("--errors-only", action="store_true", help="Show only failure records")
    args = parser.parse_args()

    for raw in iter_lines(args.file):
        line = raw.strip()
        if not line.startswith("{"):
            continue
        try:
            rec = json.loads(line)
        except json.JSONDecodeError:
            continue
        if args.trace and rec.get("trace.id") != args.trace:
            continue
        if args.request_id and rec.get("custom.request_id") != args.request_id:
            continue
        if args.action and rec.get("event.action") != args.action:
            continue
        if args.errors_only and rec.get("event.outcome") != "failure":
            continue
        print(json.dumps(rec, ensure_ascii=False))


if __name__ == "__main__":
    main()

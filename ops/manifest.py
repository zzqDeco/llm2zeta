#!/usr/bin/env python3
"""Immutable release manifest utility for llm2zeta (aligned with teamie release discipline)."""

from __future__ import annotations

import argparse
import datetime as dt
import hashlib
import json
import pathlib
import re
import sys

SEMVER_RE = re.compile(r"^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$")
SHA40_RE = re.compile(r"^[0-9a-f]{40}$")
SHA256_RE = re.compile(r"^[0-9a-f]{64}$")
DIGEST_RE = re.compile(r"^sha256:[0-9a-f]{64}$")


def sha256_file(path: pathlib.Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as f:
        for chunk in iter(lambda: f.read(65536), b""):
            h.update(chunk)
    return h.hexdigest()


def cmd_create(args: argparse.Namespace) -> None:
    if not SEMVER_RE.fullmatch(args.version):
        raise SystemExit(f"Invalid semantic version: {args.version}")
    if not SHA40_RE.fullmatch(args.sha):
        raise SystemExit(f"Invalid 40-char commit sha: {args.sha}")
    if args.main_sha != args.sha:
        raise SystemExit("Release commit SHA must exactly match current main SHA.")

    image_ref = args.image.strip()
    if image_ref:
        if "@" not in image_ref:
            raise SystemExit("Container image reference must be digest-pinned (@sha256:...).")
        _, digest = image_ref.rsplit("@", 1)
        if not DIGEST_RE.fullmatch(digest):
            raise SystemExit(f"Invalid container image digest: {image_ref}")

    artifacts: dict[str, str] = {}
    if args.artifacts_dir:
        art_dir = pathlib.Path(args.artifacts_dir)
        if not art_dir.is_dir():
            raise SystemExit(f"Artifacts directory not found: {art_dir}")
        for entry in sorted(art_dir.iterdir()):
            if entry.is_file() and entry.name not in ("SHA256SUMS", "release-manifest.json"):
                artifacts[entry.name] = sha256_file(entry)

    manifest = {
        "schemaVersion": 1,
        "repository": args.repository,
        "version": args.version,
        "sha": args.sha,
        "createdAt": dt.datetime.now(dt.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
        "image": image_ref,
        "artifacts": artifacts,
    }
    json.dump(manifest, sys.stdout, indent=2)
    sys.stdout.write("\n")


def cmd_verify(args: argparse.Namespace) -> None:
    p = pathlib.Path(args.manifest)
    data = json.loads(p.read_text(encoding="utf-8"))
    if data.get("schemaVersion") != 1:
        raise SystemExit("Unsupported manifest schemaVersion.")
    if not SEMVER_RE.fullmatch(str(data.get("version", ""))):
        raise SystemExit("Invalid manifest version.")
    if not SHA40_RE.fullmatch(str(data.get("sha", ""))):
        raise SystemExit("Invalid manifest sha.")
    image_ref = str(data.get("image", "")).strip()
    if image_ref:
        if "@" not in image_ref or not DIGEST_RE.fullmatch(image_ref.rsplit("@", 1)[1]):
            raise SystemExit(f"Invalid manifest image reference: {image_ref}")
    artifacts = data.get("artifacts")
    if not isinstance(artifacts, dict):
        raise SystemExit("Manifest artifacts must be an object.")
    for name, digest in artifacts.items():
        if not name or not SHA256_RE.fullmatch(str(digest)):
            raise SystemExit(f"Invalid artifact digest for {name!r}.")
    print(json.dumps({"ok": True, "version": data["version"], "sha": data["sha"]}))


def main() -> None:
    parser = argparse.ArgumentParser(description="llm2zeta release manifest utility")
    sub = parser.add_subparsers(dest="cmd", required=True)

    p_create = sub.add_parser("create")
    p_create.add_argument("--repository", required=True)
    p_create.add_argument("--version", required=True)
    p_create.add_argument("--sha", required=True)
    p_create.add_argument("--main-sha", required=True)
    p_create.add_argument("--image", default="")
    p_create.add_argument("--artifacts-dir", default="")
    p_create.set_defaults(func=cmd_create)

    p_verify = sub.add_parser("verify")
    p_verify.add_argument("--manifest", required=True)
    p_verify.set_defaults(func=cmd_verify)

    args = parser.parse_args()
    args.func(args)


if __name__ == "__main__":
    main()

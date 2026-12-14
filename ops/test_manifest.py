#!/usr/bin/env python3
"""Unit tests for ops/manifest.py."""

from __future__ import annotations

import json
import pathlib
import subprocess
import sys
import tempfile
import unittest

MANIFEST_PY = pathlib.Path(__file__).resolve().parent / "manifest.py"
GOOD_SHA = "a" * 40
GOOD_IMG = "ghcr.io/zzqdeco/llm2zeta@sha256:" + ("b" * 64)


class TestManifestTool(unittest.TestCase):
    def test_create_and_verify_round_trip(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            tmp_path = pathlib.Path(tmp)
            art_dir = tmp_path / "dist"
            art_dir.mkdir()
            (art_dir / "llm2zeta-linux-amd64").write_bytes(b"binary-bytes")
            (art_dir / "release-manifest.json").write_bytes(b"")
            (art_dir / "SHA256SUMS").write_bytes(b"")

            created = subprocess.run(
                [
                    sys.executable,
                    str(MANIFEST_PY),
                    "create",
                    "--repository",
                    "zzqDeco/llm2zeta",
                    "--version",
                    "v0.1.0",
                    "--sha",
                    GOOD_SHA,
                    "--main-sha",
                    GOOD_SHA,
                    "--image",
                    GOOD_IMG,
                    "--artifacts-dir",
                    str(art_dir),
                ],
                check=True,
                capture_output=True,
                text=True,
            )
            manifest_path = tmp_path / "release-manifest.json"
            manifest_path.write_text(created.stdout, encoding="utf-8")
            parsed = json.loads(created.stdout)
            self.assertEqual(parsed["version"], "v0.1.0")
            self.assertEqual(parsed["image"], GOOD_IMG)
            self.assertIn("llm2zeta-linux-amd64", parsed["artifacts"])
            self.assertNotIn("release-manifest.json", parsed["artifacts"])
            self.assertNotIn("SHA256SUMS", parsed["artifacts"])

            verified = subprocess.run(
                [sys.executable, str(MANIFEST_PY), "verify", "--manifest", str(manifest_path)],
                check=True,
                capture_output=True,
                text=True,
            )
            self.assertTrue(json.loads(verified.stdout)["ok"])

    def test_rejects_mismatched_main_sha(self) -> None:
        proc = subprocess.run(
            [
                sys.executable,
                str(MANIFEST_PY),
                "create",
                "--repository",
                "zzqDeco/llm2zeta",
                "--version",
                "v0.1.0",
                "--sha",
                GOOD_SHA,
                "--main-sha",
                "c" * 40,
            ],
            capture_output=True,
            text=True,
        )
        self.assertNotEqual(proc.returncode, 0)

    def test_rejects_unpinned_image_tag(self) -> None:
        proc = subprocess.run(
            [
                sys.executable,
                str(MANIFEST_PY),
                "create",
                "--repository",
                "zzqDeco/llm2zeta",
                "--version",
                "v0.1.0",
                "--sha",
                GOOD_SHA,
                "--main-sha",
                GOOD_SHA,
                "--image",
                "ghcr.io/zzqdeco/llm2zeta:latest",
            ],
            capture_output=True,
            text=True,
        )
        self.assertNotEqual(proc.returncode, 0)


if __name__ == "__main__":
    unittest.main()

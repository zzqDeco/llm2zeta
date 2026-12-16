#!/usr/bin/env python3
"""Unit tests for ops/homebrew_formula.py."""

from __future__ import annotations

import json
import pathlib
import subprocess
import sys
import tempfile
import unittest

SCRIPT = pathlib.Path(__file__).resolve().parent / "homebrew_formula.py"


def sample_manifest(version: str = "v0.2.0") -> dict:
    return {
        "schemaVersion": 1,
        "repository": "zzqDeco/llm2zeta",
        "version": version,
        "sha": "a" * 40,
        "image": "ghcr.io/zzqdeco/llm2zeta@sha256:" + ("b" * 64),
        "artifacts": {
            f"llm2zeta-{version}-darwin-arm64": "1" * 64,
            f"llm2zeta-{version}-darwin-amd64": "2" * 64,
            f"llm2zeta-{version}-linux-arm64": "3" * 64,
            f"llm2zeta-{version}-linux-amd64": "4" * 64,
        },
    }


class TestHomebrewFormula(unittest.TestCase):
    def test_generates_valid_formula_from_manifest(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            tmp_path = pathlib.Path(tmp)
            manifest_path = tmp_path / "release-manifest.json"
            out_path = tmp_path / "Formula" / "llm2zeta.rb"
            manifest_path.write_text(json.dumps(sample_manifest("v0.2.0")), encoding="utf-8")

            subprocess.run(
                [
                    sys.executable,
                    str(SCRIPT),
                    "--manifest",
                    str(manifest_path),
                    "--output",
                    str(out_path),
                ],
                check=True,
                capture_output=True,
                text=True,
            )

            rb = out_path.read_text(encoding="utf-8")
            self.assertIn("class Llm2zeta < Formula", rb)
            self.assertNotIn('version "0.2.0"', rb)
            self.assertIn('license "MIT"', rb)
            self.assertIn(
                'url "https://github.com/zzqDeco/llm2zeta/releases/download/v0.2.0/llm2zeta-v0.2.0-darwin-arm64"',
                rb,
            )
            self.assertIn(f'sha256 "{"1" * 64}"', rb)
            self.assertIn(f'sha256 "{"2" * 64}"', rb)
            self.assertIn(f'sha256 "{"3" * 64}"', rb)
            self.assertIn(f'sha256 "{"4" * 64}"', rb)
            self.assertIn('bin.install binary => "llm2zeta"', rb)

    def test_rejects_missing_platform_artifact(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            manifest = sample_manifest("v0.2.0")
            del manifest["artifacts"]["llm2zeta-v0.2.0-linux-arm64"]
            manifest_path = pathlib.Path(tmp) / "release-manifest.json"
            manifest_path.write_text(json.dumps(manifest), encoding="utf-8")

            proc = subprocess.run(
                [sys.executable, str(SCRIPT), "--manifest", str(manifest_path)],
                capture_output=True,
                text=True,
            )
            self.assertNotEqual(proc.returncode, 0)
            self.assertIn("linux-arm64", proc.stderr)

    def test_rejects_invalid_version(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            manifest = sample_manifest("0.2.0")
            manifest_path = pathlib.Path(tmp) / "release-manifest.json"
            manifest_path.write_text(json.dumps(manifest), encoding="utf-8")

            proc = subprocess.run(
                [sys.executable, str(SCRIPT), "--manifest", str(manifest_path)],
                capture_output=True,
                text=True,
            )
            self.assertNotEqual(proc.returncode, 0)


if __name__ == "__main__":
    unittest.main()

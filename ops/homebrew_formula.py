#!/usr/bin/env python3
"""Generate a Homebrew Formula for llm2zeta from a verified release-manifest.json."""

from __future__ import annotations

import argparse
import json
import pathlib
import re
import sys

SEMVER_RE = re.compile(r"^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$")
SHA256_RE = re.compile(r"^[0-9a-f]{64}$")
REPO_RE = re.compile(r"^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$")

REQUIRED_PLATFORMS = (
    ("darwin-arm64", "darwin_arm64"),
    ("darwin-amd64", "darwin_amd64"),
    ("linux-arm64", "linux_arm64"),
    ("linux-amd64", "linux_amd64"),
)


def render_formula(manifest: dict) -> str:
    repository = str(manifest.get("repository", "")).strip()
    if not REPO_RE.fullmatch(repository):
        raise SystemExit(f"Invalid manifest repository: {repository!r}")

    version = str(manifest.get("version", "")).strip()
    if not SEMVER_RE.fullmatch(version):
        raise SystemExit(f"Invalid manifest version: {version!r}")

    artifacts = manifest.get("artifacts")
    if not isinstance(artifacts, dict):
        raise SystemExit("Manifest artifacts must be an object.")

    digests: dict[str, str] = {}
    for suffix, key in REQUIRED_PLATFORMS:
        artifact_name = f"llm2zeta-{version}-{suffix}"
        digest = str(artifacts.get(artifact_name, "")).strip()
        if not SHA256_RE.fullmatch(digest):
            raise SystemExit(
                f"Missing or invalid SHA-256 digest for required artifact {artifact_name!r}: {digest!r}"
            )
        digests[key] = digest

    base_url = f"https://github.com/{repository}/releases/download/{version}"

    return f'''class Llm2zeta < Formula
  desc "Bridge Zed Edit Predictions to modern LLM wire protocols"
  homepage "https://github.com/{repository}"
  license "MIT"

  on_macos do
    on_arm do
      url "{base_url}/llm2zeta-{version}-darwin-arm64"
      sha256 "{digests['darwin_arm64']}"
    end

    on_intel do
      url "{base_url}/llm2zeta-{version}-darwin-amd64"
      sha256 "{digests['darwin_amd64']}"
    end
  end

  on_linux do
    on_arm do
      url "{base_url}/llm2zeta-{version}-linux-arm64"
      sha256 "{digests['linux_arm64']}"
    end

    on_intel do
      url "{base_url}/llm2zeta-{version}-linux-amd64"
      sha256 "{digests['linux_amd64']}"
    end
  end

  def install
    binary = Dir["llm2zeta-*"].first
    odie "Expected llm2zeta binary in staged download" if binary.nil?

    bin.install binary => "llm2zeta"
  end

  def caveats
    <<~EOS
      Quick start:
        1. Generate a protocol-specific config:
           llm2zeta init --protocol messages --upstream-url https://api.example.com/v1/messages --model your-model
        2. Validate with a live synthetic probe:
           llm2zeta check --probe
        3. Install as a persistent background service and print Zed settings:
           llm2zeta service install
           llm2zeta zed-config
    EOS
  end

  test do
    assert_match "llm2zeta v#{{version}}", shell_output("#{{bin}}/llm2zeta version")
    output = shell_output("#{{bin}}/llm2zeta init --protocol messages --output -")
    assert_match "protocol: messages", output
  end
end
'''


def main() -> None:
    parser = argparse.ArgumentParser(description="Generate Homebrew Formula for llm2zeta")
    parser.add_argument("--manifest", required=True, help="Path to release-manifest.json")
    parser.add_argument("--output", default="", help="Optional output file path (defaults to stdout)")
    args = parser.parse_args()

    manifest_path = pathlib.Path(args.manifest)
    manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
    formula = render_formula(manifest)

    if args.output:
        out_path = pathlib.Path(args.output)
        out_path.parent.mkdir(parents=True, exist_ok=True)
        out_path.write_text(formula, encoding="utf-8")
    else:
        sys.stdout.write(formula)


if __name__ == "__main__":
    main()

# Operations, Releases & Self-Hosting

`llm2zeta` uses `teamie`-aligned immutable release engineering while giving operators complete freedom over where and how they run the binary or container (localhost, macOS LaunchAgent, Linux systemd, Docker Compose, or behind any TLS reverse proxy).

## Release Governance

- `main` is the sole development branch.
- Pushing a newly created semantic branch `release/vMAJOR.MINOR.PATCH` whose commit SHA exactly matches `main` triggers `.github/workflows/release.yml`:
  1. Validates semantic version, `main` SHA parity, and tag non-existence.
  2. Re-runs the complete CI verification suite (`.github/workflows/ci.yml`).
  3. Builds and publishes a multi-arch (`linux/amd64`, `linux/arm64`) digest-pinned container image to GHCR.
  4. Cross-compiles static CLI binaries (`darwin/arm64`, `darwin/amd64`, `linux/amd64`, `linux/arm64`) with `SHA256SUMS`.
  5. Generates and verifies `release-manifest.json` via `ops/manifest.py`, then creates the permanent `vMAJOR.MINOR.PATCH` Git tag and GitHub Release.
  6. Generates `Formula/llm2zeta.rb` from `release-manifest.json` via `ops/homebrew_formula.py` and pushes it to `zzqDeco/homebrew-tap` using the tap-scoped `HOMEBREW_TAP_DEPLOY_KEY` secret.
- Published `release/v*` branches and `v*` tags are permanent archives and are never rewritten or deleted.

## Application Log Lookup

Filter ECS JSON logs from `stderr` or Docker without loading secrets:

```sh
docker logs llm2zeta 2>&1 | python3 ops/logs.py --action completion
docker logs llm2zeta 2>&1 | python3 ops/logs.py --trace <TRACE_ID>
docker logs llm2zeta 2>&1 | python3 ops/logs.py --errors-only
```

## Opt-In Real Model Acceptance

CI never calls live external providers automatically. After starting `llm2zeta` with your authorized provider credentials, verify live end-to-end behavior with either:

```sh
./bin/llm2zeta check --config ~/.config/llm2zeta/config.yaml --probe
```

or against a running server:

```sh
LLM2ZETA_REAL_MODEL_ACCEPTANCE=1 \
  LLM2ZETA_ACCEPTANCE_URL="http://127.0.0.1:8787" \
  python3 ops/acceptance-real-model.py
```

## Opt-In Zeta1 Golden Evaluation Suite

Score completion quality (format compliance, untouched-line fidelity, boundary hygiene, edit accuracy, and P50/P95 latency) across the 16 multi-language cases in `ops/eval_cases.json`:

```sh
python3 ops/eval_zeta1.py --url http://127.0.0.1:8787 --json-out /tmp/eval-baseline.json
# Compare a new prompt, build, or model against a saved baseline:
python3 ops/eval_zeta1.py --url http://127.0.0.1:18787 --compare /tmp/eval-baseline.json
```

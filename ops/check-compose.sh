#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
COMPOSE_FILE="${ROOT_DIR}/deploy/compose.yaml"

if [[ ! -f "${COMPOSE_FILE}" ]]; then
  echo "Missing ${COMPOSE_FILE}" >&2
  exit 1
fi

# Verify container hardening invariants (aligned with teamie)
for required in "read_only: true" "no-new-privileges:true" "cap_drop:" "- ALL" "mem_limit:" "pids_limit:" "healthcheck:" "max-size: 10m"; do
  if ! grep -Fq -- "${required}" "${COMPOSE_FILE}"; then
    echo "Compose security baseline missing: ${required}" >&2
    exit 1
  fi
done

# Ensure no real API keys are embedded in example configs
if grep -rnE '(sk-[A-Za-z0-9]{20,}|ark-[0-9a-f-]{20,})' "${ROOT_DIR}/deploy" >/dev/null; then
  echo "Possible hardcoded credential found under deploy/" >&2
  exit 1
fi

# Run docker compose config validation when Docker Compose is installed
if command -v docker >/dev/null 2>&1 && docker compose version >/dev/null 2>&1; then
  LLM2ZETA_UPSTREAM_URL="https://api.example.com/v1/messages" \
  LLM2ZETA_MODEL="example-model" \
    docker compose -f "${COMPOSE_FILE}" config >/dev/null
fi

echo "Compose baseline checks passed."

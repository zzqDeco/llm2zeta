#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "${ROOT_DIR}"

MODULE="github.com/zzqDeco/llm2zeta"

# 1. No flat non-test .go files directly inside internal/
flat_files="$(find internal -maxdepth 1 -type f -name '*.go' ! -name '*_test.go')"
if [[ -n "${flat_files}" ]]; then
  echo "Forbidden flat non-test Go files in internal/:" >&2
  printf '%s\n' "${flat_files}" >&2
  exit 1
fi

# 2. domain layer purity: Go standard library only
domain_imports="$(go list -f '{{join .Imports "\n"}}' ./internal/domain/...)"
if printf '%s\n' "${domain_imports}" | grep -E "(\.|^${MODULE}/)" >/dev/null; then
  echo "DDD domain layer purity violation in internal/domain:" >&2
  printf '%s\n' "${domain_imports}" | grep -E "(\.|^${MODULE}/)" >&2
  exit 1
fi

# 3. app layer purity: Go standard library + internal/domain only
app_imports="$(go list -f '{{join .Imports "\n"}}' ./internal/app/...)"
app_bad="$(printf '%s\n' "${app_imports}" | grep -v -Fx "${MODULE}/internal/domain" | grep -E "(\.|^${MODULE}/|^syscall$)" || true)"
if [[ -n "${app_bad}" ]]; then
  echo "DDD app layer purity violation in internal/app:" >&2
  printf '%s\n' "${app_bad}" >&2
  exit 1
fi

# 4. adapter layer isolation: never imports internal/infra
adapter_imports="$(go list -f '{{join .Imports "\n"}}' ./internal/adapter/...)"
if printf '%s\n' "${adapter_imports}" | grep -E "^${MODULE}/internal/infra" >/dev/null; then
  echo "DDD adapter layer isolation violation in internal/adapter (imports internal/infra)" >&2
  exit 1
fi

# 5. infra layer isolation: never imports internal/app or internal/adapter
infra_imports="$(go list -f '{{join .Imports "\n"}}' ./internal/infra/...)"
if printf '%s\n' "${infra_imports}" | grep -E "^${MODULE}/internal/(app|adapter)" >/dev/null; then
  echo "DDD infra layer isolation violation in internal/infra (imports app/adapter)" >&2
  exit 1
fi

echo "Architecture gates passed."

#!/usr/bin/env bash
# From any working directory, exercise the local suite without launching the API.
set -euo pipefail
cd "$(dirname "$0")/.."
unset APEX_TEST_DB APEX_FLOW_DB
export TRADING_MODE=DEMO LIVE_TRADING_ENABLED=false APEX_EXTERNAL_DELIVERY=false
(
  cd backend
  unformatted=$(gofmt -l .)
  if [[ -n "$unformatted" ]]; then
    printf 'Unformatted files\n%s\n' "$unformatted" >&2
    exit 1
  fi
  go vet ./...
  go test -race -shuffle=on -count=1 ./...
  go build ./cmd/...
)
./scripts/test-postgres.sh
(
  cd frontend
  npm run lint
  npm test
  npm run build
  npm run test:e2e
)

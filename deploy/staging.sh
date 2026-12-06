#!/usr/bin/env bash
set -euo pipefail

if [[ ${APP_ORIGIN:-} != https://* ]]; then
  echo 'APP_ORIGIN must be an HTTPS origin for staging.' >&2
  exit 1
fi
secret=${GOAUTH_SECRET:-}
if [[ ${#secret} -lt 32 ]]; then
  echo 'GOAUTH_SECRET must contain at least 32 bytes.' >&2
  exit 1
fi

cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."
compose=(docker compose --project-name tutor-staging -f compose.yaml -f compose.staging.yaml)

"${compose[@]}" config --quiet
docker network inspect "${STAGING_PROXY_NETWORK:-tutor-staging-proxy}" > /dev/null
"${compose[@]}" build api
"${compose[@]}" up --wait --wait-timeout 120 db

# go-auth requires auth traffic to stop while its schema is being migrated.
"${compose[@]}" stop api
"${compose[@]}" run --rm --no-deps migrate
"${compose[@]}" up --no-deps --wait --wait-timeout 120 api
"${compose[@]}" ps

#!/usr/bin/env bash
set -euo pipefail

: "${MAIL_FROM:?Set MAIL_FROM}" "${SMTP_HOST:?Set SMTP_HOST}"
: "${SMTP_USERNAME:?Set SMTP_USERNAME}" "${SMTP_PASSWORD:?Set SMTP_PASSWORD}"

if [[ ! ${TUTOR_REVISION:-} =~ ^[0-9a-f]{40}$ ]]; then
  echo 'TUTOR_REVISION must be a full lowercase Git SHA.' >&2
  exit 1
fi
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
docker volume inspect tutor-staging-postgres tutor-staging-backups > /dev/null
"${compose[@]}" build api
"${compose[@]}" run --rm --no-deps api check-config
"${compose[@]}" up --no-recreate --wait --wait-timeout 120 db

db_container=$("${compose[@]}" ps -q db)
db_mounts=$(docker inspect --format '{{range .Mounts}}{{println .Name .Destination}}{{end}}' "$db_container")
if ! grep -Fxq 'tutor-staging-postgres /var/lib/postgresql' <<< "$db_mounts" ||
  ! grep -Fxq 'tutor-staging-backups /backups' <<< "$db_mounts"; then
  echo 'The PostgreSQL container must mount both staging volumes.' >&2
  exit 1
fi

# Stop API writes before backing up the database and changing its schema.
running_api=$("${compose[@]}" ps --status running -q api)
"${compose[@]}" stop api
if ! "${compose[@]}" exec -T --user 0 db sh -es -- "$TUTOR_REVISION" <<'BACKUP'; then
umask 077
timestamp=$(date -u +%Y%m%dT%H%M%SZ)
prefix="tutor-$1-$timestamp"
temporary=$(mktemp "/backups/.$prefix.XXXXXX")
trap 'rm -f -- "$temporary"' EXIT

pg_dump -Fc --username="$POSTGRES_USER" --dbname="$POSTGRES_DB" --file="$temporary"
pg_restore --list "$temporary" > /dev/null
mv -- "$temporary" "/backups/$prefix-${temporary##*.}.dump"
BACKUP
  echo 'Database backup failed. Skipping migrations.' >&2
  if [[ -n "$running_api" ]]; then
    "${compose[@]}" start api || echo 'Could not restart the previous API container.' >&2
  fi
  exit 1
fi

"${compose[@]}" run --rm --no-deps migrate
# Compose may not detect a change to the contents of an environment-backed secret.
if ! "${compose[@]}" up --force-recreate --no-deps --wait --wait-timeout 120 api; then
  echo 'The new API did not become ready. Stopping it.' >&2
  "${compose[@]}" stop api
  exit 1
fi
"${compose[@]}" ps

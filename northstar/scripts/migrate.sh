#!/usr/bin/env sh
set -eu
: "${MIGRATION_DATABASE_URL:?Set a local or authorized migration database URL}"
cd "$(dirname "$0")/.."
for migration in supabase/migrations/*.sql; do
  psql -X -v ON_ERROR_STOP=1 "$MIGRATION_DATABASE_URL" -f "$migration"
done

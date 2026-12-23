#!/usr/bin/env bash
# Create a private socket-only cluster. Never use the application's database.
set -euo pipefail
cd "$(dirname "$0")/.."
unset PGHOSTADDR PGSERVICE PGSERVICEFILE PGOPTIONS PGPASSWORD PGDATABASE APEX_TEST_DB APEX_FLOW_DB
root=$(mktemp -d /tmp/apex-tests.XXXXXXXX)
export PGHOST="$root" PGPORT=55496 PGUSER=postgres
cleanup() {
  if [[ -f "$root/data/postmaster.pid" ]]; then
    pg_ctl -D "$root/data" -m fast -w stop || return 1
  fi
  if [[ "$root" == /tmp/apex-tests.???????? ]]; then
    rm -rf -- "$root"
  fi
}
trap cleanup EXIT
initdb -D "$root/data" -U postgres -A trust --no-locale -E UTF8 > "$root/init.log"
pg_ctl -D "$root/data" -l "$root/server.log" -o "-h '' -k $root -p $PGPORT" -w start
for db in apex_recovery apex_flow; do
  createdb "$db"
  export PGDATABASE="$db"
  for migration in supabase/migrations/*.sql; do
    if [[ "$migration" == */009_* ]]; then
      psql -Xq -1 -v ON_ERROR_STOP=1 -f supabase/compat/before_009.sql
    fi
    psql -Xq -1 -v ON_ERROR_STOP=1 -f "$migration"
  done
  if [[ "$db" == apex_recovery ]]; then
    export APEX_TEST_DB="$db"
    name=TestDurableRecovery
    package=repository
  else
    export APEX_FLOW_DB="$db"
    name=TestExchangeWorkflow
    package=trading
  fi
  (cd backend && go test -race -count=1 -v -run "^$name$" "./internal/$package") | tee "$root/$db.log"
  grep -q "^--- PASS: $name " "$root/$db.log"
done

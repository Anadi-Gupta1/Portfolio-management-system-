# Repository instructions

Use React, Vite and strict TypeScript for the web app and Go/Gin for the API. Keep domain decisions out of handlers. Use PostgreSQL migrations in `supabase/migrations` as the schema source of truth. Preserve exact decimal amounts and UTC timestamps. Keep fixture and paper records scoped by mode and organization. All client-wide actions require a verified operator and active client consent.

Run gofmt, go vet, go test with race detection, npm lint/test/build, and the PostgreSQL integration suite before changes to trading, identity, or database code. Record actual evidence in docs/IMPLEMENTATION_STATUS.md. Use docs/IMPLEMENTATION_PLAN.md for sequencing.

Never use live credentials, submit real orders, ship production changes or push without explicit authorization. Keep secret values out of fixtures, URLs, logs, and client bundles. External submission uncertainty requires reconciliation before any retry. Build risk gates into workers and preserve immutable fill evidence.

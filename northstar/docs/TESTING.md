# Testing

From `backend`, run `gofmt -l cmd internal`, `go vet ./...`, `go test -race ./...`, and `go build ./cmd/api`. The PostgreSQL test skips unless `TEST_DATABASE_URL` points at a freshly migrated and demo-seeded disposable database. It mutates that database and seeds no history. Use a new database for each integration run. The fixture suite exercises multiple simultaneous submissions, independent permissions, venue rejection, timeout reconciliation, partials, recovery, duplicate payloads and emergency stop.

From `frontend`, run `npm ci`, `npm run lint`, `npm test`, and `npm run build`. For browser verification, run `npx playwright install chromium`, start the seeded demo API and Vite and use `npm run e2e`. Playwright uses `E2E_BASE_URL` or the default loopback Vite URL. The browser suite mutates the local demo.

## Real Supabase Auth verification

The follow-up used Supabase CLI 3.7.0's native runtime with TOTP enabled in a disposable local stack, and a separate paper database seeded with an organization and the verified Auth user as master. The test signed in through Chromium, rejected a wrong password and a wrong authenticator code, enrolled TOTP and exercised an existing factor after signing out and signing in again. The real Auth service returned an AAL1 password session and an AAL2 challenge session. The paper risk write was denied with AAL1 and allowed with AAL2. The same tests passed through the Vite app and a production SPA served by Gin. No credentials or authenticator material are included in the project.


## Shark dashboard connection

`go test -race ./...` with `TEST_DATABASE_URL` exercises the dashboard routes against migrated PostgreSQL, including master and AAL2 authorization, cross-tenant requests, rejected verification, ciphertext persistence, stale revisions, recheck outcomes and disconnect. The signed wallet request has an HTTP transport fixture. A packaged dashboard browser run used real local Supabase MFA and the same server handlers, substituting only the Shark wallet call. No real Shark credentials are needed for these checks.


## Shark live ticket

A disposable PostgreSQL database with all six migrations ran `TestSharkLiveDurability` under `go test -race`. The venue fixture asserts one submission for concurrent identical requests, preserves an unknown submission, verifies manual review, distinguishes acknowledgement from a later reported fill, and checks that an emergency stop and credential replacement prevent further live routing. A production Chromium run with local Supabase Auth and only the Shark protocol calls substituted confirmed the dashboard’s activation, order confirmation, live order history, timeout hold, review and disable flows.

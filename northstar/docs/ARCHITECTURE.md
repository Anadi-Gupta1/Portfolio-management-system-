# Architecture

React uses the same-origin Gin API through Vite's proxy during development. Go verifies Supabase-issued identity and derives organization membership and account ownership from PostgreSQL. A disposable local demo session is available only on loopback. PostgreSQL holds command, job, fill, position and event state. The worker pool leases work using account-level serialization and database row locks. A WebSocket sends change signals and the browser refreshes authoritative queries over REST.

The simulator persists venue fill outcomes separately from account accounting. This lets the worker observe acknowledgement and reconcile outcomes without submitting another order. Real venues need their own capabilities, auth, risk and acknowledgement reconciliation contract.

Dashboard palette uses midnight #10141e, slate #171f2c, steel #30394b, cloud #e8eef9 and blue #83aaff with distinct success and risk colors. Instrument Sans carries the interface and tabular figures align amounts. An overview prioritizes exposure and fill outcomes, with the command ticket on a separate route. Execution rows put order state beside actual fill size.

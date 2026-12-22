# Decisions

- PostgreSQL is both the durable queue and source of truth. Account locks serialize competing commands for one account while independent accounts process concurrently.
- Demo, paper and live are distinct operating modes. Demo account names and balances are fixtures. Paper uses an isolated database scope and simulated order evidence.
- The paper engine uses long-only spot semantics and immediate-or-cancel orders. Managed quantities are tracked by account, pair and operator-specified group. The requested quantity and risk-adjusted quantity are separate.
- The live adapter track begins with Shark's official API reference. Sandbox access, safely attributable timeout recovery, authenticated payloads and derivatives semantics are release gates. Source: https://docs.sharkexchange.in/
- Superpowers informs test-first slices and verification. The supplied master prompt defines the product and authorizes implementation without ordinary approval gates.

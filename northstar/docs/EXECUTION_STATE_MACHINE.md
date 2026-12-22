# Execution state machine

```mermaid
stateDiagram-v2
  [*] --> QUEUED
  [*] --> REJECTED: preflight blocked
  QUEUED --> VALIDATING
  QUEUED --> REJECTED: workspace or venue stop
  VALIDATING --> SUBMITTING
  VALIDATING --> REJECTED
  SUBMITTING --> ACCEPTED
  SUBMITTING --> UNKNOWN
  SUBMITTING --> REJECTED
  ACCEPTED --> FILLED
  ACCEPTED --> PARTIALLY_FILLED
  ACCEPTED --> CANCELLED
  UNKNOWN --> FILLED: existing fill evidence
  UNKNOWN --> PARTIALLY_FILLED: existing fill evidence
  UNKNOWN --> CANCELLED
  UNKNOWN --> RECONCILIATION_REQUIRED: missing or inconsistent evidence
  ACCEPTED --> RECONCILIATION_REQUIRED
  PARTIALLY_FILLED --> CANCELLED: IOC remainder
```

Row locking and one transaction per worker phase prevent a second worker from replaying a committed simulator side effect. A crash before commit rolls back the whole simulator phase. A crash after commit leaves evidence and state available to another worker. A job needing reconciliation blocks new work for the affected account and leaves other accounts available.

For a live API, a network submission cannot be rolled back with the database transaction. A live adapter needs durable pre-send intent, an attributable identifier, lookup and explicit reconciliation rules before it can participate in this engine.

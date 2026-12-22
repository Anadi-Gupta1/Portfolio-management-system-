# Trading workflow

1. Sign in as a master, select spot market, order type, trade group, sizing policy and target accounts.
2. Preview evaluates consent, connectivity, participation, copy settings, stops and account-specific risk. The quantities shown are exact decimals. Allocation and multipliers truncate to a six-decimal lot step.
3. Confirmation uses a UUID idempotency key and returns HTTP 409 when the confirmed eligibility or size changed. The command and its jobs commit together. Blocked targets have their own rejected records.
4. Workers obtain an account row lock, recheck risk and exact quantity, and persist a simulator outcome with the job. Multiple independent accounts can run concurrently.
5. Acceptance and observed fills are separate. The timeout fixture persists venue evidence while returning UNKNOWN. Reconciliation looks up the already-recorded order by job ID, never places a second order, and posts balance, weighted-average cost, fills and events in one transaction.
6. SELL draws down the specified managed spot group. EXIT computes the full remaining position for that pair and group. IOC partials cancel the remainder and leave the residual exposure visible. A later EXIT can be previewed against that remaining quantity.
7. Emergency stop and venue stop atomically reject queued work. Accepted or uncertain orders continue reconciliation. An account pause and revoked client consent are reevaluated immediately before its next submission.

Demo and paper share the simulator with distinct database scopes. The reference-price table contains fixed BTC, ETH and SOL fixture marks. Fills execute at those marks, subject to IOC price checks and fixture scenarios. The simulator has a 10 bps quote fee and a 10% limit-price deviation check. Fees enter the cost basis or exit proceeds. Realized P&L is net of the allocated entry fees and exit fees. Deposit flows and real derivatives funding have no inputs in this mode.

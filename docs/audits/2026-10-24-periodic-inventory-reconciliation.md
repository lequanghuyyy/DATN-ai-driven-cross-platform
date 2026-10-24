# Audit: periodic inventory reconciliation

**Baseline:** `origin/main` at `55bc644` (2026-10-24)
**Plan:** `docs/plan/Plan.xlsx`, sheet `LICH_LAM_VIEC`, row 36. `D36` is `Đối soát định kỳ`, `E36` is `Đang làm`. The method and acceptance text match the task prompt.

## Already present

- `QuotaPolicy.Allocate()` apportions global ATS across mapped listings and is injected into both Dispatcher and Poller.
- Dispatcher and Poller persist target snapshots, use listing-scoped PostgreSQL advisory leases, and guard acknowledgements against stale listing versions.
- `channel_listings` stores target, pushed, reported, target version, pushed version, and quantity basis. Channel mapping classification distinguishes delivery state from quantity drift.
- The Simulator refuses non-`simulated` channels. The fault endpoint already requires admin authentication and CSRF at the router, and inbound simulator orders have an existing ingestion flow.
- Integration tests cover quota allocation, delivery retries, mapping scope, simulator environment checks, polling, and EDA.

## Gaps against the acceptance criteria

- Simulator writes and manual `Report()` both use `channel_listings.reported_quantity` / `reported_on_hand`; there is no separately owned, durable remote inventory state. `Push()` also reads `pushed_version` and reported/pushed columns and does not apply a remote mutation.
- `Deliverer` has no read-back contract. A push response is currently used as the channel report, so an independent observation cannot be made.
- `Report()` changes the reported column directly. It has no durable fault-injection audit and does not represent an independently changed remote stock value.
- There is no periodic reconciler worker, reconciliation run/attempt audit, or independent reconciliation enablement in server lifecycle.
- Existing drift queries compare persisted report fields and delivery state; they do not read current external inventory. They cannot repair same-version drift.
- No inbound-order pending gate is integrated into a reconciliation decision. Read-back quantity changes are not enough to safely infer an operator adjustment versus an unprocessed sale.

## Implementation direction

Keep the existing quota policy, delivery machinery, mapping checks, and listing advisory lease. Add a durable simulator-owned inventory table, adapter read-back, a scoped/admin audited external adjustment path, a periodic reconciliation worker with persistent run/attempt evidence, and a conservative inbound-order safety gate. Do not claim marketplace API integration; acceptance will use simulated channels and PostgreSQL only.

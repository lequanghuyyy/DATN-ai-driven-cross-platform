# Periodic Inventory Reconciliation — acceptance evidence

Date: 2026-10-24
Branch: `feat/periodic-inventory-reconciliation`
Base: `origin/main` at `55bc644`

## Before implementation

The Plan workbook task is `LICH_LAM_VIEC!D36` (`Đối soát định kỳ`), with status `Đang làm` in `E36`. Existing polling, quota allocation, listing leases, and simulator fault injection were present, but simulator stock was coupled to listing state and there was no independent read-back, durable reconciliation worker, or reconciliation audit. The implementation audit is in `docs/audits/2026-10-24-periodic-inventory-reconciliation.md`.

## Runtime acceptance: PostgreSQL + Simulator

Ran an isolated Compose stack from this worktree with migrations through Goose version 33, `RECONCILIATION_ENABLED=true`, and a 1-second interval. `node scripts/smoke-reconciliation.mjs` passed against the loopback API:

```text
channel shop-a
sku SHOE-001-BLK-41
expected_target 3
observed_before 4
observed_after 3
core_version 2
```

The smoke checks the complete Core snapshot (`on_hand`, `reserved`, `safety_buffer`, `version`) before and after the external adjustment and reconciliation and asserts every field is unchanged. The durable PostgreSQL audit recorded `recovered`, observed `4 -> 3`, expected target `3`; the external-adjustment audit recorded the injection. A direct post-run database read showed Core `6 / 0 / 0 / version 2` and listing target/pushed/reported quantities `3 / 3 / 3`.

The smoke was rerun after a harmless output-format improvement, but the second invocation could not authenticate because its temporary smoke credentials had already been invalidated. The successful original run above remains the runtime acceptance evidence.

## Automated verification

All commands below passed in this worktree:

- `gofmt` on changed Go files.
- `cd apps/api && go test ./...`
- `cd apps/api && go vet ./...`
- `cd apps/api && go test -tags=integration -count=1 -timeout=10m ./internal/modules/syncing`
- `cd apps/api && go test -tags=integration -count=1 -timeout=10m ./...`
- Linux Docker race run: `go test -race -tags=integration -count=1 -run '^TestConcurrentReconcilersRepairOneListingOnce$' -timeout=5m ./internal/modules/syncing`
- `cd apps/api && sqlc generate`
- `node scripts/verify-contracts.mjs`
- Seller frontend: `npm run typecheck`, `npm test` (48 files, 425 tests), and `npm run build`.
- `git diff --check`

The integration suite covers same-version external drift and quota target, unchanged Core/business records, 20 healthy no-op cycles, persistence across a new Simulator instance, pending inbound order deferral then recovery, zero ATS, timeout after remote success with read-back, and concurrent reconcilers. The other syncing, inventory, order, transport, and auth integration packages passed in the full API integration run.

## Scope and limitations

Acceptance is against the local PostgreSQL-backed Simulator only. No real Shopee or TikTok connector/API access is claimed. Real adapters need their own read-back and conditional-write capability; where remote conditional writes are unavailable, read-back is still required and cross-system ordering cannot be guaranteed solely by a local lease.

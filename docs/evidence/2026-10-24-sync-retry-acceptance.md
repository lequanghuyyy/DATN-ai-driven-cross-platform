# Sync and retry acceptance evidence — 2026-10-24

## Changes verified

- The manual retry migration has a unique Goose version (`00032`); the previous `00031` collided with the committed-orders change feed migration.
- Reopening a delivered event for manual retry clears `delivered_at`, preserving the event-state constraint.
- The worker's manual-retry completion SQL casts nullable text parameters explicitly, avoiding PostgreSQL's inconsistent inferred parameter type error.
- Retry history now retains the final manual-request receipt alongside its channel attempts, so the UI can replace a `queued` receipt only after reading the backend's terminal status.
- Simulator transport/refusal faults now apply the optional channel and SKU scope and replace/reset prior fault state.
- The Sync page marks a realtime update only after its API snapshot has succeeded. The responsive browser scenario creates a real inventory adjustment, interrupts SSE, and compares the recovered Sync, Inventory and channel listing snapshots against API readback.
- Runtime and proposed OpenAPI contracts include retry history and retry request routes, and the contract validator recognizes the deployed admin write route.
- The Seller lockfile was updated with compatible dependency resolutions; audit reports no vulnerabilities.

## Verification

- `go test -mod=readonly -p 1 -tags=integration -count=1 -timeout=7m ./...` — passed across all API packages, including real PostgreSQL migration, retry, stale acknowledgement, listing lease and contention coverage.
- Targeted PostgreSQL retry, scoped simulator fault, stale-ACK and stale-listing integration tests — passed against an isolated PostgreSQL database.
- `go vet ./...` — passed.
- `npm test` — 48 files, 427 tests passed.
- `npm run typecheck` — passed.
- `npm run build` — passed; Vite reports the existing large-chunk advisory.
- `npm run validate:contracts`, `npm run check:secrets`, `npm run api:check` — passed.
- `npm audit --audit-level=moderate` — 0 vulnerabilities.
- `npx playwright test e2e/sync-responsive.spec.ts e2e/sync-retry.spec.ts` — passed across desktop 1440×900 and mobile 390×844 against the isolated Compose API and PostgreSQL. The tests read back Sync/Inventory/Channels snapshots after SSE reconnect and exercise Admin refusal → retry → recovered receipt while asserting the business stock snapshot/version remains unchanged by retry.

## Limits

- The race detector could not run in this Windows Go environment because `CGO_ENABLED=0` and no C compiler is available.
- A run of the complete pre-existing Playwright directory exposed stale selectors and English labels in unrelated specs. The task-specific Sync/Inventory/Channels scenario was corrected and rerun successfully; unrelated legacy specs were not rewritten as part of this change.
- The simulator still exposes scoped transport/refusal failures only. It does not provide the full requested scenario API for configurable duplicate notification replay, notification reordering, delayed ACK/job processing, crash/restart scheduling, or network timeout after a completed delivery. Existing change-feed, hub-drop, stale-ACK, lease-recovery, version-guard and committed-order tests cover parts of that behavior, but those do not substitute for a complete configurable fault matrix.

## Environment isolation

Browser/API acceptance ran on the dedicated `datt-sync-acceptance` Compose project and a disposable PostgreSQL instance. The user's existing Compose database and workbook files were not modified by the test setup.

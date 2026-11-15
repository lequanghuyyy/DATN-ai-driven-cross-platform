# Allocation Outbox Optimization Evidence

## Environment and source

- PostgreSQL 17.11 in the local test container; each integration run uses the disposable schema created by internal/testdb.
- Source commit under test: `0af7245293558e7deb3a67ae043e50b903eeea8c` (the benchmark ran from the matching worktree before this code commit was created; evidence is committed separately).
- Measurements do not use production data or real marketplace credentials.
- Selector SQL under measurement is the branch implementation. The query itself was retained; changes in this task correct measurement and recovery cadence.
- The test fixtures add two demo variants from the syncing harness.

Raw artifacts:

- explain-before.txt: EXPLAIN with and without sync_events_variant_version.
- explain-after.txt: rerun including the production LIMIT 1 plan.
- query-measurement.json and query-measurement.txt: corrected root-buffer metrics over idle/history/burst/many-candidate cases.
- query-scaling.json and query-scaling.txt: legacy vs event query at 5k, 20k and 100k variants with production LIMIT 1.
- runtime-run-loop.json and runtime-run-loop.txt: worker Run loop, not direct Step calls.

## Root cause and query decision

The production selector starts with inventory_balances and active variant/product eligibility, then performs a lateral range lookup on sync_events for each candidate variant. With no event newer than the watermark, it still has to visit the active variant set and test allocation eligibility. In the 20k fixture EXPLAIN showed about 20,030 inventory balance rows and 20,030 event index probes. The root EXPLAIN counter was about 290k shared buffer hits for an idle LIMIT 1 query.

PostgreSQL 17 planned MAX(e.version) as Limit plus Index Scan Backward on sync_events_variant_version. Rewriting MAX as ORDER BY version DESC LIMIT 1 would duplicate the existing plan optimization, so no SQL rewrite was kept. The index is used for the variant/version range; it does not make discovery independent of the number of variants.

The index improved the event query compared with the same query without that index in one 20k EXPLAIN snapshot, but the event selector remained slower than the legacy Core scan in the same fixture:

| EXPLAIN query, 20k variants and 2k candidates | No event index | With event index |
|---|---:|---:|
| Test-only outbox GROUP BY shape | 183.2 ms / 583,846 root hits | 109.0 ms / 343,885 |
| Current Core + LATERAL selector | 215.3 ms / 538,293 | 103.2 ms / 298,293 |
| Legacy Core selector | 76.8 ms / 199,829 | 63.6 ms / 199,829 |

These are individual EXPLAIN snapshots, not percentiles. A second run had substantially different wall time with similar root-buffer counts; the raw logs preserve both runs.

The repeat EXPLAIN also captured the production LIMIT 1 plan: with the version index, Event query B took 438.1 ms / 298,293 root hits and the legacy query took 236.9 ms / 199,829 root hits in that run. This wall-time spread does not match the repeated query benchmark below, so treat the EXPLAIN time as noisy and use the root buffer count to understand work; the full plan is in explain-after.txt.

The test-only outbox GROUP BY shape reads/group history and cannot discover a membership-only joining/leaving change: eligibility can retain such a variant once an event exists, but without an event the selector has no row to start from. Outbox state cannot filter allocation work because delivered/dead events may still be newer than the allocation watermark. A global MAX(id) cursor is unsafe for transactions that commit out of order. A durable request table is excluded from this task. LISTEN/NOTIFY could reduce idle polls as a wake signal, but reconnect and missed-notification fallback would add operating paths; no such change was justified by these measurements.

ORDER BY b.updated_at,b.variant_id preserves oldest-balance-update-first selection with a stable UUID tie-break. It requires candidate evaluation/sort work; it is not strict FIFO by transaction commit time. A sustained update rate above plan completion has no hard starvation bound.

## Selector scaling, production LIMIT 1

The fixture has one delivered history event per variant and a new version-2 event for 1% of variants. Both queries return no rows when idle and one row for the changed query because production asks for LIMIT 1. The EXPLAIN root counters are one query plan each; p50 values use 20 warm samples and are descriptive.

| Variants | History rows | Changed | Event idle p50 / root hits | Legacy idle p50 / root hits | Event changed p50 / root hits | Legacy changed p50 / root hits |
|---:|---:|---:|---:|---:|---:|---:|
| 5,000 | 5,050 | 50 | 20.2 ms / 67,631 | 14.1 ms / 47,520 | 20.7 ms / 67,985 | 14.2 ms / 47,924 |
| 20,000 | 20,200 | 200 | 79.8 ms / 269,414 | 63.0 ms / 188,997 | 90.6 ms / 270,914 | 54.9 ms / 190,697 |
| 100,000 | 101,000 | 1,000 | 683.3 ms / 2,103,592 | 426.9 ms / 1,403,662 | 736.0 ms / 2,082,616 | 456.3 ms / 1,389,682 |

In this fixture, event discovery costs more DB work than the legacy Core query at all three sizes. At 100k variants, one idle candidate lookup measured about 683 ms p50 and 2.1 million root buffer hits. This is the primary evidence for retaining the existing query only as a correctness-preserving trigger mechanism, not claiming a query-efficiency win.

The separate 20k / 242k-history query run shows p50 86.6 ms idle and 86.4 ms after 60k more delivered historical events. Root EXPLAIN buffer hits were 290,143 for both. This supports that the version index avoids scanning all historical rows per variant; it does not remove the per-variant probe cost.

The previous Phase 04 performance parser summed Buffer counters across every EXPLAIN node. Child counters are cumulative, so that produced invalid multi-million per-query figures. The corrected parser takes the first/root Buffers line. database_buffer_hits_delta in the JSON is whole-test database statistics over repeated runs and is not a per-query EXPLAIN count.

CPU time was not isolated from concurrent PostgreSQL/container work well enough to report reliably. This is a local Windows development host with PostgreSQL 17.11 in the `datt-phase05-db` Docker container; the measurements are not production capacity estimates.

## Runtime Run loop

The new runtime benchmark runs AllocationOrchestrator.Run for both modes on the same 5,000-variant / 20-listing Simulator fixture, with the same policy and 100ms test ticker. Event recovery is set to 2 seconds in this accelerated test; production defaults are a 2-second allocation ticker and 30-second recovery interval.

| Mode | Samples | Commit to projected p50/p95 | Commit to applying p50/p95 | Commit to final verification p50/p95 | Missing-event to projected |
|---|---:|---:|---:|---:|---:|
| scan | 10 | 106 / 178 ms | 216 / 283 ms | 936 / 1,033 ms | 123 ms |
| event | 10 | 138 / 207 ms | 212 / 281 ms | 985 / 1,025 ms | 1,383 ms |

At the accelerated 100ms ticker, both modes issued 18 orchestrator queries over the 500ms idle window. This corresponds to the test cadence only; production query frequency is governed by the constructor’s 2-second allocation interval. Event recovery ran separately and the event missing-signal case waited for the next 2-second recovery pass. Ten samples are insufficient for a statistically reliable p95 comparison; values are retained as descriptive raw results. Each completed sample used one Simulator write and zero retries. No real marketplace API latency was measured.

## Recovery change and tests

Before the follow-up, Run invoked recovery synchronously before each Step, so a long adapter call could hold up the next recovery pass. The implementation now performs the startup recovery pass and then runs a context-owned recovery timer goroutine in the same process. It calls the standard Core planner only; it does not call a marketplace adapter. A slow Step can overlap recovery, while the existing session-level variant advisory lock and locked eligibility recheck prevent duplicate projected plans across event/recovery paths and API instances.

Integration coverage includes missing-event recovery, continuous event traffic, remote Push blocking, concurrent orchestrator instances, cancellation while waiting on the variant lease, restart recovery, plan/workflow exclusions, POS quota preservation and rollback behavior. See allocation_recovery_integration_test.go and the full test commands below.

Focused regression result: the allocation candidate, event-mode, Core-sync, recovery and rollback tests passed (`279.425s`); `go test ./internal/config` passed. The EXPLAIN, query, 5k/20k/100k scaling and Run-loop benchmark tests were run separately with their opt-in flags and produced the raw files above.

The full `syncing` integration package did not pass (`546.742s`). It reported failures including `TestAllocationOrchestratorPausesForUnimportedWooCommerceOrder`, manual inventory resync/reconciler cases, Shopify evidence persistence and several inventory/dispatcher tests (`invalid stock adjustment`, invalid order input or stale-state errors). The WooCommerce test was rerun alone and failed the same assertion. Its test uses the existing direct `Step` path, which was not changed here; the failure is recorded as unresolved rather than attributed to this recovery change. The focused allocation and recovery set still passed. The broad package log was not retained by the test runner.

## Reproduction

Run from apps/api after setting APP_ENV=test and DB_HOST, DB_PORT, DB_NAME, DB_USER, DB_PASSWORD, DB_SSLMODE to a disposable local PostgreSQL database. testdb creates and removes an isolated schema per test.

~~~powershell
$repo = git rev-parse --show-toplevel
$evidence = Join-Path $repo 'evidence/allocation-outbox-optimization'
$env:ALLOCATION_BENCHMARK_COMMIT = git rev-parse HEAD
$env:ALLOCATION_BENCHMARK_POSTGRES = '17.11'
$env:ALLOCATION_EXPLAIN = '1'
go test -tags integration -count=1 -run '^TestAllocationCandidateQueryPlans$' -v ./internal/modules/syncing/ *> (Join-Path $evidence 'explain.txt')

$env:ALLOCATION_PERF = '1'
$env:ALLOCATION_PERF_OUT = Join-Path $evidence 'query-measurement.json'
go test -tags integration -count=1 -timeout=30m -run '^TestAllocationOutboxQueryPerformance$' -v ./internal/modules/syncing/ *> (Join-Path $evidence 'query-measurement.txt')

$env:ALLOCATION_SCALE_BENCHMARK = '1'
$env:ALLOCATION_SCALE_OUT = Join-Path $evidence 'query-scaling.json'
go test -tags integration -count=1 -timeout=30m -run '^TestAllocationCandidateQueryScaling$' -v ./internal/modules/syncing/ *> (Join-Path $evidence 'query-scaling.txt')

$env:ALLOCATION_RUNTIME_BENCHMARK = '1'
$env:ALLOCATION_RUNTIME_BENCH_OUT = Join-Path $evidence 'runtime-run-loop.json'
go test -tags integration -count=1 -timeout=15m -run '^TestAllocationWorkerRunLoopBenchmark$' -v ./internal/modules/syncing/ *> (Join-Path $evidence 'runtime-run-loop.txt')

go test -count=1 ./internal/config/
go test -tags integration -count=1 -timeout=25m -run '^(TestEventCandidateDiscovery.*|TestShadow.*|TestScanMode.*|TestEventTriggerMode.*|TestUnknownTriggerMode.*|TestEventMode_.*|TestDispatcher_AllocationWait_DoesNotConsumeRetryBudget|TestDispatcher_ManualRetry_StaysQueuedThroughAllocationWait|TestRecovery.*|TestModeRollback.*|TestCoreSync.*)$' ./internal/modules/syncing/
~~~

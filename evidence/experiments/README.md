# Polling / allocation experiment evidence

Every run below was produced by `scripts/run-polling-experiment.ps1` (which calls
`go run ./cmd/experiment`) against the local PostgreSQL 17 test database. Each run migrated and
seeded its own isolated schema `datt_exp_*` and dropped it afterwards; the public schema was
never touched. Every channel in every run is `environment = 'simulated'` - nothing here was
produced by talking to a marketplace.

## Runs

| run | scenario | input_hash | Core confirmed / rejected | oversell | invariant violations |
| --- | --- | --- | --- | --- | --- |
| `a-to-b` | a-to-b | `1b2c8014d3957d8c26d5cbc856d176df709fc5a97d9c92c43aa4bc243d0946e4` | 1 / 0 | not_measured | none |
| `stale-channel` | stale-channel | `eb173e22297ef562cc64d9f02ba5e4cccac70dc12c878c5ca70489d5fff06237` | 3 / 8 | **measured: 8 orders / 8 units** | none |
| `contention` | contention | (no channel orders) | 4 / 6 | not_measured | none |
| `failure-recovery` | failure-recovery | `1b2c8014d3957d8c26d5cbc856d176df709fc5a97d9c92c43aa4bc243d0946e4` | 1 / 0 | not_measured | none |
| `traffic-seed42-run1` | traffic | `09a9b43de85edf1b76dbbf7268d8e14ea8e8d99af3e2abf5591a5691f2eb1d5a` | 134 / 2 | not_measured | none |
| `traffic-seed42-run2` | traffic | `09a9b43de85edf1b76dbbf7268d8e14ea8e8d99af3e2abf5591a5691f2eb1d5a` | 134 / 2 | not_measured | none |
| `traffic-seed43` | traffic | `1ba7372cf1bb190a27bede01125b727d07cfc99dfdbebbc8a7aec8f38e2d04bd` | 133 / 2 | not_measured | none |
| `traffic-burst` | traffic (burst) | `05a770aa5983b5f6e68e58342fb4ca4a9f2acd028eccd957d5ffc64e213f592d` | 134 / 3 | not_measured | none |

`traffic-seed42-run1` and `traffic-seed42-run2` printed the same input hash, which is the
reproducibility claim; `traffic-seed43` differs, which is the seed sensitivity check.

## What each scenario demonstrates

- **a-to-b**: both channels are published 10 from an on_hand of 20 with equal weights; a 2-unit
  sale on channel A moves the Core to 18; the next poll republishes 9 to both. See `run.log`.
- **stale-channel**: the Core sells 18 directly (a POS till, not a channel) without polling, so
  channel B still holds a publication of 10. Ten single-unit orders are then accepted by channel
  B; the Core confirms only 2 and rejects 8. `summary.json` records
  `oversell = measured, orders = 8, units = 8`, and the final poll republishes 0. The 8 rejected
  orders are in `orders.jsonl` with `channel_accepted = true` and a non-confirmed `core_status`.
- **contention**: 4 concurrent one-unit orders against 3 on hand and 6 against 1 on hand produce
  4 confirmations and 6 rejections, ending at 0/0 with no negative balance - exactly one winner
  for the last unit.
- **failure-recovery**: `Simulator.FailNext(1)` makes one push fail
  (`polling-attempts.jsonl` id 9, `status = failed`, `error = "simulated transport failure"`);
  the following cycle republishes the same version successfully (id 13) without letting the
  failed attempt overwrite the newer target.
- **traffic / traffic-burst**: the orderload generator drives both channels under a running
  poller. The simulated channels refuse orders beyond their last publication (`refused_by_channel`),
  and the Core is the final authority (`core_confirmed` / `core_rejected`). p50/p95 Core latency
  is in `summary.json`.

## Verification logs

- `verify-contracts.log` - `node scripts/verify-contracts.mjs` exits 0.
- `integration-run1.log`, `integration-run2.log` - two consecutive
  `go test -tags=integration -count=1 -timeout=10m ./...` runs, all packages `ok`, exit 0. These
  are the runs that exercise the migration-slot change in `internal/testdb`.

# Task 2 — Reproducibility and AI log fixtures

## What was already in the repository

The experiment runner already wrote a manifest, config, deterministic input JSONL, order outcomes, polling attempts, inventory/channel snapshots and summary. It used a stable logical start time and exported `config_hash` and `input_hash`. Existing raw evidence is preserved unchanged. The gaps were an automated cross-run verifier, explicit row-level fixture labels and provenance/split rules.

## Verify two runs

From repository root in Windows PowerShell:

```powershell
node scripts/verify-experiment-runs.mjs `
  evidence/experiments/traffic-seed42-run1 `
  evidence/experiments/traffic-seed42-run2
```

It writes `reproducibility.json` and `reproducibility.md` under `evidence/experiments/task2-reports/`. Exit code 1 means invalid evidence; argument errors return 2. The verifier checks required JSON and JSONL, input completeness/sequence uniqueness/contiguity, recomputed input/config hashes, counts, latency sample count, oversell status consistency, and Core inventory invariants. Order outcomes are compared by sequence on channel acceptance, Core status and reason. Publication-state differences are also retained; when they explain an outcome change on the same channel/variant, the report marks `scheduling_variance` and includes both raw rows.

Machine/runtime times, duration, poll steps and Core latency are reported as timing noise. They are not deterministic output claims and do not fail otherwise valid runs. The CLI does not require all decisions, latency or poll counts to match.

To compare and export the development fixtures, the script uses complete `task2-*` runs when present. If those folders are incomplete, it prints that fact and uses the preserved committed seed-42 pair and scenario fixtures:

```powershell
scripts/verify-task2.ps1 -ExportFixtures
```

Pass `-Run1` and `-Run2` to compare another pair. Export directly with:

```powershell
node scripts/export-sync-health-fixtures.mjs --out evidence/experiments/task2-fixtures `
  evidence/experiments/traffic-seed42-run1 `
  evidence/experiments/traffic-seed42-run2 `
  evidence/experiments/failure-recovery `
  evidence/experiments/stale-channel
```

Run the new verifier unit tests:

```powershell
node --test scripts/lib/experiment-evidence.test.mjs
```

Re-run source experiments, if the disposable PostgreSQL test database and `goose` are available:

```powershell
scripts/run-polling-experiment.ps1 -Scenario traffic -seed 42 -output evidence/experiments/task2-seed42-run1
scripts/run-polling-experiment.ps1 -Scenario traffic -seed 42 -output evidence/experiments/task2-seed42-run2
scripts/run-polling-experiment.ps1 -Scenario failure-recovery -seed 42 -output evidence/experiments/task2-failure
scripts/run-polling-experiment.ps1 -Scenario stale-channel -seed 42 -output evidence/experiments/task2-stale
```

Choose new output folders for new runs; the experiment writer truncates files in its output folder. Do not point it at an original evidence folder.

## Plan.xlsx acceptance mapping

The Task 2 row is on `LICH_LAM_VIEC`, dated 17 October 2026, and remains marked `Đang làm` in the source workbook; this implementation does not edit that plan. Its “Xong khi” text requires a reproducible fixture and labeled source logs with no final-evaluation leakage.

| Task 2 criterion | Evidence in this change | Result / limit |
| --- | --- | --- |
| Two runs with same seed and reproducible input | `evidence/experiments/traffic-seed42-run1` and `traffic-seed42-run2`; hashes/counts in `evidence/experiments/task2-reports/reproducibility.*` | Pass for the committed pair. Their `input_hash` and `config_hash` match. |
| Compare events/counts and show timing noise | `scripts/verify-experiment-runs.mjs`; report includes counts, per-sequence differences, publication-state variance, timestamps, poll steps and latency | Pass. The committed pair contains scheduling-related decision differences; do not interpret as strict output determinism. |
| Source-linked normal, fault and recovery fixtures | `evidence/experiments/task2-fixtures/sync-health-fixtures.jsonl` with schema in `docs/experiments/sync-health-dataset-schema.md` | Pass for available source runs; skipped superseded snapshots remain non-fault. |
| Keep source data traceable and original raw evidence intact | `dataset-manifest.json` contains source paths, IDs and SHA-256 digests | Pass. Exporter writes a separate derived folder. |
| Prevent evaluation leakage | `dataset-manifest.json` marks development-only and `final_evaluation: not_created`; exporter groups duplicate inputs; tested leakage guard | Pass for honest status and development grouping. No independent holdout is claimed. |
| Test verifier and fixture rules | `node --test scripts/lib/experiment-evidence.test.mjs` | Pass: 8/8 tests. |

## Checks run for this change

- `node --test scripts/lib/experiment-evidence.test.mjs` — 8 passed, 0 failed.
- `go test ./internal/experiment ./internal/modules/orderload ./internal/modules/syncing` — passed.
- `go test -tags=integration -count=1 -timeout=5m ./...` from `apps/api` with the local Compose PostgreSQL — all packages passed, exit 0.
- `node scripts/verify-experiment-runs.mjs evidence/experiments/traffic-seed42-run1 evidence/experiments/traffic-seed42-run2` — evidence valid and reproducibility criteria pass; 2 scheduling-linked decision differences are reported.
- `node scripts/verify-contracts.mjs` — failed at the `undeployed operation leaked into runtime contract` assertion in `scripts/verify-contracts.mjs:70`; this is separate from the Task 2 scripts and was not changed here.

The run folders named `task2-seed42-run1`, `task2-seed42-run2`, `task2-failure` and `task2-stale` were inspected during this task, but later contained only `run.log` when the verifier was executed. The reproducibility report and fixture export therefore use the complete preserved evidence directories named in the table above. The report is explicit about its source pair; it does not substitute the different observed counts from the transient folders.

## Task assessment

**PARTIAL.** The verifier, source-linked development fixtures, dataset policy, Windows commands and tests are in place and pass on the complete committed evidence. The latest `task2-*` copies could not be included in the saved report/fixture output because their JSON/JSONL files were no longer available at verification time. Re-run those experiments into new output folders and compare/export those exact records before marking the Plan.xlsx row complete. The independent final-evaluation set remains explicitly `not_created` by design.

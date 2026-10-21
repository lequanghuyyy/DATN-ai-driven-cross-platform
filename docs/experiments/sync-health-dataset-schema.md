# Sync Health Monitor fixture dataset

## Schema version

Each line in `evidence/experiments/task2-fixtures/sync-health-fixtures.jsonl` is one source-linked record with `schema_version: sync-health-fixture/v1`. The exporter preserves the source row identity (`id` or `sequence`) and index, with the run's `run_id`, scenario, seed, commit, config/input hashes and `simulated_only` metadata.

| Field | Meaning |
| --- | --- |
| `source.file`, `source.record_id`, `source.record_index` | Path within the evidence run and exact row identity for tracing back to raw JSONL. |
| `event_type`, `label`, `label_method` | Explicit event taxonomy, coarse label and rule/evidence used to assign it. |
| `channel_code`, `snapshot_version`, `status`, `core_status`, `core_reason`, `error` | Sync and order state as present in the raw source. Absent values remain absent. |
| `quantity`, `target_quantity`, `pushed_quantity`, `reported_quantity`, `oversell_quantity` | Quantities with their source meaning preserved. An unmeasured oversell is not encoded as zero evidence. |
| `latency_ms`, `latency_kind` | Emitted only if present in source. Kinds are `sync` and `core_order_processing`; they must not be combined as one measure. |
| `started_at`, `finished_at`, `accepted_at`, `core_decided_at` | Source timestamps, retained for traceability and timing analysis. |
| `error_code`, `error_category` | Normalized from explicit failure status/error when available. |

Labels include `normal`, `fault`, `recovery`, `non_fault`, `stale_inventory_conflict`, `normal_activity_no_error` and `unknown`. A traffic run is classified row by row. A `skipped` attempt is `non_fault` only where the source says the snapshot was superseded. A channel/Core conflict label requires `channel_accepted=true` and `core_status=insufficient_stock`; it does not assert negative Core stock. Unmatched records remain `unknown` rather than receiving an inferred label.

## Dataset provenance and split policy

`evidence/experiments/task2-fixtures/dataset-manifest.json` inventories source run IDs and SHA-256 digests for every source file. The exported fixture set is development-only. The repeated seed-42 `input_hash` is kept in one development group; repeated runs are not treated as independent inputs. Related failure/recovery rows remain in the same development set.

`final_evaluation.status` is `not_created`: the supplied evidence does not provide an independent final-evaluation run. The fixture is prohibited for final evaluation. Before creating a holdout, group by `input_hash` and by linked failure/recovery sequence, then reserve the independent groups before changing any monitor rules or training a model. Never random-split individual log rows.

These are simulated experiment records. They are evidence for tooling and data preparation, not live marketplace telemetry. No AI model is trained by this task.

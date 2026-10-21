# Experiment reproducibility report

- Valid evidence: **yes**
- Reproducibility criteria: **pass**
- Same logical input: **yes**
- Config hash match: **yes**
- Input hash match: **yes**

## Counts

| Run | Events | Channel accepted | Channel refused | Core confirmed | Core rejected |
| --- | ---: | ---: | ---: | ---: | ---: |
| traffic-seed42-run1 | 200 | 136 | 64 | 134 | 2 |
| traffic-seed42-run2 | 200 | 136 | 64 | 134 | 2 |

## Hashes

| Run | Config hash | Input hash |
| --- | --- | --- |
| traffic-seed42-run1 | 407e63b99849bff4457508c0d44edc2488461fae88cdd72ea2285ec1d5bb3d4b | 09a9b43de85edf1b76dbbf7268d8e14ea8e8d99af3e2abf5591a5691f2eb1d5a |
| traffic-seed42-run2 | 407e63b99849bff4457508c0d44edc2488461fae88cdd72ea2285ec1d5bb3d4b | 09a9b43de85edf1b76dbbf7268d8e14ea8e8d99af3e2abf5591a5691f2eb1d5a |

## Decision and publication differences

- Decision or scheduling-linked decision differences: 2
- Publication state differences without changed decisions: 130

### Decision differences
- Sequence 138 (scheduling_variance): channel_accepted, core_status, core_reason, channel_published, channel_available_before
  - Run 1: {"sequence":138,"source":"channel","channel_code":"exp-shop-a","external_order_id":"EXP-T-O-000138","external_listing_id":"EXPERIMENT-A-42","variant_id":"20000000-0000-4000-8000-000000000002","sku":"SHOE-001-BLK-42","quantity":2,"channel_published":3,"channel_available_before":2,"channel_accepted":true,"core_status":"insufficient_stock","core_reason":"insufficient stock","oversell_quantity":2,"latency_ms":24,"accepted_at":"2026-10-20T17:26:37.7492717Z","core_decided_at":"2026-10-20T17:26:37.7738263Z"}
  - Run 2: {"sequence":138,"source":"channel","channel_code":"exp-shop-a","external_order_id":"EXP-T-O-000138","external_listing_id":"EXPERIMENT-A-42","variant_id":"20000000-0000-4000-8000-000000000002","sku":"SHOE-001-BLK-42","quantity":2,"channel_published":5,"channel_available_before":0,"channel_accepted":false,"refusal_reason":"channel only holds 0 available but the order asks for 2","core_status":"not_submitted","oversell_quantity":0,"accepted_at":"2026-10-20T17:27:09.1610209Z"}
- Sequence 143 (scheduling_variance): channel_accepted, core_status, core_reason, channel_published, channel_available_before
  - Run 1: {"sequence":143,"source":"channel","channel_code":"exp-shop-b","external_order_id":"EXP-T-O-000143","external_listing_id":"EXPERIMENT-B-42","variant_id":"20000000-0000-4000-8000-000000000002","sku":"SHOE-001-BLK-42","quantity":1,"channel_published":2,"channel_available_before":0,"channel_accepted":false,"refusal_reason":"channel only holds 0 available but the order asks for 1","core_status":"not_submitted","oversell_quantity":0,"accepted_at":"2026-10-20T17:26:37.9467304Z"}
  - Run 2: {"sequence":143,"source":"channel","channel_code":"exp-shop-b","external_order_id":"EXP-T-O-000143","external_listing_id":"EXPERIMENT-B-42","variant_id":"20000000-0000-4000-8000-000000000002","sku":"SHOE-001-BLK-42","quantity":1,"channel_published":5,"channel_available_before":1,"channel_accepted":true,"core_status":"insufficient_stock","core_reason":"insufficient stock","oversell_quantity":1,"latency_ms":25,"accepted_at":"2026-10-20T17:27:09.2698358Z","core_decided_at":"2026-10-20T17:27:09.2951387Z"}

### Publication-only examples (first 5)
- Sequence 27: channel_published, channel_available_before; Run 1 {"channel_published":41,"channel_available_before":41}; Run 2 {"channel_published":50,"channel_available_before":42}
- Sequence 28: channel_published, channel_available_before; Run 1 {"channel_published":42,"channel_available_before":42}; Run 2 {"channel_published":50,"channel_available_before":41}
- Sequence 29: channel_published, channel_available_before; Run 1 {"channel_published":41,"channel_available_before":39}; Run 2 {"channel_published":50,"channel_available_before":40}
- Sequence 30: channel_published, channel_available_before; Run 1 {"channel_published":41,"channel_available_before":41}; Run 2 {"channel_published":50,"channel_available_before":36}
- Sequence 31: channel_published, channel_available_before; Run 1 {"channel_published":41,"channel_available_before":41}; Run 2 {"channel_published":37,"channel_available_before":37}

## Timing and scheduling noise

Execution timestamps, elapsed duration, polling steps and Core latency are reported as measurements. Timing values are not used to claim deterministic order decisions.

```json
{
  "started_at": [
    "2026-10-20T17:26:26.7852038Z",
    "2026-10-20T17:26:49.2733951Z"
  ],
  "finished_at": [
    "2026-10-20T17:26:39.6844053Z",
    "2026-10-20T17:27:10.3573194Z"
  ],
  "duration_seconds": [
    12.8992015,
    21.0839243
  ],
  "poll_steps": [
    7,
    11
  ],
  "core_latency_ms": [
    {
      "count": 136,
      "p50_ms": 60,
      "p95_ms": 87,
      "max_ms": 185
    },
    {
      "count": 136,
      "p50_ms": 77,
      "p95_ms": 277,
      "max_ms": 1352
    }
  ]
}
```

## Validation errors

- None.

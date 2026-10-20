# Livestream Order Load Simulator

The load simulator is an explicit development/test feature. It is disabled by default and cannot
be enabled with `APP_ENV=production`.

## Enable The Backend

Set `ORDER_LOAD_ENABLED=true` with `APP_ENV=development` or `APP_ENV=test`. The API worker stores
the deterministic input and response ledger in `order_load_runs` and `order_load_events` before
running the workload. Every event is sent through `orders.InboundService.Receive`, so inventory,
idempotency and the transactional outbox remain the production code paths.

The web surface is `/simulator/orders`. It requires an ADMIN session and only lists channels whose
database environment is `simulated` and whose status is `connected` or `syncing`.

## CLI

Generate only:

```bash
go run ./cmd/orderload --mode normal --seed 12345 --rate 10 --duration 60s \
  --max-events 1000 --catalog catalog.json \
  --shop-id 10000000-0000-4000-8000-000000000001 \
  --channel-id 30000000-0000-4000-8000-000000000001 \
  --dry-run --output evidence/load-runs/normal/input.jsonl
```

Send to the local API only:

```bash
go run ./cmd/orderload --mode burst --seed 12345 --rate 10 --burst-rate 100 \
  --burst-after 20s --burst-duration 10s --duration 60s \
  --catalog catalog.json --shop-id SHOP_UUID --channel-id SIMULATED_CHANNEL_UUID \
  --token "$ORDERLOAD_TOKEN" --output evidence/load-runs/burst/input.jsonl
```

`--base-url` accepts only `localhost`, `127.0.0.1` or `::1` over HTTP. The CLI never accepts a
remote destination, writes the bearer token, resets stock, or invokes a shell command. `--replay`
reads the raw JSONL input and reuses the original event IDs, so replaying into an existing database
is an idempotency replay rather than a new sale.

Each output directory contains `input.jsonl`, `results.jsonl`, `config.json`, `summary.json`, and
`manifest.json`. The input hash excludes runtime send/receive timestamps and is stable for the
same generator version, seed, config, start timestamp and catalog order.

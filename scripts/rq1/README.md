# RQ1 · Capacity and coverage of inventory reconciliation

This extension keeps the original database-driven polling scenarios intact. It adds two distinct experiments.

* `go run ./cmd/experiment rq1` replays H&M order counts with a logical minute clock using the same per-listing sale decision as the original channel model. The replay is audit-only. It never invokes a live connector.
* `TestRQ1Step` measures real calls to the repository's `Reconciler.Step` and `Simulator.ReadStock` on a private PostgreSQL schema populated with the same article IDs. Stock is static and synchronized. This probe isolates scheduling and timeouts from the demand process. It does not replay H&M orders or impose a webhook lag.

## Inputs

Use Python 3.12 with NumPy. [H&M Parquet mirror](https://huggingface.co/datasets/dinhlnd1610/HM-Personalized-Fashion-Recommendations) supplies the article and transaction shards. The evidence bundle includes the extraction helper, file checksums, the aggregate input and protocol. No customer identifier is used. To regenerate the cohort from the eight extracted files named part0.npz through part7.npz, run the following from the repository root. Use a new output directory. Example for PowerShell.

```powershell
$run = (New-Item -ItemType Directory -Path ./rq1-local).FullName
python scripts/rq1/prepare_hm.py ./hm-cache "$run/hm.csv"
Push-Location apps/api
go test ./internal/experiment ./cmd/experiment
go run ./cmd/experiment rq1 -hm "$run/hm.csv" -output "$run/replay"
Pop-Location
python scripts/rq1/analyze.py "$run/replay" "$run/hm.csv"
```

The replay accepts exactly 10,000 unique numeric article IDs in sampled order. The first two counts per ID cover 56 historical days. Each subsequent pair is a day's demand on source channels 1 and 2 for 14 days, beginning 2019-07-01. One transaction line is one requested unit. EX01 through EX04 use nested subsets of 100, 1,000, 5,000 and 10,000 IDs. EX05 and EX06 split each of the two source streams into two simulated branches, conserving demand. Splitting and rounding can change total allocated stock. Compare EX05 with the matched cap-only and lag-only controls to isolate the two changes in EX06.

One tick ends one minute. Opening quantities reset daily, as do scan cursors. The Core state lags through a deterministic delay between selling the last available unit and the Core learning about that sale. The episode starts during the sale minute. A read at its end scores a delay of one. Observation extends for lag minus one ticks after closing to avoid censoring. There is one opportunity per exhausted listing per day. The scheduling model has no access to the future sell-out time. The evaluation intersects the resulting independent scan schedule with the episode windows. Schedules are fixed sorted SKU prefix, cyclic and alternating cyclic with the 20% highest historical sales-to-opening-stock ratios. Ties are resolved by SKU. A scan includes all listings of each chosen variant.

`events.csv` lists the onset minute (zero-based) and the integer delay for each policy, with zero for undetected. `daily.csv` has counts and scan metrics by day and seed. In `summary.csv`, recall, by5 and first_hour_pct are percentages. Counts are means of 14-day totals over six paired seeds. A blank scan time means no complete scan. Quantiles are conditional on detection. The JSON includes paired percentile bootstrap intervals over days and separately over SKU, with the seed draws aggregated before sampling. The SKU analysis holds the schedules fixed. All estimates are conditional on the particular catalogue and simulator assumptions.

## PostgreSQL probe

Use an isolated disposable **local** PostgreSQL test instance with pg_trgm available and goose on PATH. Set APP_ENV=test, RQ1_PG_PORT, RQ1_PG_USER and PGPASSWORD in the process. The account must be able to migrate a new schema in the postgres database. The test creates an isolated schema per scenario and drops that schema on exit. It loads a static catalogue at migration 128 and runs all remaining migrations before timing. This models existing mappings upgraded in place. IDs match canonical SKU values on purpose. Each eligible listing holds one unit.

```powershell
$env:RQ1_HM_CSV = "$run/hm.csv"
Push-Location apps/api
go test -count=1 -timeout=15m -v -run '^TestRQ1' ./internal/experiment 2>&1 | Tee-Object "$run/observed.log"
Pop-Location
python scripts/rq1/probe.py "$run/observed.log" "$run/probe.csv"
```

Three immediate cycles per case use the default Step timeout, without waiting through the one-minute timer. EX06 returns a deferred read after 100 adapter calls within one cycle if the deadline permits it to reach that many. A passing timeout observation means a non-empty prefix was read and that the scanned variants match the expected prefix. It does not imply completion of a batch. The measured successful reads can include a final read whose subsequent audit record did not commit before cancellation. Replays assume a full virtual read budget and exclude connection, lease and SQL overhead. Use the two measurements separately.

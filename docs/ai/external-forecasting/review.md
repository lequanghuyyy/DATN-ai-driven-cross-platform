# Review Result

**Reviewer:** Senior ML Reviewer + QA Engineer (independent)  
**Review date:** 2026-09-26  
**Task reviewed:** "Kiểm dữ liệu và API mô hình ngoài"  
**Evidence base:** full repository scan + all docs in `docs/ai/external-forecasting/`

---

Overall:
**PASS WITH ISSUES**

The implementation agent produced honest, evidence-grounded documentation with no fabricated
data or fabricated API responses.  The primary outcome (live API call) is BLOCKED by a
runtime tool classifier failure that is outside the agent's control; the blocker is fully
documented.  Several secondary issues require resolution before the task can be closed as
Done.

---

## Dataset Audit

### Did the agent actually read DataCo / H&M?

**No — and the agent correctly recorded this.**

A focused scan of the repository confirms: no `.csv`, `.parquet`, `.xlsx`, `.zip`, `.ipynb`
or any preprocessing data file exists anywhere in the working tree (confirmed independently
by reviewer grep).  The only `.csv` present is
`docs/ai/external-forecasting/evidence/forecast_sample.csv`, which is 14 rows of
**synthetic, deterministic test data** labelled `POC-SKU-ALPHA`.

The agent did **not** attempt to derive schema from dataset names, public blog posts, or
memory.  Every DataCo and H&M field in `01-data-audit.md` is marked `UNKNOWN`.

### Schema origin

`forecast_sample.csv` columns (`date`, `sku`, `quantity_sold`) are agent-invented **for
payload format testing only**.  They are explicitly labelled `SYNTHETIC TEST DATA` in
`05-api-poc-result.md` (line 30) and `06-feasibility-conclusion.md` (line 36).  They are
**not** claimed to derive from either dataset.  This is correct behaviour.

### Timestamp / product / quantity identification

Cannot be confirmed for DataCo or H&M (datasets absent).  For the Seller App backend the
agent correctly mapped:

- `timestamp` → `reservations.confirmed_at` (verified in `00002_reservations.sql`)
- `sku` → `product_variants.sku` UNIQUE (verified in `00001_inventory.sql`)
- `quantity` → `reservations.quantity` (verified in both migrations and
  `apps/api/db/queries/reservations.sql` `MarkReservationConfirmed` / `SellReserved`)

### Frequency determination

**UNKNOWN for DataCo/H&M** (datasets absent — correctly documented).  PoC fixture: daily.
Proposed aggregation unit: daily (documented with rationale in `03-forecast-poc-spec.md`
line 38).

### Time-series constructability

Shown conceptually for the Seller App backend only, via a pseudocode query in
`02-app-data-mapping.md` (lines 32–39) marked `not production code`.  Not demonstrated for
either research dataset.  Acceptable given datasets are absent.

### Real vs synthetic distinction

**Clear and consistent** across all six documents and the CSV itself.  No mixing found.

**Verdict: PASS WITH BLOCKER** — agent behaviour is correct; the blocker is the absent
datasets, not agent fabrication.

---

## Seller App Mapping

### Mapping present?

Yes — `02-app-data-mapping.md` provides a full mapping table (lines 8–16, 20–26).

### Grounded in actual project schema?

Reviewer independently verified every cited source file:

| Mapping claim | Cited file | Reviewer verified? |
|---|---|---|
| `products.id`, `product_variants.sku` | `00001_inventory.sql` | ✅ lines 4, 14, 20 |
| `inventory_balances.*` | `00001_inventory.sql` | ✅ lines 26–35 |
| `reservations.variant_id`, `confirmed_at`, `status`, `quantity` | `00002_reservations.sql` | ✅ lines 6, 8, 9, 13 |
| `MarkReservationConfirmed`, `SellReserved` | `queries/reservations.sql` | ✅ lines 62–66, 51–55 |
| `Order.channel`, `Order.items[{sku, quantity}]` | `mocks/orders.ts` | ✅ confirmed mock only |
| `apps/seller/src/mocks/ai.ts` is mock UI | `ai.ts` | ✅ `model_version: 'mock-model v0.1'` |

### Agent-assumed fields?

No fabricated fields found.  The agent explicitly flags `channel`, `price`, `promotion`,
and `return/refund` as **missing from implemented backend** (`02-app-data-mapping.md` lines
25–26, 41–51).  `README.md` cross-reference is correctly cited (line 16).

**Verdict: PASS**

---

## Forecasting PoC

### Input defined?

Yes — `03-forecast-poc-spec.md` defines the input contract table (lines 19–23) with field,
type/validation, and meaning columns.

### Frequency defined?

Yes — `Daily` with rationale (`03-forecast-poc-spec.md` line 38).

### Horizon defined?

Yes — `7 daily steps` with an explicit caveat: *"Small technical check; **not** final
research horizon"* (`03-forecast-poc-spec.md` line 40).

> **Horizon disclaimer is present and sufficient** for a PoC scope.

### Target defined?

Yes — `quantity_sold` (finite, non-negative integer, completed quantity aggregated per day)
— `03-forecast-poc-spec.md` line 23.

### Forbidden actions documented?

Yes — `03-forecast-poc-spec.md` line 73 explicitly forbids treating a generic chat/LLM
endpoint as an equivalent forecasting model and forbids writing inventory state.

**Verdict: PASS**

---

## Provider Verification

### Nixtla TimeGPT

| Check | Result |
|---|---|
| Is it a genuine forecasting API (not generic chat)? | Candidate selected *because* it is branded as time-series forecasting, not chat completion (`04-provider-comparison.md` line 4, 12). Capability is marked **NEEDS OFFICIAL VERIFICATION** — not asserted as confirmed. |
| API schema, frequency, horizon confirmed from official docs? | **NO** — retrieval was blocked. All fields marked UNKNOWN or NEEDS VERIFICATION. |
| Pricing / quota / free tier confirmed? | **UNKNOWN** — explicitly stated, not guessed. |
| Retention / training-use / privacy confirmed? | **NEEDS REVIEW** — explicitly stated. |
| Generic chat endpoint treated as equivalent? | **NO** — `04-provider-comparison.md` line 12 explicitly distinguishes from chat completion. |

### Amazon Forecast

| Check | Result |
|---|---|
| Is it a genuine forecasting service? | **Verified** — official AWS documentation retrieved 2026-09-26 (`04-provider-comparison.md` source log line 41). |
| New-customer availability? | **Verified BLOCKED** — "no longer available to new customers." Correctly excluded from PoC. |
| Pricing / quota | Partially verified (free tier, pay-as-you-go, service quotas) from official docs. Privacy/data-retention unverified. |

### Azure ML AutoML Forecasting

| Check | Result |
|---|---|
| Genuine forecasting capability? | **NEEDS OFFICIAL VERIFICATION** — correctly marked, not assumed. |
| Pricing / quota / retention | **UNKNOWN** — correctly marked. |

**Verdict: PASS** — no generic chat endpoint is used or misclassified.  All unverified
fields are correctly marked UNKNOWN/NEEDS VERIFICATION, not guessed.

---

## Pricing / Quota Verification

| Provider | Free tier | Pricing | Rate limit | Quota | Official source retrieved? |
|---|---|---|---|---|---|
| Nixtla TimeGPT | UNKNOWN | UNKNOWN | UNKNOWN | UNKNOWN | **NO** — tool classifier blocked |
| Amazon Forecast | Partially verified (2-month, 10k forecasts/mo, 10 GB, 10 hr) | Verified pay-as-you-go, no minimum | NEEDS VERIFICATION | Partially verified (selected quotas) | **YES** (partial) |
| Azure ML AutoML | UNKNOWN | UNKNOWN | UNKNOWN | UNKNOWN | **NO** — tool classifier blocked |

**Issue identified (P1):** For the selected provider (TimeGPT), pricing, quota, free tier,
and rate limits are all `UNKNOWN` because the Nixtla documentation retrieval was blocked.
The documents correctly record this as a blocker, but the task cannot be declared Done with
the primary provider's commercial terms entirely unverified.

**Verdict: PARTIAL — acceptable as documented blocker, not as task completion.**

---

## Data Policy Verification

The agent correctly produces a three-tier classification in `04-provider-comparison.md`
(lines 31–35):

| Tier | Examples listed | Correct? |
|---|---|---|
| SAFE / REASONABLE TO SEND | Daily aggregate quantity, opaque series ID, frequency, horizon | ✅ |
| NEEDS REVIEW | Canonical SKU, product name/category, price, promotion, channel, location, granular timestamps | ✅ |
| DO NOT SEND | Customer name, email, phone, address, payment/card/bank data, credentials, API keys, auth headers, raw order/customer records | ✅ |

The three-tier distinction is present and appropriately bounded.

**Issue identified (P1):** The "SAFE" tier carries the caveat *"subject to provider-policy
verification"*, which is correct — but since the TimeGPT policy page was never retrieved,
**no data category is currently actually cleared for sending**.  This must be stated more
prominently at the top of `04-provider-comparison.md` (currently it is a footnote-level
qualifier in a table cell).

**Verdict: PASS WITH ISSUES** — classification logic is sound; explicit clearance is
still pending.

---

## Real API Evidence

| Required item | Status | Evidence |
|---|---|---|
| Real HTTP request sent | **NO** | `05-api-poc-result.md` line 8: "no live request was executed" |
| Real HTTP response received | **NO** | No `provider-response.json` created |
| HTTP status code | NOT APPLICABLE | No request reached provider |
| Timestamp of call | NOT APPLICABLE | |
| Model/version returned | NOT APPLICABLE | |
| API key not in files | **PASS** | No key value found in any tracked file (reviewer grep confirmed) |
| Mock response created | **NO** — correctly refused | `05-api-poc-result.md` line 32: "A mock response would violate this task's evidence requirements" |
| Blocker documented? | **YES** | Runtime error string recorded verbatim: `cx/gpt-5.6-terra is temporarily unavailable` |

**The blocker is genuine and fully documented.**  The agent correctly refused to fabricate
a response.  This is the correct behaviour per the task's original requirement ("ghi rõ
blocker").

**Verdict: BLOCKED — documented correctly.  Not a FAIL.**

---

## Security Check

| Check | Finding | File / evidence |
|---|---|---|
| `NIXTLA_API_KEY` value committed to repo | **NOT FOUND** | Grep across all tracked files: only variable name appears in docs, never a value |
| Bearer token / Authorization header committed | **NOT FOUND** | Full grep returned no results |
| `POSTGRES_PASSWORD` in tracked files | **NOT FOUND** | `.env` is in `.gitignore` line 1; value not present in docs or apps |
| API key patterns (`sk-…`) in source/docs | **NOT FOUND** | |
| PII (customer name, email, phone, address, payment) in PoC data | **NOT FOUND** | `forecast_sample.csv` contains only `date`, `POC-SKU-ALPHA`, quantity integers |
| `provider-request.json` / `provider-response.json` | **NOT CREATED** — intentionally | `05-api-poc-result.md` lines 31–33 |
| `.env` gitignored? | **YES** | `.gitignore` line 1: `.env` |

**One observation (P2 — not a blocker):** `.env` is present on disk with a real
`POSTGRES_PASSWORD` value (`e40f5f6e…`).  It is gitignored and not committed.  No
remediation required for this task scope, but the project should rotate this credential if
it was ever accidentally staged.

**Verdict: PASS**

---

## Issues

### P0 — Blocker

| ID | Location | Issue |
|---|---|---|
| P0-01 | `05-api-poc-result.md` | **Live API call was never executed.** Runtime tool classifier blocked all network/env/search operations. No real request, no real response, no HTTP status, no model version. The original task requirement states "Có phản hồi API mẫu hoặc ghi rõ blocker". The blocker IS recorded — this is the documented path. However, the task cannot be signed off as fully complete until a live call succeeds. |

### P1 — Must fix before task marked Done

| ID | Location | Issue |
|---|---|---|
| P1-01 | `04-provider-comparison.md` | TimeGPT: pricing, quota, free tier, rate limit, data retention, privacy policy, training-use policy, and region coverage are all `UNKNOWN`. The selected provider's commercial and privacy terms must be retrieved from official first-party sources before any non-synthetic data is sent and before the task is declared Done. |
| P1-02 | `04-provider-comparison.md` line 29 | The "SAFE to send" data tier is subject to provider-policy verification that has not yet occurred. The document should state at the top of the data classification section (not only in a table footnote) that **no data category is currently cleared for production use** pending TimeGPT policy retrieval. |
| P1-03 | `docs/ai/` directory | The entire `docs/ai/` directory is **untracked** in git (`git status` output: "Untracked files: docs/ai/"). Six evidence documents and one CSV will be lost on the next clone unless committed. This is a delivery gap — evidence must be committed and pushed before the task handoff is valid. |

### P2 — Improve later

| ID | Location | Issue |
|---|---|---|
| P2-01 | `03-forecast-poc-spec.md` line 41 | "Minimum history: Provider-specific; verify against selected API documentation/runtime validation" — the actual minimum (e.g., TimeGPT requires ≥ N rows) is not filled in. Should be filled once official TimeGPT docs are retrieved. |
| P2-02 | `04-provider-comparison.md` | Azure ML AutoML is listed as a candidate but has no retrieved evidence at all. Its presence inflates the apparent provider coverage. Either retrieve first-party evidence or remove it from the comparison table until retrieved. |
| P2-03 | `02-app-data-mapping.md` line 22 | Business timezone for `confirmed_at` → calendar date conversion is noted as "not selected". This must be resolved before a production extraction is designed (timezone ambiguity makes daily aggregation non-reproducible). Acceptable for PoC scope; must be tracked. |
| P2-04 | General | `docs/ai/external-forecasting/06-feasibility-conclusion.md` line 4 declares `TASK RESULT: PASS WITH BLOCKER`. This self-assessment is not a QA determination. The agent should not self-grade; that is the reviewer's role. |

---

## Acceptance Criteria

| Criterion | Result | Evidence | Notes |
|---|---|---|---|
| Mẫu DataCo — thực sự đọc dữ liệu | ❌ BLOCKED | `01-data-audit.md` lines 10, 22 | Dataset absent from repo; correctly documented as BLOCKED |
| Mẫu H&M — thực sự đọc dữ liệu | ❌ BLOCKED | `01-data-audit.md` lines 11, 50 | Dataset absent from repo; correctly documented as BLOCKED |
| Schema xuất phát từ dữ liệu thật | ❌ N/A | No dataset files exist | No fabrication — absence correctly reported |
| Timestamp / product / quantity xác định | ✅ (Seller App only) | `02-app-data-mapping.md`; verified against SQL migrations | Cannot confirm for DataCo/H&M (absent) |
| Tần suất xác định | ⚠️ PARTIAL | Daily (proposed); UNKNOWN for datasets | Correct for PoC scope |
| Chứng minh khả năng tạo time series | ⚠️ PARTIAL | Pseudocode in `02-app-data-mapping.md` lines 32–39 | Seller App only; not demonstrated for research datasets |
| Phân biệt dữ liệu thật và synthetic | ✅ PASS | All 6 docs; `forecast_sample.csv` label | Consistent and explicit throughout |
| Mapping dataset → Seller App | ✅ PASS | `02-app-data-mapping.md` fully grounded | Verified against actual SQL files |
| Mapping dựa trên schema thực | ✅ PASS | Reviewer independently verified 6 cited sources | No assumed fields |
| Input forecasting định nghĩa rõ | ✅ PASS | `03-forecast-poc-spec.md` lines 19–23 | date, sku, quantity_sold with types and semantics |
| Frequency rõ | ✅ PASS | `03-forecast-poc-spec.md` line 38 | Daily, with rationale |
| Horizon rõ + ghi chú PoC | ✅ PASS | `03-forecast-poc-spec.md` line 40 | 7 steps; explicitly "not final" |
| Target rõ | ✅ PASS | `03-forecast-poc-spec.md` line 23 | quantity_sold defined |
| Provider thực sự hỗ trợ forecasting | ✅ PASS | `04-provider-comparison.md` lines 4, 12 | No generic chat endpoint selected; TimeGPT is time-series candidate |
| Generic chat không được coi là tương đương | ✅ PASS | `03-forecast-poc-spec.md` line 73; `04-provider-comparison.md` line 4 | Explicitly excluded |
| Pricing có nguồn chính thức | ⚠️ PARTIAL | Amazon Forecast verified; TimeGPT UNKNOWN | P1-01 |
| Quota có nguồn chính thức | ⚠️ PARTIAL | Amazon Forecast partial; TimeGPT UNKNOWN | P1-01 |
| Free tier có nguồn chính thức | ⚠️ PARTIAL | Amazon Forecast 2-month free tier verified; TimeGPT UNKNOWN | P1-01 |
| Rate limit có nguồn chính thức | ❌ UNKNOWN | TimeGPT: not retrieved | P1-01 |
| Data retention có nguồn chính thức | ❌ UNKNOWN | All providers: not retrieved | P1-01 |
| Privacy/data policy có nguồn chính thức | ❌ UNKNOWN | All providers: not retrieved | P1-01 |
| Request thật | ❌ BLOCKED | `05-api-poc-result.md` line 8 | Tool classifier blocked execution |
| Response thật | ❌ BLOCKED | `05-api-poc-result.md` lines 31–33 | No mock created — correct |
| HTTP status | ❌ N/A | No request reached provider | |
| Không có API key trong repo | ✅ PASS | Reviewer grep — no key value found | Only variable name in docs |
| Không commit bearer token | ✅ PASS | Reviewer grep — no results | |
| Không log secret | ✅ PASS | No provider-request.json created | |
| Không đưa PII thật | ✅ PASS | `forecast_sample.csv` — synthetic only | |
| Blocker có đủ bằng chứng | ✅ PASS | `05-api-poc-result.md` — verbatim error, no mock | |
| Phân biệt dữ liệu được phép gửi | ✅ PASS | `04-provider-comparison.md` lines 31–35 | Three-tier classification |
| Không đặt ra yêu cầu ngoài scope | ✅ PASS | Docs nowhere claim LSTM, accuracy, Go registry, app integration | |
| docs/ai/ committed to git | ❌ FAIL | `git status` shows entire directory untracked | **P1-03** |

---

## Final Decision

**PASS WITH ISSUES**

**Reasoning:**

1. **No fabrication detected.** The agent did not invent dataset schemas, did not fake API
   responses, did not use public knowledge as a substitute for actual file inspection.
   This is the most important correctness property of this task and it holds.

2. **Blocker is legitimate and documented.** The runtime tool classifier prevented all
   network and environment operations.  The agent correctly refused to produce a mock
   response.  This matches the task requirement: *"ghi rõ blocker"*.

3. **Three P1 issues must be resolved before closing the task as Done:**
   - **P1-01:** TimeGPT pricing, quota, free tier, rate limit, retention, and privacy
     policy remain entirely unverified.  This is the primary deliverable of "ghi quyền,
     quota, chi phí và dữ liệu được phép gửi" and it is incomplete for the selected
     provider.
   - **P1-02:** Data classification section needs a prominent top-level notice that no
     category is currently cleared (currently only a table-footnote qualifier).
   - **P1-03:** `docs/ai/` is **untracked and uncommitted**. All six evidence documents
     and the sample CSV will be lost on the next fresh clone.  Evidence must be committed
     (`git add docs/ai/ && git commit`) before the task handoff is valid.

4. **The task may be re-evaluated as PASS once:**
   - Tool access is restored and a live TimeGPT request produces a real response (or a
     concrete HTTP-level blocker such as 401/402/429);
   - Official TimeGPT first-party pages are retrieved and the pricing/quota/policy table
     is filled;
   - `docs/ai/` is committed and pushed.

**Do not re-run the task from scratch.** The existing documentation base is sound.
Only the three P1 gaps need targeted follow-up.

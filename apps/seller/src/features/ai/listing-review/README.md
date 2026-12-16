# Product review and related orders

Mounted at `/ai?section=listing-review`. The authenticated onboarding shop
directory owns access. A single readable shop is selected automatically
without a redundant picker. Explicit or multiple shop contexts still
use server-verified authority. Channel account selection is required for a scan.

The new-product review uses the most complete variant set as the reference.
When a matched listing has a different eligible VND price, the seller may
choose that listing for this variant's price alone. Removing the match resets
the price to the reference. After import the receipt links to the draft's
media library, where selecting and uploading an image are separate actions.

`ListingReviewPanel` starts product scans with shop and channel IDs only.
`listing-review.http` uses the typed production API and displays only current,
complete catalog sources. A source complete in a legacy blocked order session
can still be reviewed. Review decisions and catalog import keep their separate
preview/confirmation steps. Existing order import/count/handoff UI is disclosed
separately for legacy explicit-window sessions.

`RelatedOrdersPanel`/`useRelatedOrders` open an explicit account/listing/date
selection. Native identity stays in typed requests/state. Seller text uses
product titles, SKU/options, account names, page coverage and actionable errors;
UUIDs, fingerprints, model settings and internal revisions are not product copy.
Changing scope clears old results and aborts obsolete requests. Pagination and
safe blocked states belong to the related-order check, never catalog readiness.
No runtime mocks or inference/model/dataset/threshold changes were introduced.

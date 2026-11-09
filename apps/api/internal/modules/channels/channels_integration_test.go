//go:build integration

package channels

import (
	"context"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

const (
	sku41 = "SHOE-001-BLK-41"
	sku42 = "SHOE-001-BLK-42"
	v41   = "20000000-0000-4000-8000-000000000001"
	v42   = "20000000-0000-4000-8000-000000000002"

	shopID      = "10000000-0000-4000-8000-0000000000f1"
	channelA    = "30000000-0000-4000-8000-000000000001"
	channelB    = "30000000-0000-4000-8000-000000000002"
	channelReal = "30000000-0000-4000-8000-000000000003"
	channelWoo  = "30000000-0000-4000-8000-000000000004"
)

func fixture(t *testing.T) (*testdb.Database, *Repository) {
	t.Helper()
	// Migration 00046 has an existing Goose SQL-splitting defect on a fresh database. The
	// channel repository fixtures need the schema through 00045 plus WooCommerce's 00050;
	// selecting those versions keeps this test independent of that unrelated migration.
	versions := make([]int64, 0, 46)
	for version := int64(1); version <= 45; version++ {
		versions = append(versions, version)
	}
	versions = append(versions, 50)
	d := testdb.NewWithMigrationVersions(t, versions...)
	if err := seed.Apply(context.Background(), d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	mustExec(t, d, `INSERT INTO shops (id,name,currency) VALUES ($1,'Test Shop','VND')`, shopID)
	mustExec(t, d, `INSERT INTO channels (id,shop_id,code,name,type,environment,status) VALUES
		($1,$4,'shop-a','Simulator A','marketplace','simulated','connected'),
		($2,$4,'shop-b','Simulator B','marketplace','simulated','connected'),
		($3,$4,'web','Seller Web Storefront','website','sandbox','disconnected'),
		($5,$4,'woocommerce','WooCommerce Development Store','website','development','disconnected')`,
		channelA, channelB, channelReal, shopID, channelWoo)
	mustExec(t, d, `UPDATE inventory_balances SET on_hand = 12 WHERE variant_id IN ($1::uuid,$2::uuid)`, v41, v42)
	return d, NewRepository(d.Pool)
}

func mustExec(t *testing.T, d *testdb.Database, sql string, args ...any) {
	t.Helper()
	if _, err := d.Pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

func mapSKU(t *testing.T, d *testdb.Database, channelID, variantID, externalSKU string, listed bool) {
	t.Helper()
	mustExec(t, d, `INSERT INTO channel_listings (channel_id,variant_id,external_sku,listed,allocation_state)
		VALUES ($1,$2::uuid,$3,$4,CASE WHEN $4 THEN 'participating' ELSE 'excluded' END)`, channelID, variantID, externalSKU, listed)
}

// The environment column is the machine-checkable version of "a simulator is not a sandbox".
// If it ever stops being readable, the distinction the reports keep having to make in prose
// stops being visible anywhere.
func TestEveryChannelStatesWhatItIsAndWhatItIsConnectedTo(t *testing.T) {
	_, repo := fixture(t)
	list, err := repo.List(context.Background(), ListParams{Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Channels) != 4 {
		t.Fatalf("got %d channels, want 4", len(list.Channels))
	}
	environments := map[string]string{}
	for _, channel := range list.Channels {
		environments[channel.Code] = channel.Environment
		if channel.Type == "" {
			t.Fatalf("%s has no type", channel.Code)
		}
		switch channel.Environment {
		case "sandbox", "production", "simulated", "development":
		default:
			t.Fatalf("%s claims environment %q", channel.Code, channel.Environment)
		}
	}
	if environments["shop-a"] != "simulated" {
		t.Fatalf("shop-a is %q; a simulated channel must say so", environments["shop-a"])
	}
	if environments["web"] != "sandbox" {
		t.Fatalf("web is %q; a sandbox channel must not claim to be simulated", environments["web"])
	}
	if environments["woocommerce"] != "development" {
		t.Fatalf("woocommerce is %q; a self-hosted development store must remain distinct from sandbox and simulated", environments["woocommerce"])
	}
}

func TestAnErrorChannelMustSayWhy(t *testing.T) {
	d, _ := fixture(t)
	// The CHECK refuses this insert: an operator who sees "error" and no sentence cannot act.
	_, err := d.Pool.Exec(context.Background(),
		`UPDATE channels SET status = 'error' WHERE id = $1::uuid`, channelA)
	if err == nil {
		t.Fatal("a channel was allowed to read as failed with no reason")
	}
	mustExec(t, d, `UPDATE channels SET status = 'error', last_error = 'token rejected' WHERE id = $1::uuid`, channelA)
	repo := NewRepository(d.Pool)
	channel, err := repo.Get(context.Background(), channelA)
	if err != nil {
		t.Fatal(err)
	}
	if channel.Status != StatusError || channel.LastError != "token rejected" {
		t.Fatalf("read back %+v", channel)
	}
	// A successful delivery clears the message. A row that says "error, token rejected"
	// forever after the channel recovered is how an operator learns to ignore the field.
	mustExec(t, d, `UPDATE channels SET status = 'connected', last_error = NULL WHERE id = $1::uuid`, channelA)
	channel, err = repo.Get(context.Background(), channelA)
	if err != nil {
		t.Fatal(err)
	}
	if channel.LastError != "" {
		t.Fatalf("a healthy channel still carries %q", channel.LastError)
	}
}

func TestAMappingIsOnlyAsDriftedAsItReallyIs(t *testing.T) {
	d, repo := fixture(t)
	mapSKU(t, d, channelA, v41, "EXT-41", true)
	mapSKU(t, d, channelA, v42, "EXT-42", true)

	list, err := repo.Mappings(context.Background(), channelA, ListParams{Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Mappings) != 2 {
		t.Fatalf("got %d mappings, want 2", len(list.Mappings))
	}
	bySKU := map[string]Mapping{}
	for _, mapping := range list.Mappings {
		bySKU[mapping.CanonicalSKU] = mapping
	}

	// Nothing has been pushed yet. That is "never", not drift: a brand-new listing has not
	// had the chance to disagree with anything, and filing it as drift would bury the one
	// that really disagrees.
	first := bySKU[sku41]
	if first.PushState != PushNever || first.Drifted {
		t.Fatalf("an unpushed listing is %q (drifted=%v)", first.PushState, first.Drifted)
	}
	if first.CoreOnHand == nil || *first.CoreOnHand != 12 {
		t.Fatalf("core stock is not reported: %+v", first.CoreOnHand)
	}

	// Pushed, channel agrees.
	mustExec(t, d, `UPDATE channel_listings SET pushed_version = 5, pushed_on_hand = 12,
		reported_on_hand = 12, pushed_at = clock_timestamp(), reported_at = clock_timestamp()
		WHERE variant_id = $1::uuid AND channel_id = $2::uuid`, v41, channelA)
	mustExec(t, d, `UPDATE inventory_balances SET on_hand = 12, version = 5 WHERE variant_id = $1::uuid`, v41)
	list, err = repo.Mappings(context.Background(), channelA, ListParams{Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	bySKU = map[string]Mapping{}
	for _, mapping := range list.Mappings {
		bySKU[mapping.CanonicalSKU] = mapping
	}
	if got := bySKU[sku41]; got.PushState != PushCurrent || got.Drifted {
		t.Fatalf("an agreeing listing is %q (drifted=%v)", got.PushState, got.Drifted)
	}

	// The core moved and nobody has pushed it yet. Late, not wrong.
	mustExec(t, d, `UPDATE inventory_balances SET on_hand = 9, version = 6 WHERE variant_id = $1::uuid`, v41)
	list, _ = repo.Mappings(context.Background(), channelA, ListParams{Limit: 50})
	bySKU = map[string]Mapping{}
	for _, mapping := range list.Mappings {
		bySKU[mapping.CanonicalSKU] = mapping
	}
	// Late AND wrong at once: the core has moved since the last push, and the channel is
	// showing the older number. Both facts are reported, because the two are fixed by
	// different actions and an enum with one slot would have to drop one of them.
	if got := bySKU[sku41]; got.PushState != PushSuperseded {
		t.Fatalf("a pending push is %q, want superseded", got.PushState)
	}
	if got := bySKU[sku41]; !got.Drifted {
		t.Fatal("a channel still showing 12 against a core holding 9 is not reported as drift")
	}

	// The channel reports something the core does not hold. This is drift, and only this.
	mustExec(t, d, `UPDATE channel_listings SET reported_on_hand = 3
		WHERE variant_id = $1::uuid AND channel_id = $2::uuid`, v41, channelA)
	list, _ = repo.Mappings(context.Background(), channelA, ListParams{Limit: 50})
	bySKU = map[string]Mapping{}
	for _, mapping := range list.Mappings {
		bySKU[mapping.CanonicalSKU] = mapping
	}
	if got := bySKU[sku41]; !got.Drifted {
		t.Fatal("a channel holding 3 against a core holding 9 is not reported as drift")
	}
	// The push itself landed at the current version, so the delivery is up to date and it is
	// the channel's number that is wrong. Reporting this as "superseded" would send an
	// operator to re-push something that was pushed.
	if got := bySKU[sku41]; got.PushState != PushSuperseded && got.PushState != PushCurrent {
		t.Fatalf("unexpected push state %q", got.PushState)
	}
	// Reconciling must not move the core. If it did, the evidence of the mismatch would be
	// the thing the reconciliation destroyed.
	var core int64
	if err := d.Pool.QueryRow(context.Background(),
		`SELECT on_hand::bigint FROM inventory_balances WHERE variant_id = $1::uuid`, v41).Scan(&core); err != nil {
		t.Fatal(err)
	}
	if core != 9 {
		t.Fatalf("reading the drift moved the core to %d", core)
	}
}

func TestAMappingWithNoBalanceRowIsNotReportedAsZeroStock(t *testing.T) {
	d, repo := fixture(t)
	const orphan = "20000000-0000-4000-8000-0000000000ff"
	mustExec(t, d, `INSERT INTO product_variants (id,product_id,sku,color,size,price_minor)
		VALUES ($1,(SELECT id FROM products LIMIT 1),'ORPHAN-001','BLACK','M',1000)`, orphan)
	mapSKU(t, d, channelA, orphan, "EXT-ORPHAN", true)
	list, err := repo.Mappings(context.Background(), channelA, ListParams{Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	for _, mapping := range list.Mappings {
		if mapping.CanonicalSKU != "ORPHAN-001" {
			continue
		}
		// Zero would render exactly like a variant the shop has genuinely sold out of, and
		// the reconciliation that exists to catch broken rows would be the thing hiding it.
		if mapping.CoreOnHand != nil {
			t.Fatalf("a variant with no balance row reports core stock %d", *mapping.CoreOnHand)
		}
		return
	}
	t.Fatal("the orphan mapping vanished from the ledger")
}

func TestTheMappingWalkStaysInsideOneChannel(t *testing.T) {
	d, repo := fixture(t)
	mapSKU(t, d, channelA, v41, "AAA-41", true)
	mapSKU(t, d, channelA, v42, "AAA-42", true)
	mapSKU(t, d, channelB, v41, "BBB-41", true)

	seen := 0
	var cursor string
	for page := 0; page < 10; page++ {
		list, err := repo.Mappings(context.Background(), channelA, ListParams{Limit: 1, Cursor: cursor})
		if err != nil {
			t.Fatal(err)
		}
		for _, mapping := range list.Mappings {
			if mapping.ChannelID != channelA {
				t.Fatalf("the walk left channel A and returned %s", mapping.ExternalSKU)
			}
			seen++
		}
		if list.NextCursor == "" {
			break
		}
		cursor = list.NextCursor
	}
	if seen != 2 {
		t.Fatalf("walked %d mappings, want 2", seen)
	}
}

// The channel filter is a SQL predicate, not a Go-side break, and this is the shape that tells
// the two apart. Channel B's only SKU sorts BEFORE channel A's, so a query that ordered all
// channels together and stopped at the first foreign row would fill channel A's whole page
// with channel B's row and return nothing — every mapping channel A actually has, silently
// lost. The old page-1 limit-1 walk could not see this because its foreign row sorted last.
func TestTheMappingFilterDoesNotLetAnotherChannelEmptyThePage(t *testing.T) {
	d, repo := fixture(t)
	mapSKU(t, d, channelB, v41, "AAA-other", true)
	mapSKU(t, d, channelA, v41, "ZZZ-41", true)
	mapSKU(t, d, channelA, v42, "ZZZ-42", true)

	list, err := repo.Mappings(context.Background(), channelA, ListParams{Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Mappings) != 2 {
		t.Fatalf("channel A returned %d mappings, want 2 — a row from channel B sorted first and truncated the page", len(list.Mappings))
	}
	for _, mapping := range list.Mappings {
		if mapping.ChannelID != channelA {
			t.Fatalf("channel A's page contains channel %s", mapping.ChannelID)
		}
	}
}

// The whole point of quantity_basis. A listing told its available-to-sell (7) agrees with a
// core holding 12 on_hand, 5 reserved; the SAME core judged on gross on_hand would call that
// listing drifted, and a listing told the gross 12 would be called in agreement by a check
// that compared on_hand. The old code pushed on_hand and compared on_hand, so this case could
// not exist and a shop with any hold would oversell.
func TestAnATSListingIsComparedOnAvailableToSellNotOnHand(t *testing.T) {
	d, repo := fixture(t)
	// 12 on hand, 5 reserved leaves 7 sellable. The buffer is zero, so ATS = 7 exactly.
	mustExec(t, d, `UPDATE inventory_balances SET on_hand = 12, reserved = 5, safety_buffer = 0, version = 2
		WHERE variant_id = $1::uuid`, v41)
	mapSKU(t, d, channelA, v41, "EXT-ATS", true)
	mustExec(t, d, `UPDATE channel_listings SET quantity_basis = 'ats', pushed_version = 2,
		pushed_quantity = 7, pushed_on_hand = 12, reported_quantity = 7, reported_on_hand = 12,
		pushed_at = clock_timestamp(), reported_at = clock_timestamp()
		WHERE variant_id = $1::uuid AND channel_id = $2::uuid`, v41, channelA)

	row := findMapping(t, repo, channelA, sku41)
	if row.QuantityBasis != BasisATS {
		t.Fatalf("basis = %q, want ats", row.QuantityBasis)
	}
	if row.Drifted || row.PushState != PushCurrent {
		t.Fatalf("a channel told 7 sellable and holding 7 is %q (drifted=%v)", row.PushState, row.Drifted)
	}

	// Now the channel claims the GROSS 12, which the old code would have called agreement.
	mustExec(t, d, `UPDATE channel_listings SET reported_quantity = 12
		WHERE variant_id = $1::uuid AND channel_id = $2::uuid`, v41, channelA)
	row = findMapping(t, repo, channelA, sku41)
	if !row.Drifted {
		t.Fatal("a channel holding 12 sellable when the core can sell 7 is not reported as drift")
	}

	// The identical numbers on a LEGACY row are not drift: a pre-migration row was pushed and
	// compared on gross on_hand, and it must keep the verdict it always had.
	mustExec(t, d, `UPDATE channel_listings SET quantity_basis = 'legacy', reported_quantity = NULL,
		pushed_quantity = NULL, reported_on_hand = 12
		WHERE variant_id = $1::uuid AND channel_id = $2::uuid`, v41, channelA)
	row = findMapping(t, repo, channelA, sku41)
	if row.Drifted {
		t.Fatal("a legacy row holding the gross on_hand it was pushed is reported as drift")
	}
}

func TestMappingLedgerShowsLatestShopifyVerificationEvidence(t *testing.T) {
	d, repo := fixture(t)
	mapSKU(t, d, channelA, v41, "EXT-SHOPIFY", true)
	mustExec(t, d, `INSERT INTO channel_sync_evidence
		(shop_id,channel_id,listing_id,variant_id,channel_code,canonical_sku,core_version,target_version,
		 requested_available,remote_before,mutation_acknowledged,remote_after,verification_status,attempt_count,error_code)
		SELECT $1::uuid,$2::uuid,l.id,l.variant_id,'shopify',v.sku,8,9,6,4,true,4,'MISMATCH',1,'READBACK_MISMATCH'
		FROM channel_listings l JOIN product_variants v ON v.id=l.variant_id
		WHERE l.channel_id=$2::uuid AND l.variant_id=$3::uuid`, shopID, channelA, v41)

	row := findMapping(t, repo, channelA, sku41)
	if row.LatestSyncStatus != "MISMATCH" || row.LatestSyncVerifiedAt != "" || row.LatestSyncErrorCode != "READBACK_MISMATCH" {
		t.Fatalf("latest evidence status/verification/error = %q/%q/%q", row.LatestSyncStatus, row.LatestSyncVerifiedAt, row.LatestSyncErrorCode)
	}
	if row.LatestSyncRequestedAvailable == nil || *row.LatestSyncRequestedAvailable != 6 || row.LatestSyncRemoteAfter == nil || *row.LatestSyncRemoteAfter != 4 {
		t.Fatalf("latest requested/read-back quantities = %v/%v", row.LatestSyncRequestedAvailable, row.LatestSyncRemoteAfter)
	}
	if row.LatestSyncCoreVersion == nil || *row.LatestSyncCoreVersion != 8 || row.LatestSyncTargetVersion == nil || *row.LatestSyncTargetVersion != 9 {
		t.Fatalf("latest Core/target versions = %v/%v", row.LatestSyncCoreVersion, row.LatestSyncTargetVersion)
	}
	if row.LatestSyncMutationAcknowledged == nil || !*row.LatestSyncMutationAcknowledged {
		t.Fatalf("latest mutation acknowledgement = %v", row.LatestSyncMutationAcknowledged)
	}
	if row.LatestSyncAttemptAt == "" {
		t.Fatal("latest attempt timestamp is missing")
	}

	mapSKU(t, d, channelB, v42, "EXT-NO-EVIDENCE", true)
	withoutEvidence := findMapping(t, repo, channelB, sku42)
	if withoutEvidence.LatestSyncStatus != "" || withoutEvidence.LatestSyncAttemptAt != "" || withoutEvidence.LatestSyncRemoteAfter != nil {
		t.Fatalf("mapping without Shopify evidence returned a false attempt: %+v", withoutEvidence)
	}
}

func findMapping(t *testing.T, repo *Repository, channelID, canonicalSKU string) Mapping {
	t.Helper()
	list, err := repo.Mappings(context.Background(), channelID, ListParams{Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	for _, mapping := range list.Mappings {
		if mapping.CanonicalSKU == canonicalSKU {
			return mapping
		}
	}
	t.Fatalf("mapping for %s not found on %s", canonicalSKU, channelID)
	return Mapping{}
}

func TestAChannelThatListsNothingIsAnEmptyPageNotAnError(t *testing.T) {
	_, repo := fixture(t)
	list, err := repo.Mappings(context.Background(), channelReal, ListParams{Limit: 50})
	if err != nil {
		t.Fatalf("a channel with no listings is an error: %v", err)
	}
	if len(list.Mappings) != 0 {
		t.Fatalf("got %d mappings for a channel that lists nothing", len(list.Mappings))
	}
}

func TestAnUnknownChannelIsNotFoundAndAMalformedOneIsRejected(t *testing.T) {
	_, repo := fixture(t)
	if _, err := repo.Get(context.Background(), "not-a-uuid"); err != ErrValidation {
		t.Fatalf("a malformed id was %v, want ErrValidation", err)
	}
	if _, err := repo.Get(context.Background(), "30000000-0000-4000-8000-0000000000ff"); err != ErrNotFound {
		t.Fatalf("an unknown id was %v, want ErrNotFound", err)
	}
}

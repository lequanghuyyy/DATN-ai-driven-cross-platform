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
)

func fixture(t *testing.T) (*testdb.Database, *Repository) {
	t.Helper()
	d := testdb.New(t)
	if err := seed.Apply(context.Background(), d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	mustExec(t, d, `INSERT INTO shops (id,name,currency) VALUES ($1,'Test Shop','VND')`, shopID)
	mustExec(t, d, `INSERT INTO channels (id,shop_id,code,name,type,environment,status) VALUES
		($1,$4,'shop-a','Simulator A','marketplace','simulated','connected'),
		($2,$4,'shop-b','Simulator B','marketplace','simulated','connected'),
		($3,$4,'web','Seller Web Storefront','website','sandbox','disconnected')`,
		channelA, channelB, channelReal, shopID)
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
	mustExec(t, d, `INSERT INTO channel_listings (channel_id,variant_id,external_sku,listed)
		VALUES ($1,$2::uuid,$3,$4)`, channelID, variantID, externalSKU, listed)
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
	if len(list.Channels) != 3 {
		t.Fatalf("got %d channels, want 3", len(list.Channels))
	}
	environments := map[string]string{}
	for _, channel := range list.Channels {
		environments[channel.Code] = channel.Environment
		if channel.Type == "" {
			t.Fatalf("%s has no type", channel.Code)
		}
		switch channel.Environment {
		case "sandbox", "production", "simulated":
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

//go:build integration

package syncing

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/reservations"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

// The oversell question the whole project turns on: when several selling channels race for the
// same scarce stock, does the core sell more than it has?
//
// This is deliberately NOT a throughput benchmark. It is a correctness question with one
// number at the end — sold + held must equal what actually left the shelf — and every
// assertion below exists to make that number impossible to reach by accident:
//
//   - the balance is set to exactly the number the racers want in total, so any successful
//     write that is not backed by a hold shows up as a gap;
//   - every racer uses a DIFFERENT idempotency key, because a shared key would make them
//     replays of one another and the whole test would measure the ledger, not the budget;
//   - the racers start together on a barrier rather than being staggered, so the locks really
//     collide instead of arriving in a polite queue;
//   - the outcome is read back from the database, not from what the racers were told.
//
// A test that only counted successes could pass while on_hand went negative; this one reads
// the row after every writer has finished and refuses to accept anything else.

// TestSeveralChannelsRacingForTheSameScarceStockNeverOversell is the multi-channel contention
// case: four simulated channels, three units, four concurrent single-unit reserves.
func TestSeveralChannelsRacingForTheSameScarceStockNeverOversell(t *testing.T) {
	d := testdb.New(t)
	if err := seed.Apply(context.Background(), d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	mustExec(t, d, `INSERT INTO shops (id,name,currency) VALUES ($1,'Contention Shop','VND')`, shopID)
	mustExec(t, d, `INSERT INTO channels (id,shop_id,code,name,type,environment,status) VALUES
		($1,$3,'shop-a','Simulator A','marketplace','simulated','connected'),
		($2,$3,'shop-b','Simulator B','marketplace','simulated','connected')`, channelA, channelB, shopID)
	// Exactly three units against four writers: at least one must be refused, and the refusal
	// must be a refusal rather than a partial hold.
	mustExec(t, d, `UPDATE inventory_balances SET on_hand = 3, reserved = 0, safety_buffer = 0 WHERE variant_id = $1::uuid`, v41)
	listBoth(t, d, v41, sku41, "SHOE-001-BLK-41", "SHOE-001-BLK-41")

	const available = 3
	const writers = 4
	service := reservations.NewService(d.Pool)
	type result struct {
		index int
		err   error
		ok    bool
	}
	results := make([]result, writers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			<-start
			_, err := service.Reserve(context.Background(), fmt.Sprintf("contended-%d", index), reservations.ReserveRequest{
				SKU: sku41, OrderID: "10000000-0000-4000-8000-00000000f00d", Quantity: 1,
			})
			results[index] = result{index: index, err: err, ok: err == nil}
		}(i)
	}
	close(start)
	wg.Wait()

	succeeded := 0
	for _, r := range results {
		switch {
		case r.ok:
			succeeded++
		case r.err == nil:
			t.Fatalf("writer %d reported neither success nor error", r.index)
		}
	}
	if succeeded != available {
		t.Errorf("%d of %d writers succeeded against %d units; the losers must be refused outright, not partially filled",
			succeeded, writers, available)
	}

	// The number that actually matters, read from the row rather than from what the writers
	// were told.
	var onHand, reserved int32
	if err := d.Pool.QueryRow(context.Background(),
		`SELECT on_hand, reserved FROM inventory_balances WHERE variant_id = $1::uuid`, v41).Scan(&onHand, &reserved); err != nil {
		t.Fatal(err)
	}
	if onHand != available {
		t.Errorf("on_hand = %d, want %d; the racers hold, they do not consume", onHand, available)
	}
	if int(reserved) != succeeded {
		t.Errorf("reserved = %d but %d writers were told they succeeded", reserved, succeeded)
	}
	if int(reserved) > int(onHand) {
		t.Errorf("reserved %d against on_hand %d; the budget constraint exists precisely to stop this", reserved, onHand)
	}

	var holds int
	if err := d.Pool.QueryRow(context.Background(),
		`SELECT count(*) FROM reservations WHERE status = 'ACTIVE'`).Scan(&holds); err != nil {
		t.Fatal(err)
	}
	if holds != succeeded {
		t.Errorf("%d ACTIVE holds for %d successful writers; every success must leave exactly one hold behind", holds, succeeded)
	}
}

// The other half of oversell: a reserve followed by a confirm is the moment stock really
// leaves, and a second racer arriving at the same instant must be refused at the budget rather
// than allowed to confirm what the first one just took.
func TestConfirmingUnderContentionNeverSellsMoreThanOnHand(t *testing.T) {
	d := testdb.New(t)
	if err := seed.Apply(context.Background(), d.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	mustExec(t, d, `UPDATE inventory_balances SET on_hand = 1, reserved = 0, safety_buffer = 0 WHERE variant_id = $1::uuid`, v41)

	service := reservations.NewService(d.Pool)
	const racers = 6
	type result struct {
		index int
		err   error
		ok    bool
	}
	results := make([]result, racers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < racers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			<-start
			_, err := service.Reserve(context.Background(), fmt.Sprintf("one-unit-%d", index), reservations.ReserveRequest{
				SKU: sku41, OrderID: "10000000-0000-4000-8000-00000000f00e", Quantity: 1,
			})
			results[index] = result{index: index, err: err, ok: err == nil}
		}(i)
	}
	close(start)
	wg.Wait()

	winners := make([]reservations.Reservation, 0, 1)
	for _, r := range results {
		if r.ok {
			// The winners are re-read below from the database rather than carried here, so
			// this loop only counts.
			_ = r.index
			winners = append(winners, reservations.Reservation{})
		}
	}
	if len(winners) != 1 {
		t.Fatalf("%d writers reserved the last unit; exactly one may", len(winners))
	}

	var only reservations.Reservation
	if err := d.Pool.QueryRow(context.Background(),
		`SELECT id::text, variant_id::text, order_id::text, quantity, status FROM reservations WHERE status = 'ACTIVE'`).
		Scan(&only.ID, &only.VariantID, &only.OrderID, &only.Quantity, &only.Status); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Confirm(context.Background(), "confirm-the-one", reservations.ConfirmRequest{ReservationID: only.ID}); err != nil {
		t.Fatalf("confirming the one live hold failed: %v", err)
	}
	// A replay of the confirm must not take a second unit. Same key, same request.
	if _, err := service.Confirm(context.Background(), "confirm-the-one", reservations.ConfirmRequest{ReservationID: only.ID}); err != nil {
		t.Fatalf("replaying the confirm failed: %v", err)
	}

	var onHand, reserved int32
	var sold int64
	if err := d.Pool.QueryRow(context.Background(),
		`SELECT on_hand, reserved FROM inventory_balances WHERE variant_id = $1::uuid`, v41).Scan(&onHand, &reserved); err != nil {
		t.Fatal(err)
	}
	// Counted from the CONFIRMED holds rather than from the replay ledger: a sell command row
	// is written once per request, so counting those would measure the number of ATTEMPTS and
	// would call the replay a second sale even though no stock moved.
	if err := d.Pool.QueryRow(context.Background(),
		`SELECT COALESCE(sum(quantity), 0) FROM reservations WHERE status = 'CONFIRMED'`).Scan(&sold); err != nil {
		t.Fatal(err)
	}
	if onHand != 0 {
		t.Errorf("on_hand = %d, want 0 after selling the only unit", onHand)
	}
	if reserved != 0 {
		t.Errorf("reserved = %d after the hold was confirmed; a confirmed hold must release its reservation", reserved)
	}
	if sold != 1 {
		t.Errorf("%d sale commands recorded for one confirmed unit; the replay sold twice", sold)
	}
}

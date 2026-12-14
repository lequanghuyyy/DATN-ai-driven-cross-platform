//go:build integration

package onboarding

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/writegate"
)

type restartHTTP func(*http.Request) (*http.Response, error)

type restartLog struct{ t *testing.T }

func (w restartLog) Write(p []byte) (int, error) {
	w.t.Log(strings.TrimSpace(string(p)))
	return len(p), nil
}

func (f restartHTTP) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type restartAdapter struct {
	client *http.Client
	codes  map[string]string
}

func (a *restartAdapter) Channel(_ context.Context, ch string) (string, error) {
	return a.codes[ch], nil
}
func (a *restartAdapter) InventoryWriteEnabled(context.Context, string) bool { return true }
func (a *restartAdapter) Push(ctx context.Context, p syncing.PushRequest) (syncing.PushResult, error) {
	call := func(method string, body io.Reader) (int64, error) {
		r, e := http.NewRequestWithContext(ctx, method, "https://fixture.invalid/stock/"+p.ListingID+"?event="+p.EventID, body)
		if e != nil {
			return 0, e
		}
		res, e := a.client.Do(r)
		if e != nil {
			return 0, e
		}
		defer res.Body.Close()
		var v struct{ Quantity int64 }
		e = json.NewDecoder(res.Body).Decode(&v)
		return v.Quantity, e
	}
	before, e := call(http.MethodGet, nil)
	if e != nil {
		return syncing.PushResult{}, e
	}
	if _, e = call(http.MethodPost, strings.NewReader(`{"quantity":0}`)); e != nil {
		return syncing.PushResult{}, e
	}
	after, e := call(http.MethodGet, nil)
	if e != nil {
		return syncing.PushResult{}, e
	}
	return syncing.PushResult{Accepted: true, Reported: after, VerificationStatus: "VERIFIED", EvidenceAvailable: true, RemoteBefore: before, RemoteBeforeKnown: true, RemoteAfterKnown: true, MutationAcknowledged: true, VerifiedAt: time.Now().UTC(), IdempotencyReference: strings.ReplaceAll(p.EventID, "-", "")}, nil
}

func TestScanR5DispatcherRunRestartMixedQueue(t *testing.T) {
	for _, enrolled := range []bool{false, true} {
		name := "unmanaged"
		if enrolled {
			name = "enrolled"
		}
		t.Run(name, func(t *testing.T) {
			f := newSessionFixture(t)
			ctx := context.Background()
			var mu sync.Mutex
			requests, writes, quantities := map[string]int{}, map[string]int{}, map[string]int64{}
			adapter := &restartAdapter{codes: map[string]string{f.woo: "woocommerce", f.lazadaA: "lazada", f.lazadaB: "lazada"}}
			adapter.client = &http.Client{Transport: restartHTTP(func(r *http.Request) (*http.Response, error) {
				mu.Lock()
				defer mu.Unlock()
				event := r.URL.Query().Get("event")
				requests[event]++
				quantity, ok := quantities[r.URL.Path]
				if !ok {
					quantity = 9
				}
				if r.Method == http.MethodPost {
					writes[event]++
					quantity = 0
					quantities[r.URL.Path] = quantity
				}
				body, _ := json.Marshal(map[string]int64{"quantity": quantity})
				return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(string(body)))}, nil
			})}
			router := syncing.NewAdapterRouter(f.db.Pool, nil, nil, map[string]syncing.AdapterPair{
				"woocommerce": {Environment: "development", Deliverer: adapter, InventoryWriteEnabled: true},
				"lazada":      {Environment: "production", Deliverer: adapter, InventoryWriteEnabled: true},
			})
			seedIndex := 0
			seed := func(channel, key string) syncing.InventoryResyncRequest {
				t.Helper()
				seedIndex++
				remoteID := strconv.Itoa(900000 + seedIndex)
				externalVariant := remoteID
				if channel == f.woo {
					externalVariant = "wc:product:" + remoteID
				}
				product, variant := newSessionID(), newSessionID()
				sku := "R5-" + strings.ToUpper(variant[:16])
				mustSessionSQL(t, f.db.Pool, `INSERT INTO products(id,name,status) VALUES($1::uuid,'R5 authored','active')`, product)
				mustSessionSQL(t, f.db.Pool, `INSERT INTO product_variants(id,product_id,sku,color,size,price_minor) VALUES($1::uuid,$2::uuid,$3,'NAVY','M',100)`, variant, product, sku)
				mustSessionSQL(t, f.db.Pool, `INSERT INTO inventory_balances(variant_id,on_hand,reserved,safety_buffer,version) VALUES($1::uuid,0,0,0,7)`, variant)
				mustSessionSQL(t, f.db.Pool, `INSERT INTO variant_allocation_state(variant_id,current_revision,next_revision,core_version) VALUES($1::uuid,1,2,7)`, variant)
				listing := newSessionID()
				mustSessionSQL(t, f.db.Pool, `INSERT INTO channel_listings(id,channel_id,variant_id,external_sku,external_product_id,external_variant_id,listed,allocation_state,quantity_basis,external_verified_at,woocommerce_stock_managed,target_quantity,target_version,target_allocation_revision,target_at,reported_quantity) VALUES($1::uuid,$2::uuid,$3::uuid,$4,$5,$6,true,'participating','ats',clock_timestamp(),CASE WHEN $2::uuid=$7::uuid THEN true ELSE NULL END,0,7,1,clock_timestamp(),9)`, listing, channel, variant, sku, remoteID, externalVariant, f.woo)
				r, e := syncing.NewInventoryResyncService(f.db.Pool, router).RequestInventoryResync(ctx, channel, listing, key, f.admin)
				if e != nil {
					t.Fatal(e)
				}
				return r
			}
			blocked := seed(f.woo, "due-selected")
			valid := seed(f.lazadaA, "due-live")
			future := seed(f.lazadaB, "future-live")
			blockedFuture := seed(f.woo, "future-selected")
			unexpired := seed(f.lazadaB, "unexpired-live")
			all := []syncing.InventoryResyncRequest{blocked, valid, future, blockedFuture, unexpired}
			mustSessionSQL(t, f.db.Pool, `UPDATE sync_events SET lease_until=clock_timestamp()-interval '2 minutes',next_attempt_at=clock_timestamp()-interval '1 minute'`)
			mustSessionSQL(t, f.db.Pool, `UPDATE sync_events SET state='failed',retry_attempts=2,last_error='authored backoff',next_attempt_at=clock_timestamp()+interval '1 hour' WHERE event_id=$1::uuid`, future.EventID)
			mustSessionSQL(t, f.db.Pool, `UPDATE sync_jobs SET status='failed',retry_attempts=2,last_error='authored backoff',next_attempt_at=clock_timestamp()+interval '1 hour' WHERE event_id=$1::uuid`, future.EventID)
			mustSessionSQL(t, f.db.Pool, `UPDATE sync_events SET next_attempt_at=clock_timestamp()+interval '1 hour' WHERE event_id=$1::uuid`, blockedFuture.EventID)
			mustSessionSQL(t, f.db.Pool, `UPDATE sync_events SET lease_until=clock_timestamp()+interval '1 hour' WHERE event_id=$1::uuid`, unexpired.EventID)
			payloads := map[string]string{}
			retryMetadata := map[string]string{}
			schedules := map[string]time.Time{}
			for _, r := range all {
				var h string
				var due time.Time
				if e := f.db.Pool.QueryRow(ctx, `SELECT md5(jsonb_build_array(channel_id,variant_id,sku,operation,before,after,version,target_listing_id,idempotency_key)::text),next_attempt_at FROM sync_events WHERE event_id=$1::uuid`, r.EventID).Scan(&h, &due); e != nil {
					t.Fatal(e)
				}
				payloads[r.EventID] = h
				schedules[r.EventID] = due
				if e := f.db.Pool.QueryRow(ctx, `SELECT md5(jsonb_build_array(state,retry_attempts,last_error,next_attempt_at)::text) FROM sync_events WHERE event_id=$1::uuid`, r.EventID).Scan(&h); e != nil {
					t.Fatal(e)
				}
				retryMetadata[r.EventID] = h
			}
			var originalLease time.Time
			if e := f.db.Pool.QueryRow(ctx, `SELECT lease_until FROM sync_events WHERE event_id=$1::uuid`, unexpired.EventID).Scan(&originalLease); e != nil {
				t.Fatal(e)
			}
			if enrolled {
				f.s = NewScanSessionService(f.db.Pool)
				f.create(t, f.woo)
			}
			d := syncing.NewDispatcher(f.db.Pool, router, slog.New(slog.NewTextHandler(restartLog{t}, nil)))
			d.Interval = 20 * time.Millisecond
			runCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			finished := make(chan struct{})
			var runErr error
			go func() { runErr = d.Run(runCtx); close(finished) }()
			defer func() {
				cancel()
				select {
				case <-finished:
				case <-time.After(2 * time.Second):
					t.Error("dispatcher did not terminate after cancel")
				}
			}()
			state := func(event string) string {
				t.Helper()
				var s string
				if e := f.db.Pool.QueryRow(runCtx, `SELECT state FROM sync_events WHERE event_id=$1::uuid`, event).Scan(&s); e != nil {
					t.Fatal(e)
				}
				return s
			}
			wantBlocked := "delivered"
			if enrolled {
				wantBlocked = "dead"
			}
			poll := time.NewTicker(10 * time.Millisecond)
			defer poll.Stop()
			for state(blocked.EventID) != wantBlocked || state(valid.EventID) != "delivered" {
				select {
				case <-finished:
					t.Fatalf("Run exited before cancel: %v", runErr)
				case <-runCtx.Done():
					t.Fatal("queue did not progress")
				case <-poll.C:
				}
			}
			select {
			case <-finished:
				t.Fatalf("Run stopped after one pass: %v", runErr)
			case <-time.After(100 * time.Millisecond):
			}
			cancel()
			select {
			case <-finished:
			case <-time.After(2 * time.Second):
				t.Fatal("Run failed to cancel")
			}
			if !errors.Is(runErr, context.Canceled) {
				t.Fatalf("Run should survive until cancel: %v", runErr)
			}
			for _, r := range all {
				var h, jobState, eventState string
				var due time.Time
				var lease *time.Time
				var attempts int64
				if e := f.db.Pool.QueryRow(ctx, `SELECT md5(jsonb_build_array(channel_id,variant_id,sku,operation,before,after,version,target_listing_id,idempotency_key)::text),next_attempt_at,lease_until,attempts,state FROM sync_events WHERE event_id=$1::uuid`, r.EventID).Scan(&h, &due, &lease, &attempts, &eventState); e != nil {
					t.Fatal(e)
				}
				if e := f.db.Pool.QueryRow(ctx, `SELECT status FROM sync_jobs WHERE event_id=$1::uuid`, r.EventID).Scan(&jobState); e != nil {
					t.Fatal(e)
				}
				if h != payloads[r.EventID] {
					t.Fatal("restart mutated immutable event payload/target")
				}
				mu.Lock()
				httpN, writeN := requests[r.EventID], writes[r.EventID]
				mu.Unlock()
				switch r.EventID {
				case valid.EventID:
					if jobState != "succeeded" || httpN != 3 || writeN != 1 {
						t.Fatalf("live channel did not progress: job=%s HTTP=%d writes=%d", jobState, httpN, writeN)
					}
				case blocked.EventID:
					if enrolled && (jobState != "dead" || httpN != 0) || !enrolled && (jobState != "succeeded" || writeN != 1) {
						t.Fatalf("selected old job: state=%s HTTP=%d writes=%d", jobState, httpN, writeN)
					}
				default:
					var metadata string
					if e := f.db.Pool.QueryRow(ctx, `SELECT md5(jsonb_build_array(state,retry_attempts,last_error,next_attempt_at)::text) FROM sync_events WHERE event_id=$1::uuid`, r.EventID).Scan(&metadata); e != nil {
						t.Fatal(e)
					}
					if metadata != retryMetadata[r.EventID] {
						t.Fatal("restart mutated retry metadata")
					}
					wantState, wantJob := "pending", "queued"
					if r.EventID == future.EventID {
						wantState, wantJob = "failed", "failed"
					}
					if !due.Equal(schedules[r.EventID]) || attempts != 0 || httpN != 0 || eventState != wantState || jobState != wantJob {
						t.Fatalf("future/unexpired job ran early: state=%s job=%s due=%s HTTP=%d attempts=%d", eventState, jobState, due, httpN, attempts)
					}
					if r.EventID == unexpired.EventID {
						if lease == nil || !lease.Equal(originalLease) {
							t.Fatal("unexpired lease was reset")
						}
					} else if lease != nil {
						t.Fatal("expired future lease not reclaimed")
					}
				}
			}
			var sum int64
			if e := f.db.Pool.QueryRow(ctx, `SELECT sum(on_hand) FROM inventory_balances`).Scan(&sum); e != nil || sum != 0 || orderCount(t, f, "sync_events") != 5 {
				t.Fatal("restart changed balance or emitted stock events")
			}
			if enrolled {
				for _, q := range []string{
					`UPDATE sync_events SET next_attempt_at=clock_timestamp() WHERE event_id=$1::uuid`,
					`UPDATE sync_events SET after=jsonb_set(after,'{available_to_sell}','1') WHERE event_id=$1::uuid`,
					`UPDATE sync_events SET target_listing_id=$2::uuid WHERE event_id=$1::uuid`,
				} {
					args := []any{blockedFuture.EventID}
					if strings.Contains(q, "$2") {
						args = append(args, valid.ListingID)
					}
					if _, e := f.db.Pool.Exec(ctx, q, args...); !writegate.IsBlocked(e) {
						t.Fatalf("enqueue guard weakened: %v", e)
					}
				}
			}
		})
	}
}

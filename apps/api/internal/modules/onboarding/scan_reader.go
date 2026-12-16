package onboarding

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"sync"
	"time"
)

type ImageObserver interface {
	Observe(context.Context, string) ImageObservation
}
type ScanCoordinator struct {
	Service  *SessionService
	Intake   *OrderIntake
	Readers  map[string]NativeReader
	Images   ImageObserver
	Wait     func(context.Context, time.Duration) error
	slots    chan struct{}
	requests chan struct{}
}

func NewScanCoordinator(s *SessionService, orders *OrderIntake, readers map[string]NativeReader) *ScanCoordinator {
	copied := map[string]NativeReader{}
	for k, v := range readers {
		copied[k] = v
	}
	return &ScanCoordinator{Service: s, Intake: orders, Readers: copied, slots: make(chan struct{}, 4), requests: make(chan struct{}, 4)}
}

type readerCursor struct {
	Phase    string `json:"p"`
	Native   string `json:"c,omitempty"`
	After    string `json:"a,omitempty"`
	Cycle    int64  `json:"r,omitempty"`
	Restarts int    `json:"b,omitempty"`
}

func encodeReadCursor(c readerCursor) string {
	raw, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(raw)
}
func decodeReadCursor(raw string) (readerCursor, error) {
	if raw == "" {
		return readerCursor{Phase: "catalog"}, nil
	}
	var c readerCursor
	b, e := base64.RawURLEncoding.DecodeString(raw)
	if e != nil || json.Unmarshal(b, &c) != nil || len(c.Native) > 1024 {
		return c, ErrSessionInvalid
	}
	return c, nil
}
func (c *ScanCoordinator) wait(ctx context.Context, d time.Duration) error {
	if c.Wait != nil {
		return c.Wait(ctx, d)
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
func retrySource[T any](ctx context.Context, c *ScanCoordinator, read func() (T, error)) (T, error) {
	var out T
	for attempt := 0; attempt < 3; attempt++ {
		select {
		case c.requests <- struct{}{}:
		case <-ctx.Done():
			return out, ctx.Err()
		}
		value, e := func() (T, error) { defer func() { <-c.requests }(); return read() }()
		if e == nil {
			return value, nil
		}
		f := sourceFailure(e)
		if f.HTTPStatus == 401 || f.HTTPStatus == 403 {
			return out, &ReadFailure{Code: "SOURCE_PERMISSION_DENIED", HTTPStatus: f.HTTPStatus}
		}
		retry := f.Retryable || f.HTTPStatus == 429 || f.HTTPStatus >= 500 && f.HTTPStatus <= 599
		if !retry || attempt == 2 {
			return out, f
		}
		delay := time.Duration(100*(1<<attempt)+rand.IntN(75)) * time.Millisecond
		if f.RetryAfter > delay {
			delay = f.RetryAfter
		}
		if delay > time.Minute {
			delay = time.Minute
		}
		if e = c.wait(ctx, delay); e != nil {
			return out, e
		}
	}
	return out, ErrSessionUnavailable
}

func retryLease[T any](ctx context.Context, c *ScanCoordinator, l Lease, read func() (T, error)) (T, error) {
	return retrySource(ctx, c, func() (T, error) {
		var zero T
		if e := c.Service.Heartbeat(ctx, l); e != nil {
			return zero, e
		}
		return read()
	})
}
func (c *ScanCoordinator) ReadPage(ctx context.Context, l Lease) (ScanPage, error) {
	var out ScanPage
	if c == nil || c.Service == nil || c.Intake == nil || c.slots == nil {
		return out, ErrSessionUnavailable
	}
	var pages int64
	if e := c.Service.pool.QueryRow(ctx, `SELECT page_count FROM onboarding_jobs WHERE id=$1::uuid`, l.JobID).Scan(&pages); e != nil {
		return out, e
	}
	if pages >= 2000 {
		return out, &ReadFailure{Code: "SOURCE_PAGE_LIMIT"}
	}
	reader := c.Readers[l.Platform]
	if reader == nil {
		return out, &ReadFailure{Code: "ADAPTER_NOT_READY"}
	}
	select {
	case c.slots <- struct{}{}:
		defer func() { <-c.slots }()
	case <-ctx.Done():
		return out, ctx.Err()
	}
	rc, e := decodeReadCursor(l.Cursor)
	if e != nil {
		return out, e
	}
	if l.ScanMode == "CATALOG_ONLY" {
		return c.readCatalogOnly(ctx, l, reader, rc)
	}
	capture, e := c.Intake.CaptureStatus(ctx, l.ActorID, l.SessionID, l.ScopeID)
	if errors.Is(e, ErrSessionNotFound) {
		capture, e = c.Intake.BeginCapture(ctx, l.ActorID, l.SessionID, l.ScopeID)
	}
	if e != nil {
		return out, e
	}
	var activeRun *string
	if e = c.Intake.pool.QueryRow(ctx, `SELECT current_source_run_id::text FROM onboarding_scopes WHERE id=$1::uuid`, l.ScopeID).Scan(&activeRun); e != nil {
		return out, e
	}
	if rc.Phase == "catalog" && rc.Native == "" && activeRun == nil && capture.PagesComplete {
		capture, e = c.Intake.BeginCapture(ctx, l.ActorID, l.SessionID, l.ScopeID)
		if e != nil {
			return out, e
		}
	}
	if rc.Phase == "restart" {
		capture, e = c.Intake.BeginCapture(ctx, l.ActorID, l.SessionID, l.ScopeID)
		if e != nil {
			return out, e
		}
		rc = readerCursor{Phase: "orders", Cycle: capture.Cycle, Restarts: rc.Restarts}
	}
	scope := ReadScope{ShopID: l.ShopID, SessionID: l.SessionID, ScopeID: l.ScopeID, ChannelID: l.ChannelID, Platform: l.Platform, Environment: l.Environment, IdentityHash: l.IdentityHash, Generation: l.Generation, SessionRevision: l.Revision, From: capture.OverlapFrom, To: l.OrdersTo}
	if e = c.Intake.pool.QueryRow(ctx, `SELECT account_key FROM external_order_accounts WHERE id=$1::uuid`, capture.AccountID).Scan(&scope.AccountKey); e != nil {
		return out, e
	}
	run, e := c.Service.ProtectScan(ctx, l, ReaderCapabilities{Version: "1.0.0"})
	if e != nil {
		return out, e
	}
	caps, e := retryLease(ctx, c, l, func() (ReaderCapabilities, error) { return reader.Capabilities(ctx, scope) })
	if e != nil {
		return out, e
	}
	if caps.Version != "1.0.0" || !caps.Catalog || !caps.Orders || !caps.OrderDetail || !caps.VariantDetail || !caps.FamilyCoverage {
		return out, &ReadFailure{Code: "SOURCE_CAPABILITY_MISSING"}
	}
	run, e = c.Service.ProtectScan(ctx, l, caps)
	if e != nil {
		return out, e
	}
	out.SourceRunID = run
	finishPage := func(next readerCursor, more bool) ScanPage {
		if next.Restarts == 0 {
			next.Restarts = rc.Restarts
		}
		out.More = more
		if more {
			out.NextCursor = encodeReadCursor(next)
		}
		out.ContentDigest = sessionHash([]any{run, l.Cursor, out.NextCursor, capture.Revision})
		return out
	}
	// The order cursor and inbox commit atomically in 09. If the process died
	// before 08 advanced its job, resume that committed cursor without refetching
	// or overwriting evidence from an older page.
	if rc.Phase != "catalog" && rc.Phase != "restart" && capture.Cursor != "" && capture.Cursor != l.Cursor {
		if _, err := decodeReadCursor(capture.Cursor); err != nil {
			return out, err
		}
		out.More = true
		out.NextCursor = capture.Cursor
		out.ContentDigest = sessionHash([]string{run, l.Cursor, capture.Cursor})
		return out, nil
	}
	switch rc.Phase {
	case "catalog":
		page, err := c.catalogPage(ctx, l, reader, scope, rc.Native)
		if err != nil {
			return out, err
		}
		out.catalog = &stagedCatalog{RunID: run, Page: page, Caps: caps}
		out.Count = len(page.Variants)
		if page.More {
			return finishPage(readerCursor{Phase: "catalog", Native: page.NextCursor}, true), nil
		}
		return finishPage(readerCursor{Phase: "orders", Cycle: capture.Cycle}, true), nil
	case "orders":
		page, err := retryLease(ctx, c, l, func() (OrderReadPage, error) {
			return reader.ReadOrders(ctx, scope, PageRequest{Cursor: rc.Native, Limit: 100})
		})
		if err != nil {
			return out, err
		}
		if !page.PaginationVerified || page.InputCursor != rc.Native || len(page.Orders) > 100 || page.More && (page.NextCursor == "" || page.NextCursor == page.InputCursor) || !page.CoveredFrom.Equal(scope.From) || !page.CoveredTo.Equal(scope.To) {
			return out, &ReadFailure{Code: "ORDERS_COVERAGE_INCOMPLETE"}
		}
		next := readerCursor{Phase: "readback", Cycle: capture.Cycle}
		if page.More {
			next = readerCursor{Phase: "orders", Native: page.NextCursor, Cycle: capture.Cycle}
		}
		for _, d := range page.Orders {
			if !sameReadScope(scope, d) {
				return out, ErrOrderIdentity
			}
		}
		capture, e = c.Intake.CatchupPage(ctx, l.ActorID, l.SessionID, l.ScopeID, OrderCatchupPage{ExpectedRevision: capture.Revision, InputCursor: capture.Cursor, NextCursor: encodeReadCursor(next), Deliveries: page.Orders, nativePage: &page})
		if e != nil {
			return out, e
		}
		return finishPage(next, true), nil
	case "readback":
		if rc.After == "" {
			capture, e = c.Intake.refreshReadTarget(ctx, l, capture.Revision)
			if e != nil {
				return out, e
			}
		}
		ids, err := c.Intake.PendingReadbacks(ctx, l.ActorID, l.SessionID, l.ScopeID, rc.After, 101)
		if err != nil {
			return out, err
		}
		more := len(ids) > 100
		if more {
			ids = ids[:100]
		}
		details, err := c.readDetails(ctx, reader, scope, ids, l)
		if err != nil {
			return out, err
		}
		next := readerCursor{Phase: "finish", Cycle: capture.Cycle}
		if more {
			next = readerCursor{Phase: "readback", After: ids[len(ids)-1], Cycle: capture.Cycle}
		}
		observedAt, err := c.Intake.ObservationTime(ctx)
		if err != nil {
			return out, err
		}
		capture, e = c.Intake.CatchupPage(ctx, l.ActorID, l.SessionID, l.ScopeID, OrderCatchupPage{ExpectedRevision: capture.Revision, InputCursor: capture.Cursor, NextCursor: encodeReadCursor(next), Deliveries: details, Done: !more, ObservedAt: observedAt})
		if e != nil {
			return out, e
		}
		return finishPage(next, true), nil
	case "finish":
		capture, e = c.Intake.FinishCatchup(ctx, l.ActorID, l.SessionID, l.ScopeID, capture.Revision, true)
		if errors.Is(e, ErrSessionStale) {
			if rc.Restarts >= 3 {
				return out, &ReadFailure{Code: "READBACK_REPEATED_RACE"}
			}
			return finishPage(readerCursor{Phase: "restart", Cycle: rc.Cycle, Restarts: rc.Restarts + 1}, true), nil
		}
		if e != nil {
			return out, e
		}
		if !capture.LatestRefetched {
			return out, &ReadFailure{Code: capture.Reason, Retryable: capture.Reason == "PENDING_NATIVE_RECEIPTS"}
		}
		out.orderCapture = &capture
		return finishPage(readerCursor{}, false), nil
	default:
		return out, ErrSessionInvalid
	}
}
func sameReadScope(s ReadScope, d OrderDelivery) bool {
	return s.ShopID == d.ShopID && s.ChannelID == d.ChannelID && s.Environment == d.Environment && s.AccountKey == d.AccountKey && s.Generation == d.Generation && (d.Source == "backfill" || d.Source == "polling")
}

func (c *ScanCoordinator) readDetails(ctx context.Context, reader NativeReader, scope ReadScope, ids []string, l Lease) ([]OrderDelivery, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	result := make([]OrderDelivery, len(ids))
	work := make(chan int, len(ids))
	for i := range ids {
		work <- i
	}
	close(work)
	var group sync.WaitGroup
	var mu sync.Mutex
	var failure error
	for worker := 0; worker < 4; worker++ {
		group.Add(1)
		go func() {
			defer group.Done()
			for i := range work {
				if ctx.Err() != nil {
					return
				}
				d, e := retryLease(ctx, c, l, func() (OrderDelivery, error) { return reader.ReadOrder(ctx, scope, ids[i]) })
				if e == nil && (!sameReadScope(scope, d) || d.Order.ExternalOrderID != ids[i]) {
					e = ErrOrderIdentity
				}
				if e != nil {
					mu.Lock()
					if failure == nil {
						failure = e
					}
					mu.Unlock()
					cancel()
					continue
				}
				d.Source = "polling"
				d.DeliveryKey = fmt.Sprintf("read-%s-%s", scope.ScopeID, sessionHash([]string{ids[i], sessionHash(d.Order)})[:32])
				result[i] = d
			}
		}()
	}
	group.Wait()
	return result, failure
}
func (s *OrderIntake) refreshReadTarget(ctx context.Context, l Lease, revision int64) (OrderCapture, error) {
	var c OrderCapture
	tx, e := s.pool.Begin(ctx)
	if e != nil {
		return c, e
	}
	defer rollbackSession(tx)
	d, e := captureOrderScope(ctx, tx, l.ActorID, l.SessionID, l.ScopeID)
	if e != nil {
		return c, e
	}
	account, e := orderAccount(ctx, tx, d)
	if e != nil {
		return c, e
	}
	c, e = readOrderCapture(ctx, tx, l.SessionID, l.ScopeID)
	if e != nil {
		return c, e
	}
	if c.Revision != revision || c.PagesComplete {
		return c, ErrSessionStale
	}
	_, e = tx.Exec(ctx, `UPDATE onboarding_order_captures SET target_sequence=(SELECT COALESCE(max(sequence),0) FROM external_order_deliveries WHERE account_id=$2::uuid),revision=revision+1 WHERE id=$1::uuid`, c.ID, account)
	if e != nil {
		return c, e
	}
	c, e = readOrderCapture(ctx, tx, l.SessionID, l.ScopeID)
	if e != nil {
		return c, e
	}
	return c, tx.Commit(ctx)
}

// Catalog-only scans never create an order capture, probe orders or consume receipts.
func (c *ScanCoordinator) readCatalogOnly(ctx context.Context, l Lease, reader NativeReader, rc readerCursor) (ScanPage, error) {
	var out ScanPage
	if rc.Phase != "catalog" {
		return out, ErrSessionInvalid
	}
	connection, e := captureConnectionForRead(ctx, c.Service, l)
	if e != nil {
		return out, e
	}
	scope := ReadScope{CatalogOnly: true, ShopID: l.ShopID, SessionID: l.SessionID, ScopeID: l.ScopeID, ChannelID: l.ChannelID, Platform: l.Platform, Environment: l.Environment, AccountKey: connection, IdentityHash: l.IdentityHash, Generation: l.Generation, SessionRevision: l.Revision}
	run, e := c.Service.ProtectScan(ctx, l, ReaderCapabilities{Version: "1.0.0"})
	if e != nil {
		return out, e
	}
	caps, e := retryLease(ctx, c, l, func() (ReaderCapabilities, error) { return reader.Capabilities(ctx, scope) })
	if e != nil {
		return out, e
	}
	if caps.Version != "1.0.0" || !caps.Catalog || !caps.VariantDetail || !caps.FamilyCoverage {
		return out, &ReadFailure{Code: "SOURCE_CAPABILITY_MISSING"}
	}
	run, e = c.Service.ProtectScan(ctx, l, caps)
	if e != nil {
		return out, e
	}
	page, e := c.catalogPage(ctx, l, reader, scope, rc.Native)
	if e != nil {
		return out, e
	}
	out.SourceRunID = run
	out.catalog = &stagedCatalog{RunID: run, Page: page, Caps: caps}
	out.Count = len(page.Variants)
	out.More = page.More
	if page.More {
		out.NextCursor = encodeReadCursor(readerCursor{Phase: "catalog", Native: page.NextCursor})
	}
	out.ContentDigest = sessionHash([]any{run, l.Cursor, out.NextCursor, page})
	return out, nil
}
func captureConnectionForRead(ctx context.Context, s *SessionService, l Lease) (string, error) {
	tx, e := s.leaseTx(ctx, l)
	if e != nil {
		return "", e
	}
	defer rollbackSession(tx)
	connection, e := captureConnection(ctx, tx, l.ShopID, l.ChannelID)
	if e != nil {
		return "", e
	}
	return stableOrderKey(ctx, tx, connection)
}
func (c *ScanCoordinator) catalogPage(ctx context.Context, l Lease, reader NativeReader, scope ReadScope, cursor string) (CatalogPage, error) {
	page, err := retryLease(ctx, c, l, func() (CatalogPage, error) {
		return reader.ReadCatalog(ctx, scope, PageRequest{Cursor: cursor, Limit: 100})
	})
	if err != nil {
		return page, err
	}
	if page.InputCursor != cursor {
		return page, &ReadFailure{Code: "CATALOG_PAGE_MISSING"}
	}
	budget := 8
	for i := range page.Variants {
		for _, url := range page.Variants[i].ImageURLs {
			image := ImageObservation{URLHash: sessionHash(url), Status: "FALLBACK", Reason: "IMAGE_BUDGET_LIMIT"}
			if budget > 0 {
				budget--
				if c.Images != nil {
					image = c.Images.Observe(ctx, url)
				} else {
					image.Reason = "IMAGE_FETCHER_NOT_CONFIGURED"
				}
			}
			page.Variants[i].Images = append(page.Variants[i].Images, image)
		}
	}

	return page, nil
}

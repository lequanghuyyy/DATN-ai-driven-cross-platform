package syncing

import (
	"context"
	"errors"
	"sync"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Simulator is the channel adapter this project can honestly ship today.
//
// It stands in for a marketplace: it holds no connection to anything outside this database.
// Its environment column reads 'simulated' and its adapter name appears in every job row, so
// a result produced through it can never be presented as a platform integration — which is the
// distinction the reports keep having to state in prose and which a row can state in a
// screenshot.
//
// The fault switch is part of the adapter rather than a test hook, because a channel that
// cannot be made to fail on demand cannot be shown recovering. It is inert unless asked for.
type Simulator struct {
	pool *pgxpool.Pool

	mu sync.RWMutex
	// failNext makes the next N pushes fail with a transport-shaped error, exercising the
	// retry and backoff path against the real queue rather than against a mock of it.
	failNext int
	// refuseNext makes the next N pushes ANSWER and decline. A refusal is not a transport
	// error and must not be retried, so it is a separate switch from failNext: one fault
	// injector that did both would hide the difference the retry logic exists to honour.
	refuseNext        int
	timeoutAfterApply int
	faultChannelID    string
	faultSKU          string
	// lastError is what a refusal says, so a Sync Center screenshot shows a real platform
	// message shape rather than a generic string.
	lastError string
}

func NewSimulator(pool *pgxpool.Pool) *Simulator {
	return &Simulator{pool: pool, lastError: "listing is archived on this channel"}
}

// Channel reports which channel this adapter serves, refusing any channel whose environment
// says it is a real one.
//
// The refusal is the whole safety property of this type: an adapter that only knows how to
// simulate must not be handed a sandbox channel and quietly agree to "deliver" to it, which
// would produce a green run and a false claim in the same breath.
func (s *Simulator) Channel(ctx context.Context, id string) (string, error) {
	var code, environment string
	err := s.pool.QueryRow(ctx,
		`SELECT code, environment FROM channels WHERE id = $1::uuid`, id).Scan(&code, &environment)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	if environment != "simulated" {
		return "", &RefusedError{
			Channel: code,
			Reason: "no adapter for a " + environment + " channel: this deployment has no " +
				"verified sandbox credentials, so nothing is pushed and nothing is claimed",
		}
	}
	return code, nil
}

// Push applies the stock number to the channel's own listing record and echoes back what the
// channel now holds.
//
// The durable remote state is simulated_channel_inventory, separate from the core's listing
// report columns. The report columns are updated later from adapter read-back.
//
// The number echoed is req.Quantity, the available-to-sell figure it was told, NOT req.OnHand.
// A simulator that echoed the gross on_hand back would report agreement with itself on a channel
// holding a different sellable number, and the whole drift surface would be a tautology.
func (s *Simulator) Push(ctx context.Context, req PushRequest) (PushResult, error) {
	s.mu.Lock()
	matched := faultScopeMatches(s.faultChannelID, s.faultSKU, req)
	fail, refuse, timeoutAfterApply := 0, 0, 0
	if matched {
		fail, refuse, timeoutAfterApply = s.failNext, s.refuseNext, s.timeoutAfterApply
	}
	if fail > 0 {
		s.failNext--
	}
	if refuse > 0 {
		s.refuseNext--
	}
	if timeoutAfterApply > 0 {
		s.timeoutAfterApply--
	}
	message := s.lastError
	s.mu.Unlock()

	if fail > 0 {
		return PushResult{}, errors.New("simulated transport failure")
	}
	if refuse > 0 {
		return PushResult{Accepted: false, Message: message}, nil
	}
	if s.pool == nil {
		return PushResult{}, ErrUnavailable
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return PushResult{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var externalSKU, environment string
	var actual, remoteVersion, remoteRevision pgtype.Int8
	var allocationRevision int64
	err = tx.QueryRow(ctx, `SELECT l.external_sku, c.environment,
		i.actual_quantity, i.remote_version, i.remote_revision, COALESCE(i.allocation_revision,0)
		FROM channel_listings l JOIN channels c ON c.id=l.channel_id
		LEFT JOIN simulated_channel_inventory i ON i.listing_id=l.id
		WHERE l.id=$1::uuid AND l.channel_id=$2::uuid FOR UPDATE OF l`, req.ListingID, req.ChannelID).
		Scan(&externalSKU, &environment, &actual, &remoteVersion, &remoteRevision, &allocationRevision)
	if errors.Is(err, pgx.ErrNoRows) {
		return PushResult{}, ErrNotFound
	}
	if err != nil {
		return PushResult{}, err
	}
	if environment != "simulated" {
		return PushResult{}, &RefusedError{Reason: "simulator refuses non-simulated environment"}
	}
	if externalSKU != req.ExternalSKU {
		return PushResult{}, &RefusedError{Reason: "listing mapping changed"}
	}
	if remoteVersion.Valid && (remoteVersion.Int64 > req.Version || remoteVersion.Int64 == req.Version && allocationRevision > req.AllocationRevision) {
		// The stale write is rejected without mutation; returning the current read-back makes
		// the idempotent no-op distinguishable from a transport failure.
		return PushResult{Accepted: true, Reported: actual.Int64, Message: "stale remote version ignored"}, nil
	}
	if remoteVersion.Valid && remoteVersion.Int64 == req.Version && allocationRevision == req.AllocationRevision && !req.Repair {
		// Duplicate delivery is idempotent. An external same-version change is left for
		// reconciliation, which must present the observed revision to repair it.
		return PushResult{Accepted: true, Reported: actual.Int64}, nil
	}
	if req.Repair && req.ExpectedRemoteRevision != remoteRevision.Int64 {
		return PushResult{Accepted: false, Reported: actual.Int64, Message: "remote revision changed before repair"}, nil
	}
	if !remoteVersion.Valid {
		_, err = tx.Exec(ctx, `INSERT INTO simulated_channel_inventory
			(listing_id,channel_id,external_sku,actual_quantity,remote_version,remote_revision,allocation_revision)
			VALUES ($1::uuid,$2::uuid,$3,$4,$5,1,$6)`, req.ListingID, req.ChannelID, externalSKU, req.Quantity, req.Version, req.AllocationRevision)
	} else {
		_, err = tx.Exec(ctx, `UPDATE simulated_channel_inventory
			SET actual_quantity=$2, remote_version=$3, remote_revision=remote_revision+1, observed_at=clock_timestamp(), allocation_revision=$4
			WHERE listing_id=$1::uuid`, req.ListingID, req.Quantity, req.Version, req.AllocationRevision)
	}
	if err != nil {
		return PushResult{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return PushResult{}, err
	}
	if timeoutAfterApply > 0 {
		return PushResult{}, errors.New("simulated acknowledgement timeout after remote apply")
	}
	return PushResult{Accepted: true, Reported: req.Quantity}, nil
}

// ReadStock reads the simulator-owned remote quantity, never channel_listings report fields.
func (s *Simulator) ReadStock(ctx context.Context, listingID string) (ChannelStockSnapshot, error) {
	if s == nil || s.pool == nil {
		return ChannelStockSnapshot{}, ErrUnavailable
	}
	var snapshot ChannelStockSnapshot
	var environment string
	err := s.pool.QueryRow(ctx, `SELECT i.listing_id::text, i.actual_quantity,
		i.remote_version, i.remote_revision, i.observed_at, c.environment
		FROM simulated_channel_inventory i JOIN channels c ON c.id=i.channel_id
		WHERE i.listing_id=$1::uuid`, listingID).Scan(&snapshot.ListingID, &snapshot.Quantity,
		&snapshot.RemoteVersion, &snapshot.RemoteRevision, &snapshot.ObservedAt, &environment)
	if errors.Is(err, pgx.ErrNoRows) {
		return ChannelStockSnapshot{}, ErrNotFound
	}
	if err != nil {
		return ChannelStockSnapshot{}, err
	}
	if environment != "simulated" {
		return ChannelStockSnapshot{}, &RefusedError{Reason: "simulator refuses non-simulated environment"}
	}
	snapshot.ObservedAt = snapshot.ObservedAt.UTC()
	return snapshot, nil
}

// FailNext makes the next n pushes fail as a transport error would.
func (s *Simulator) FailNext(n int) { s.ConfigureFault(n, 0, "", "", "") }

// RefuseNext makes the next n pushes answer and decline.
func (s *Simulator) RefuseNext(n int, message string) {
	s.ConfigureFault(0, n, "", "", message)
}

// ConfigureFault atomically replaces all pending simulator faults. Replacing rather than
// accumulating state makes a test reset deterministic and prevents an old scope/message from
// leaking into the next scenario.
func (s *Simulator) ConfigureFault(fail, refuse int, channelID, sku, message string) {
	s.mu.Lock()
	s.failNext, s.refuseNext, s.timeoutAfterApply = fail, refuse, 0
	s.faultChannelID, s.faultSKU = channelID, sku
	if message != "" {
		s.lastError = message
	} else {
		s.lastError = "listing is archived on this channel"
	}
	s.mu.Unlock()
}

func (s *Simulator) TimeoutAfterNext(n int, channelID, sku string) {
	s.mu.Lock()
	s.failNext, s.refuseNext, s.timeoutAfterApply = 0, 0, n
	s.faultChannelID, s.faultSKU = channelID, sku
	s.mu.Unlock()
}

func faultScopeMatches(channelID, sku string, req PushRequest) bool {
	return (channelID == "" || channelID == req.ChannelID) && (sku == "" || sku == req.SKU)
}

// Report lets a test or a reconciliation script state what the channel claims it holds,
// independently of what the core pushed. It is how drift is produced deliberately rather than
// waited for.
//
// The listing is addressed by (channel, SKU) rather than by listing id because that is how
// an operator and a test script both think about it, and because the channel's own
// identifiers are what the reconciliation is about.
//
// The change lands in the simulator-owned remote inventory table and is audited transactionally.
func (s *Simulator) Report(ctx context.Context, channelID, variantSKU string, quantity int64) error {
	if s == nil || s.pool == nil {
		return ErrUnavailable
	}
	if quantity < 0 {
		return ErrValidation
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var listingID, externalSKU, environment, basis string
	err = tx.QueryRow(ctx, `SELECT l.id::text,l.external_sku,c.environment,l.quantity_basis FROM channel_listings l
		JOIN product_variants v ON v.id=l.variant_id JOIN channels c ON c.id=l.channel_id
		WHERE l.channel_id=$1::uuid AND v.sku=$2 AND l.listed FOR UPDATE OF l`, channelID, variantSKU).
		Scan(&listingID, &externalSKU, &environment, &basis)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if environment != "simulated" {
		return &RefusedError{Reason: "simulator external changes are disabled outside simulated channels"}
	}
	var revision int64
	err = tx.QueryRow(ctx, `INSERT INTO simulated_channel_inventory
		(listing_id,channel_id,external_sku,actual_quantity,remote_version,remote_revision)
		VALUES ($1::uuid,$2::uuid,$3,$4,0,1)
		ON CONFLICT (listing_id) DO UPDATE SET actual_quantity=EXCLUDED.actual_quantity,
		remote_revision=simulated_channel_inventory.remote_revision+1,observed_at=clock_timestamp()
		RETURNING remote_revision`, listingID, channelID, externalSKU, quantity).Scan(&revision)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO simulator_external_adjustments
		(listing_id,channel_id,external_sku,canonical_sku,quantity,remote_revision)
		VALUES ($1::uuid,$2::uuid,$3,$4,$5,$6)`, listingID, channelID, externalSKU, variantSKU, quantity, revision); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	// Persist reported_quantity only from an adapter read-back, never from the request value.
	observed, err := s.ReadStock(ctx, listingID)
	if err != nil {
		return err
	}
	column := "reported_quantity"
	if basis == "legacy" {
		column = "reported_on_hand"
	}
	_, err = s.pool.Exec(ctx, `UPDATE channel_listings SET `+column+`=$2,reported_at=clock_timestamp(),updated_at=clock_timestamp() WHERE id=$1::uuid`, listingID, observed.Quantity)
	return err
}

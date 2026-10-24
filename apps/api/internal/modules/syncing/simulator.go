package syncing

import (
	"context"
	"errors"
	"strconv"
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
	refuseNext int
	// Optional scope for the active fault; empty values mean any channel/SKU.
	faultChannelID string
	faultSKU       string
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
// "Holds" here is channel_listings.reported_quantity — the third number in the reconciliation.
// Writing it in the same call that accepts the write is what makes a drift test possible at
// all: with only two numbers, agreement is arithmetic, and the project would have no evidence
// that it can detect disagreement.
//
// The number echoed is req.Quantity, the available-to-sell figure it was told, NOT req.OnHand.
// A simulator that echoed the gross on_hand back would report agreement with itself on a channel
// holding a different sellable number, and the whole drift surface would be a tautology.
func (s *Simulator) Push(ctx context.Context, req PushRequest) (PushResult, error) {
	s.mu.Lock()
	matched := faultScopeMatches(s.faultChannelID, s.faultSKU, req)
	fail, refuse := 0, 0
	if matched {
		fail, refuse = s.failNext, s.refuseNext
	}
	if fail > 0 {
		s.failNext--
	}
	if refuse > 0 {
		s.refuseNext--
	}
	message := s.lastError
	s.mu.Unlock()

	if fail > 0 {
		return PushResult{}, errors.New("simulated transport failure")
	}
	if refuse > 0 {
		return PushResult{Accepted: false, Message: message}, nil
	}
	// A version the listing has already passed is not re-applied, and the channel says so.
	// The dispatcher treats that as superseded; the simulator reports it here so the
	// behaviour is visible from the adapter's side too.
	//
	// It echoes the quantity it ALREADY holds, not its stored version. Returning the version
	// as if it were a quantity was a bug that only surfaced in a superseded-push test: the two
	// are both integers, so nothing typechecked it away.
	var pushedVersion, held pgtype.Int8
	err := s.pool.QueryRow(ctx,
		`SELECT pushed_version, COALESCE(reported_quantity, pushed_quantity)
		 FROM channel_listings WHERE id = $1::uuid`, req.ListingID).Scan(&pushedVersion, &held)
	if err != nil {
		return PushResult{}, err
	}
	if pushedVersion.Valid && pushedVersion.Int64 >= req.Version {
		reported := int64(0)
		if held.Valid {
			reported = held.Int64
		}
		return PushResult{Accepted: true, Reported: reported,
			Message: "already at version " + strconv.FormatInt(pushedVersion.Int64, 10)}, nil
	}
	return PushResult{Accepted: true, Reported: req.Quantity}, nil
}

func faultScopeMatches(channelID, sku string, req PushRequest) bool {
	return (channelID == "" || channelID == req.ChannelID) && (sku == "" || sku == req.SKU)
}

// FailNext makes the next n pushes fail as a transport error would.
func (s *Simulator) FailNext(n int) {
	s.ConfigureFault(n, 0, "", "", "")
}

// RefuseNext makes the next n pushes answer and decline.
func (s *Simulator) RefuseNext(n int, message string) {
	s.ConfigureFault(0, n, "", "", message)
}

// ConfigureFault atomically replaces all pending simulator faults. Replacing rather than
// accumulating state makes a test reset deterministic and prevents an old scope/message from
// leaking into the next scenario.
func (s *Simulator) ConfigureFault(fail, refuse int, channelID, sku, message string) {
	s.mu.Lock()
	s.failNext = fail
	s.refuseNext = refuse
	s.faultChannelID = channelID
	s.faultSKU = sku
	if message != "" {
		s.lastError = message
	} else {
		s.lastError = "listing is archived on this channel"
	}
	s.mu.Unlock()
}

// Report lets a test or a reconciliation script state what the channel claims it holds,
// independently of what the core pushed. It is how drift is produced deliberately rather than
// waited for.
//
// The listing is addressed by (channel, SKU) rather than by listing id because that is how
// an operator and a test script both think about it, and because the channel's own
// identifiers are what the reconciliation is about.
//
// The number lands on the column the row's own basis uses: reported_quantity for an ATS row,
// reported_on_hand for a legacy one. Writing an ATS figure into reported_on_hand would relocate
// the value the drift detector reads out from under it, which is the same class of error this
// change exists to remove.
func (s *Simulator) Report(ctx context.Context, channelID, variantSKU string, quantity int64) error {
	tag, err := s.pool.Exec(ctx, `UPDATE channel_listings l
		SET reported_quantity = CASE WHEN l.quantity_basis = 'ats' THEN $3::bigint ELSE l.reported_quantity END,
		    reported_on_hand  = CASE WHEN l.quantity_basis = 'legacy' THEN $3::bigint ELSE l.reported_on_hand END,
		    reported_at = clock_timestamp(), updated_at = clock_timestamp()
		FROM product_variants v
		WHERE l.variant_id = v.id AND v.sku = $2::text AND l.channel_id = $1::uuid`,
		channelID, variantSKU, quantity)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

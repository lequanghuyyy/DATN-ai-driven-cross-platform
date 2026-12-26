package orderload

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
)

var (
	ErrInvalidID          = errors.New("order load identifier must be a UUID")
	orderLoadUUID         = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	ErrDisabled           = errors.New("order load simulator is disabled")
	ErrSourceNotAllowed   = errors.New("order load source is not an allowed simulator channel")
	ErrRunNotFound        = errors.New("order load run not found")
	ErrRunLimit           = errors.New("maximum concurrent order load runs reached")
	ErrRunConflict        = errors.New("order load run is not stoppable")
	ErrStorageUnavailable = errors.New("order load storage unavailable")
)

type Request struct {
	Mode            Mode          `json:"mode"`
	Seed            int64         `json:"seed"`
	Rate            float64       `json:"rate"`
	BurstRate       float64       `json:"burst_rate,omitempty"`
	BurstAfterMS    int64         `json:"burst_after_ms,omitempty"`
	BurstDurationMS int64         `json:"burst_duration_ms,omitempty"`
	DurationMS      int64         `json:"duration_ms"`
	MaxEvents       int           `json:"max_events"`
	Concurrency     int           `json:"concurrency"`
	StartAt         time.Time     `json:"start_at"`
	ShopID          string        `json:"shop_id"`
	ChannelID       string        `json:"channel_id"`
	Catalog         []CatalogItem `json:"catalog,omitempty"`
}

type PublicConfig struct {
	Mode            Mode          `json:"mode"`
	Seed            int64         `json:"seed"`
	Rate            float64       `json:"rate"`
	BurstRate       float64       `json:"burst_rate,omitempty"`
	BurstAfterMS    int64         `json:"burst_after_ms,omitempty"`
	BurstDurationMS int64         `json:"burst_duration_ms,omitempty"`
	DurationMS      int64         `json:"duration_ms"`
	MaxEvents       int           `json:"max_events"`
	Concurrency     int           `json:"concurrency"`
	StartAt         time.Time     `json:"start_at"`
	ShopID          string        `json:"shop_id"`
	ChannelID       string        `json:"channel_id"`
	Catalog         []CatalogItem `json:"catalog"`
}

type RunView struct {
	ID                string       `json:"id"`
	Config            PublicConfig `json:"config"`
	ConfigHash        string       `json:"config_hash"`
	InputHash         string       `json:"input_hash"`
	GeneratorVersion  string       `json:"generator_version"`
	Status            string       `json:"status"`
	PlannedEvents     int          `json:"planned_events"`
	SentEvents        int          `json:"sent_events"`
	ProcessedEvents   int          `json:"processed_events"`
	QuarantinedEvents int          `json:"quarantined_events"`
	FailedEvents      int          `json:"failed_events"`
	CancelledEvents   int          `json:"cancelled_events"`
	ErrorMessage      string       `json:"error_message,omitempty"`
	SimulatorOnly     bool         `json:"simulator_only"`
	CreatedAt         time.Time    `json:"created_at"`
	StartedAt         *time.Time   `json:"started_at,omitempty"`
	CompletedAt       *time.Time   `json:"completed_at,omitempty"`
}

type CatalogView struct {
	ExternalListingID string `json:"external_listing_id"`
	ExternalVariantID string `json:"external_variant_id,omitempty"`
	SKU               string `json:"sku"`
	OnHand            int64  `json:"on_hand"`
	AvailableToSell   int64  `json:"available_to_sell"`
}

type CatalogResponse struct {
	ShopID    string        `json:"shop_id"`
	ChannelID string        `json:"channel_id"`
	Items     []CatalogView `json:"items"`
}

type EventView struct {
	Sequence          int                        `json:"sequence"`
	EventID           string                     `json:"event_id"`
	ExternalOrderID   string                     `json:"external_order_id"`
	ScheduledOffsetMS int64                      `json:"scheduled_offset_ms"`
	Payload           orders.CanonicalOrderEvent `json:"payload"`
	ProcessingStatus  string                     `json:"processing_status"`
	SentAt            *time.Time                 `json:"sent_at,omitempty"`
	ReceivedAt        *time.Time                 `json:"received_at,omitempty"`
	HTTPStatus        *int                       `json:"http_status,omitempty"`
	LatencyMS         *int64                     `json:"latency_ms,omitempty"`
	EventRecordID     string                     `json:"event_record_id,omitempty"`
	OrderID           string                     `json:"order_id,omitempty"`
	ErrorCode         string                     `json:"error_code,omitempty"`
}

type Service struct {
	pool      *pgxpool.Pool
	inbound   *orders.InboundService
	env       string
	enabled   bool
	maxActive int
	mu        sync.Mutex
	active    map[string]*runControl
}

type runControl struct {
	cancel context.CancelFunc
	mu     sync.Mutex
	stop   bool
}

func NewService(pool *pgxpool.Pool, inbound *orders.InboundService, environment string, enabled bool) *Service {
	return &Service{pool: pool, inbound: inbound, env: environment, enabled: enabled, maxActive: 2, active: make(map[string]*runControl)}
}

func (s *Service) Enabled() bool { return s != nil && s.enabled && s.env != "production" }

func (s *Service) Recover(ctx context.Context) error {
	if s == nil || s.pool == nil {
		return nil
	}
	_, err := s.pool.Exec(ctx, `UPDATE order_load_runs SET status='failed', completed_at=clock_timestamp(), error_message='worker stopped before server restart recovery' WHERE status IN ('pending','running','stopping')`)
	return err
}

func (s *Service) Start(ctx context.Context, request Request) (RunView, error) {
	if !s.Enabled() {
		return RunView{}, ErrDisabled
	}
	if s.pool == nil || s.inbound == nil {
		return RunView{}, ErrStorageUnavailable
	}
	if !orderLoadUUID.MatchString(request.ChannelID) || !orderLoadUUID.MatchString(request.ShopID) {
		return RunView{}, ErrInvalidID
	}
	catalog, err := s.safeCatalog(ctx, request.ShopID, request.ChannelID, request.Catalog)
	if err != nil {
		return RunView{}, err
	}
	request.Catalog = make([]CatalogItem, len(catalog))
	for i, item := range catalog {
		request.Catalog[i] = item
	}
	if request.StartAt.IsZero() {
		request.StartAt = time.Now().UTC().Truncate(time.Millisecond)
	}
	config := request.config()
	if err := config.Validate(); err != nil {
		return RunView{}, err
	}
	events, err := Generate(config)
	if err != nil {
		return RunView{}, err
	}
	input := ToInputRecords("", config.Seed, events)
	configHash, err := ConfigHash(config)
	if err != nil {
		return RunView{}, err
	}
	inputHash, err := InputHash(input)
	if err != nil {
		return RunView{}, err
	}
	public := toPublic(config)
	configJSON, err := json.Marshal(public)
	if err != nil {
		return RunView{}, err
	}

	s.mu.Lock()
	if len(s.active) >= s.maxActive {
		s.mu.Unlock()
		return RunView{}, ErrRunLimit
	}
	s.mu.Unlock()

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return RunView{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var runID string
	err = tx.QueryRow(ctx, `INSERT INTO order_load_runs
		(shop_id,channel_id,mode,seed,generator_version,config,config_hash,input_hash,status,planned_events)
		VALUES ($1::uuid,$2::uuid,$3,$4,$5,$6::jsonb,$7,$8,'pending',$9) RETURNING id::text`,
		config.ShopID, config.ChannelID, config.Mode, config.Seed, GeneratorVersion, configJSON, configHash, inputHash, len(events)).Scan(&runID)
	if err != nil {
		return RunView{}, err
	}
	for _, event := range events {
		payload, marshalErr := json.Marshal(event.Payload)
		if marshalErr != nil {
			return RunView{}, marshalErr
		}
		if _, err = tx.Exec(ctx, `INSERT INTO order_load_events
			(run_id,sequence,event_id,external_order_id,scheduled_offset_ms,event_timestamp,payload)
			VALUES ($1::uuid,$2,$3,$4,$5,$6,$7::jsonb)`, runID, event.Sequence, event.Payload.EventID, event.Payload.ExternalOrderID, event.ScheduledOffsetMS, event.Payload.EventTimestamp, payload); err != nil {
			return RunView{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return RunView{}, err
	}

	workerCtx, cancel := context.WithCancel(context.Background())
	control := &runControl{cancel: cancel}
	s.mu.Lock()
	s.active[runID] = control
	s.mu.Unlock()
	go s.run(workerCtx, control, runID, config, events)
	return s.Get(ctx, runID)
}

func (s *Service) Stop(ctx context.Context, runID string) (RunView, error) {
	if !s.Enabled() {
		return RunView{}, ErrDisabled
	}
	if s.pool == nil || s.inbound == nil {
		return RunView{}, ErrStorageUnavailable
	}
	if !orderLoadUUID.MatchString(runID) {
		return RunView{}, ErrInvalidID
	}
	s.mu.Lock()
	control := s.active[runID]
	s.mu.Unlock()
	if control == nil {
		var status string
		if err := s.pool.QueryRow(ctx, `SELECT status FROM order_load_runs WHERE id=$1::uuid`, runID).Scan(&status); errors.Is(err, pgx.ErrNoRows) {
			return RunView{}, ErrRunNotFound
		} else if err != nil {
			return RunView{}, err
		}
		if status != "pending" && status != "running" && status != "stopping" {
			return RunView{}, ErrRunConflict
		}
		_, err := s.pool.Exec(ctx, `UPDATE order_load_runs SET status='cancelled', completed_at=clock_timestamp(), error_message='worker unavailable' WHERE id=$1::uuid`, runID)
		if err != nil {
			return RunView{}, err
		}
		return s.Get(ctx, runID)
	}
	control.mu.Lock()
	control.stop = true
	control.mu.Unlock()
	_, err := s.pool.Exec(ctx, `UPDATE order_load_runs SET status='stopping' WHERE id=$1::uuid AND status IN ('pending','running')`, runID)
	if err != nil {
		return RunView{}, err
	}
	control.cancel()
	return s.Get(ctx, runID)
}

func (s *Service) Get(ctx context.Context, runID string) (RunView, error) {
	if s == nil || !s.Enabled() {
		return RunView{}, ErrDisabled
	}
	if s.pool == nil {
		return RunView{}, ErrStorageUnavailable
	}
	if !orderLoadUUID.MatchString(runID) {
		return RunView{}, ErrInvalidID
	}
	row := s.pool.QueryRow(ctx, `SELECT id::text,config,config_hash,input_hash,generator_version,status,planned_events,sent_events,
		processed_events,quarantined_events,failed_events,cancelled_events,COALESCE(error_message,''),simulator_only,created_at,started_at,completed_at
		FROM order_load_runs WHERE id=$1::uuid`, runID)
	return scanRun(row)
}

func (s *Service) List(ctx context.Context, limit int) ([]RunView, error) {
	if s == nil || !s.Enabled() {
		return nil, ErrDisabled
	}
	if s.pool == nil {
		return nil, ErrStorageUnavailable
	}
	if limit < 1 || limit > 100 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx, `SELECT id::text,config,config_hash,input_hash,generator_version,status,planned_events,sent_events,
		processed_events,quarantined_events,failed_events,cancelled_events,COALESCE(error_message,''),simulator_only,created_at,started_at,completed_at
		FROM order_load_runs ORDER BY created_at DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]RunView, 0)
	for rows.Next() {
		run, scanErr := scanRun(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		result = append(result, run)
	}
	return result, rows.Err()
}

func (s *Service) Catalog(ctx context.Context, shopID, channelID string) (CatalogResponse, error) {
	if !s.Enabled() {
		return CatalogResponse{}, ErrDisabled
	}
	if s.pool == nil {
		return CatalogResponse{}, ErrStorageUnavailable
	}
	if !orderLoadUUID.MatchString(channelID) || (shopID != "" && !orderLoadUUID.MatchString(shopID)) {
		return CatalogResponse{}, ErrInvalidID
	}
	resolvedShopID, err := s.resolveShopID(ctx, shopID, channelID)
	if err != nil {
		return CatalogResponse{}, err
	}
	if err := s.validateSource(ctx, resolvedShopID, channelID); err != nil {
		return CatalogResponse{}, err
	}
	rows, err := s.pool.Query(ctx, `SELECT l.external_sku,COALESCE(l.external_variant_id,''),v.sku,
		COALESCE(b.on_hand,0),GREATEST(COALESCE(b.on_hand-b.reserved-b.safety_buffer,0),0)
		FROM channel_listings l JOIN product_variants v ON v.id=l.variant_id
		JOIN products p ON p.id=v.product_id LEFT JOIN inventory_balances b ON b.variant_id=v.id
		WHERE l.channel_id=$1::uuid AND l.listed AND v.is_active AND p.status='active' AND v.price_minor IS NOT NULL
		ORDER BY l.external_sku`, channelID)
	if err != nil {
		return CatalogResponse{}, err
	}
	defer rows.Close()
	items := make([]CatalogView, 0)
	for rows.Next() {
		var item CatalogView
		if err := rows.Scan(&item.ExternalListingID, &item.ExternalVariantID, &item.SKU, &item.OnHand, &item.AvailableToSell); err != nil {
			return CatalogResponse{}, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return CatalogResponse{}, err
	}
	return CatalogResponse{ShopID: resolvedShopID, ChannelID: channelID, Items: items}, nil
}

func (s *Service) Events(ctx context.Context, runID string, limit, offset int) ([]EventView, error) {
	if s == nil || !s.Enabled() {
		return nil, ErrDisabled
	}
	if s.pool == nil {
		return nil, ErrStorageUnavailable
	}
	if !orderLoadUUID.MatchString(runID) {
		return nil, ErrInvalidID
	}
	if limit < 1 || limit > 100000 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}
	rows, err := s.pool.Query(ctx, `SELECT sequence,event_id,external_order_id,scheduled_offset_ms,payload,processing_status,
		sent_at,received_at,http_status,latency_ms,COALESCE(event_record_id::text,''),COALESCE(order_id::text,''),COALESCE(error_code,'')
		FROM order_load_events WHERE run_id=$1::uuid ORDER BY sequence LIMIT $2 OFFSET $3`, runID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]EventView, 0)
	for rows.Next() {
		var view EventView
		var payload []byte
		var sent, received pgtype.Timestamptz
		var httpStatus pgtype.Int2
		var latency pgtype.Int8
		if err := rows.Scan(&view.Sequence, &view.EventID, &view.ExternalOrderID, &view.ScheduledOffsetMS, &payload, &view.ProcessingStatus, &sent, &received, &httpStatus, &latency, &view.EventRecordID, &view.OrderID, &view.ErrorCode); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(payload, &view.Payload); err != nil {
			return nil, err
		}
		view.SentAt = nullableTime(sent)
		view.ReceivedAt = nullableTime(received)
		if httpStatus.Valid {
			value := int(httpStatus.Int16)
			view.HTTPStatus = &value
		}
		if latency.Valid {
			value := latency.Int64
			view.LatencyMS = &value
		}
		result = append(result, view)
	}
	return result, rows.Err()
}

func (s *Service) Results(ctx context.Context, runID string) ([]ResultRecord, error) {
	events, err := s.Events(ctx, runID, 100000, 0)
	if err != nil {
		return nil, err
	}
	results := make([]ResultRecord, 0, len(events))
	for _, event := range events {
		record := ResultRecord{RunID: runID, Sequence: event.Sequence, ProcessingStatus: event.ProcessingStatus, EventRecordID: event.EventRecordID, OrderID: event.OrderID, ErrorCode: event.ErrorCode}
		if event.SentAt != nil {
			record.SentAt = event.SentAt.Format(time.RFC3339Nano)
		}
		if event.ReceivedAt != nil {
			record.ReceivedAt = event.ReceivedAt.Format(time.RFC3339Nano)
		}
		if event.HTTPStatus != nil {
			record.HTTPStatus = *event.HTTPStatus
		}
		if event.LatencyMS != nil {
			record.LatencyMS = *event.LatencyMS
		}
		results = append(results, record)
	}
	return results, nil
}

func (s *Service) Input(ctx context.Context, runID string) ([]InputRecord, error) {
	if s == nil || !s.Enabled() {
		return nil, ErrDisabled
	}
	if s.pool == nil {
		return nil, ErrStorageUnavailable
	}
	if !orderLoadUUID.MatchString(runID) {
		return nil, ErrInvalidID
	}
	var seed int64
	var version string
	if err := s.pool.QueryRow(ctx, `SELECT seed,generator_version FROM order_load_runs WHERE id=$1::uuid`, runID).Scan(&seed, &version); errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrRunNotFound
	} else if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT sequence,scheduled_offset_ms,payload FROM order_load_events WHERE run_id=$1::uuid ORDER BY sequence`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]InputRecord, 0)
	for rows.Next() {
		var record InputRecord
		var payload []byte
		if err := rows.Scan(&record.Sequence, &record.ScheduledOffsetMS, &payload); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(payload, &record.Payload); err != nil {
			return nil, err
		}
		record.RunID, record.Seed, record.GeneratorVersion = runID, seed, version
		result = append(result, record)
	}
	return result, rows.Err()
}

func (s *Service) validateSource(ctx context.Context, shopID, channelID string) error {
	var environment, status string
	err := s.pool.QueryRow(ctx, `SELECT environment,status FROM channels WHERE id=$1::uuid AND shop_id=$2::uuid`, channelID, shopID).Scan(&environment, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrSourceNotAllowed
	}
	if err != nil {
		return err
	}
	if environment != "simulated" || (status != "connected" && status != "syncing") {
		return ErrSourceNotAllowed
	}
	return nil
}

func (s *Service) resolveShopID(ctx context.Context, shopID, channelID string) (string, error) {
	if shopID != "" {
		return shopID, nil
	}
	var resolved string
	err := s.pool.QueryRow(ctx, `SELECT shop_id::text FROM channels WHERE id=$1::uuid AND environment='simulated'`, channelID).Scan(&resolved)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrSourceNotAllowed
	}
	if err != nil {
		return "", err
	}
	return resolved, nil
}

func (s *Service) safeCatalog(ctx context.Context, shopID, channelID string, requested []CatalogItem) ([]CatalogItem, error) {
	if err := s.validateSource(ctx, shopID, channelID); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT l.external_sku,COALESCE(l.external_variant_id,'')
		FROM channel_listings l JOIN product_variants v ON v.id=l.variant_id JOIN products p ON p.id=v.product_id
		WHERE l.channel_id=$1::uuid AND l.listed AND v.is_active AND p.status='active' AND v.price_minor IS NOT NULL
		ORDER BY l.external_sku`, channelID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	available := make(map[string]CatalogItem)
	ordered := make([]CatalogItem, 0)
	for rows.Next() {
		var item CatalogItem
		if err := rows.Scan(&item.ExternalListingID, &item.ExternalVariantID); err != nil {
			return nil, err
		}
		available[item.ExternalListingID+"\x00"+item.ExternalVariantID] = item
		ordered = append(ordered, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(requested) == 0 {
		if len(ordered) == 0 {
			return nil, ErrSourceNotAllowed
		}
		return ordered, nil
	}
	result := make([]CatalogItem, 0, len(requested))
	for _, item := range requested {
		verified, ok := available[item.ExternalListingID+"\x00"+item.ExternalVariantID]
		if !ok {
			return nil, ErrSourceNotAllowed
		}
		result = append(result, verified)
	}
	return result, nil
}

func (s *Service) run(ctx context.Context, control *runControl, runID string, config Config, events []Event) {
	defer func() {
		s.mu.Lock()
		delete(s.active, runID)
		s.mu.Unlock()
	}()
	_, _ = s.pool.Exec(context.Background(), `UPDATE order_load_runs SET status='running',started_at=clock_timestamp() WHERE id=$1::uuid AND status='pending'`, runID)
	result := Execute(ctx, config.StartAt, config.Concurrency, events, func(sendCtx context.Context, event Event) Response {
		if sendCtx.Err() != nil {
			return Response{ProcessingStatus: "cancelled", ErrorCode: "RUN_STOPPED"}
		}
		payload, err := json.Marshal(event.Payload)
		if err != nil {
			return Response{ProcessingStatus: "failed", ErrorCode: "PAYLOAD_ENCODING"}
		}
		inboundResult, err := s.inbound.Receive(sendCtx, orders.SimulatorAdapter{}, payload)
		if err == nil {
			status := "processed"
			code := http.StatusOK
			if inboundResult.Status == orders.InboundQuarantined {
				status, code = "quarantined", http.StatusAccepted
			}
			return Response{HTTPStatus: code, ProcessingStatus: status, EventRecordID: inboundResult.EventRecordID, OrderID: inboundResult.OrderID}
		}
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return Response{ProcessingStatus: "cancelled", ErrorCode: "RUN_STOPPED"}
		}
		code := http.StatusServiceUnavailable
		errorCode := "STORAGE_UNAVAILABLE"
		if errors.Is(err, orders.ErrInboundConflict) {
			code, errorCode = http.StatusConflict, "EVENT_CONFLICT"
		}
		if errors.Is(err, orders.ErrValidation) {
			code, errorCode = http.StatusBadRequest, "INVALID_EVENT"
		}
		if errors.Is(err, orders.ErrInboundSourceNotFound) {
			code, errorCode = http.StatusNotFound, "SOURCE_NOT_FOUND"
		}
		return Response{HTTPStatus: code, ProcessingStatus: "failed", ErrorCode: errorCode}
	}, func(record ResultRecord) {
		ctxUpdate, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var sent, received time.Time
		_ = sent
		_ = received
		_, _ = s.pool.Exec(ctxUpdate, `UPDATE order_load_events SET processing_status=$3,sent_at=$4::timestamptz,received_at=$5::timestamptz,http_status=$6,latency_ms=$7,event_record_id=NULLIF($8,'')::uuid,order_id=NULLIF($9,'')::uuid,error_code=NULLIF($10,'') WHERE run_id=$1::uuid AND sequence=$2`, runID, record.Sequence, record.ProcessingStatus, record.SentAt, record.ReceivedAt, record.HTTPStatus, record.LatencyMS, record.EventRecordID, record.OrderID, record.ErrorCode)
		s.refreshCounters(ctxUpdate, runID)
	})
	if ctx.Err() != nil || isStopped(control) {
		ctxUpdate, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = s.pool.Exec(ctxUpdate, `UPDATE order_load_events SET processing_status='cancelled' WHERE run_id=$1::uuid AND processing_status='pending'`, runID)
		s.refreshCounters(ctxUpdate, runID)
	}
	ctxUpdate, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	status := "completed"
	message := ""
	if isStopped(control) || ctx.Err() != nil {
		status, message = "cancelled", "stopped by operator"
	}
	if result.Failed > 0 && result.Processed == 0 && result.Quarantined == 0 && status == "completed" {
		status, message = "failed", "all dispatched events failed"
	}
	_, _ = s.pool.Exec(ctxUpdate, `UPDATE order_load_runs SET status=$2,completed_at=clock_timestamp(),error_message=NULLIF($3,'') WHERE id=$1::uuid`, runID, status, message)
}

func (s *Service) refreshCounters(ctx context.Context, runID string) {
	_, _ = s.pool.Exec(ctx, `UPDATE order_load_runs r SET sent_events=(SELECT count(*) FROM order_load_events e WHERE e.run_id=r.id AND e.sent_at IS NOT NULL),
		processed_events=(SELECT count(*) FROM order_load_events e WHERE e.run_id=r.id AND e.processing_status='processed'),
		quarantined_events=(SELECT count(*) FROM order_load_events e WHERE e.run_id=r.id AND e.processing_status='quarantined'),
		failed_events=(SELECT count(*) FROM order_load_events e WHERE e.run_id=r.id AND e.processing_status='failed'),
		cancelled_events=(SELECT count(*) FROM order_load_events e WHERE e.run_id=r.id AND e.processing_status='cancelled') WHERE r.id=$1::uuid`, runID)
}

func isStopped(control *runControl) bool {
	control.mu.Lock()
	defer control.mu.Unlock()
	return control.stop
}

type rowScanner interface{ Scan(...any) error }

func scanRun(row rowScanner) (RunView, error) {
	var view RunView
	var config []byte
	var started, completed pgtype.Timestamptz
	err := row.Scan(&view.ID, &config, &view.ConfigHash, &view.InputHash, &view.GeneratorVersion, &view.Status, &view.PlannedEvents, &view.SentEvents, &view.ProcessedEvents, &view.QuarantinedEvents, &view.FailedEvents, &view.CancelledEvents, &view.ErrorMessage, &view.SimulatorOnly, &view.CreatedAt, &started, &completed)
	if errors.Is(err, pgx.ErrNoRows) {
		return RunView{}, ErrRunNotFound
	}
	if err != nil {
		return RunView{}, err
	}
	if err := json.Unmarshal(config, &view.Config); err != nil {
		return RunView{}, err
	}
	view.StartedAt, view.CompletedAt = nullableTime(started), nullableTime(completed)
	return view, nil
}

func nullableTime(value pgtype.Timestamptz) *time.Time {
	if !value.Valid {
		return nil
	}
	t := value.Time
	return &t
}

func (r Request) config() Config {
	return Config{Mode: r.Mode, Seed: r.Seed, Rate: r.Rate, BurstRate: r.BurstRate, BurstAfter: time.Duration(r.BurstAfterMS) * time.Millisecond, BurstDuration: time.Duration(r.BurstDurationMS) * time.Millisecond, Duration: time.Duration(r.DurationMS) * time.Millisecond, MaxEvents: r.MaxEvents, Concurrency: r.Concurrency, StartAt: r.StartAt, ShopID: r.ShopID, ChannelID: r.ChannelID, Catalog: r.Catalog}
}

func toPublic(c Config) PublicConfig {
	return PublicConfig{Mode: c.Mode, Seed: c.Seed, Rate: c.Rate, BurstRate: c.BurstRate, BurstAfterMS: c.BurstAfter.Milliseconds(), BurstDurationMS: c.BurstDuration.Milliseconds(), DurationMS: c.Duration.Milliseconds(), MaxEvents: c.MaxEvents, Concurrency: c.Concurrency, StartAt: c.StartAt, ShopID: c.ShopID, ChannelID: c.ChannelID, Catalog: c.Catalog}
}

func (s *Service) String() string {
	return fmt.Sprintf("orderload(enabled=%t, env=%s)", s.Enabled(), s.env)
}

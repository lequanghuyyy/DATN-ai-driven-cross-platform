package experiment

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orderload"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
)

// Outcome is what the CLI prints and what summary.json opens with.
type Outcome struct {
	RunID      string  `json:"run_id"`
	OutputDir  string  `json:"output_dir"`
	Status     string  `json:"status"`
	ConfigHash string  `json:"config_hash"`
	InputHash  string  `json:"input_hash"`
	Schema     string  `json:"schema"`
	Summary    Summary `json:"summary"`
}

type oversellStatus struct {
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
	Orders int64  `json:"orders"`
	Units  int64  `json:"units"`
}

type latencySummary struct {
	Count int     `json:"count"`
	P50MS float64 `json:"p50_ms"`
	P95MS float64 `json:"p95_ms"`
	MaxMS float64 `json:"max_ms"`
}

type Summary struct {
	Scenario            string                  `json:"scenario"`
	RunID               string                  `json:"run_id"`
	StartedAt           string                  `json:"started_at"`
	FinishedAt          string                  `json:"finished_at"`
	DurationSeconds     float64                 `json:"duration_seconds"`
	PollSteps           int64                   `json:"poll_steps"`
	ChannelOrders       int64                   `json:"channel_orders"`
	CoreOrders          int64                   `json:"core_orders"`
	AcceptedByChannel   int64                   `json:"accepted_by_channel"`
	RefusedByChannel    int64                   `json:"refused_by_channel"`
	CoreConfirmed       int64                   `json:"core_confirmed"`
	CoreRejected        int64                   `json:"core_rejected"`
	CoreQuarantined     int64                   `json:"core_quarantined"`
	CoreOther           int64                   `json:"core_other"`
	Oversell            oversellStatus          `json:"oversell"`
	Latency             latencySummary          `json:"core_latency_ms"`
	FinalCore           map[string]coreSnapshot `json:"final_core_balances"`
	InvariantViolations []string                `json:"invariant_violations"`
}

// counters is written from the workload goroutines and read by the summary, so every access is
// under the mutex. The latencies are kept whole rather than as a running mean because the
// report cites p50/p95 and a mean cannot produce them.
type counters struct {
	mu                sync.Mutex
	channelOrders     int64
	coreOrders        int64
	acceptedByChannel int64
	refusedByChannel  int64
	coreConfirmed     int64
	coreRejected      int64
	coreQuarantined   int64
	coreOther         int64
	oversellOrders    int64
	oversellUnits     int64
	latencies         []float64
}

func (c *counters) add(result OrderResult) {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch result.Source {
	case "channel":
		c.channelOrders++
	default:
		c.coreOrders++
	}
	if result.ChannelAccepted != nil {
		if *result.ChannelAccepted {
			c.acceptedByChannel++
		} else {
			c.refusedByChannel++
		}
	}
	switch result.CoreStatus {
	case "confirmed":
		c.coreConfirmed++
	case "rejected", "insufficient_stock":
		c.coreRejected++
	case "quarantined":
		c.coreQuarantined++
	case "", "not_submitted":
	default:
		c.coreOther++
	}
	if result.OversellQuantity > 0 {
		c.oversellOrders++
		c.oversellUnits += result.OversellQuantity
	}
	if result.LatencyMS > 0 {
		c.latencies = append(c.latencies, float64(result.LatencyMS))
	}
}

func (c *counters) snapshot() counterTotals {
	c.mu.Lock()
	defer c.mu.Unlock()
	return counterTotals{
		channelOrders: c.channelOrders, coreOrders: c.coreOrders,
		acceptedByChannel: c.acceptedByChannel, refusedByChannel: c.refusedByChannel,
		coreConfirmed: c.coreConfirmed, coreRejected: c.coreRejected,
		coreQuarantined: c.coreQuarantined, coreOther: c.coreOther,
		oversellOrders: c.oversellOrders, oversellUnits: c.oversellUnits,
		latencies: append([]float64(nil), c.latencies...),
	}
}

// counterTotals is a lock-free copy of counters, so reading a summary cannot copy a mutex.
type counterTotals struct {
	channelOrders     int64
	coreOrders        int64
	acceptedByChannel int64
	refusedByChannel  int64
	coreConfirmed     int64
	coreRejected      int64
	coreQuarantined   int64
	coreOther         int64
	oversellOrders    int64
	oversellUnits     int64
	latencies         []float64
}

// state is the running experiment: one schema, one channel model, one poller, and the recorder
// every decision goes through.
type state struct {
	cfg       Config
	runID     string
	db        *database
	ev        *evidence
	log       *slog.Logger
	sim       *syncing.Simulator
	poller    *syncing.Poller
	channels  *channelModel
	inbound   *orders.InboundService
	orders    *orders.Service
	counters  counters
	pollSteps int64
	startAt   time.Time
}

// Run executes one experiment and writes its evidence. It is the whole public surface of the
// package: a CLI and a test both call this and read the Outcome.
func Run(ctx context.Context, cfg Config, stdout io.Writer) (Outcome, error) {
	cfg = withDefaults(cfg)
	configHash, err := cfg.ConfigHash()
	if err != nil {
		return Outcome{}, err
	}
	runID := fmt.Sprintf("%s-%s", time.Now().UTC().Format("20060102t150405"), randomSuffix())
	outputDir := cfg.Output
	if outputDir == "" {
		outputDir = fmt.Sprintf("evidence/experiments/%s-%s", cfg.Scenario, runID)
	}
	if !filepath.IsAbs(outputDir) {
		outputDir = filepath.Join(repoRoot(), outputDir)
	}
	ev, err := newEvidence(outputDir)
	if err != nil {
		return Outcome{}, err
	}
	defer ev.close()

	logger := slog.New(slog.NewTextHandler(io.MultiWriter(stdout, ev.logFile), &slog.HandlerOptions{Level: slog.LevelInfo}))
	logger.Info("experiment starting", "run_id", runID, "scenario", cfg.Scenario, "output", outputDir)

	appCfg, err := config.Load()
	if err != nil {
		return Outcome{}, err
	}
	if appCfg.Env != "test" {
		return Outcome{}, fmt.Errorf("APP_ENV must be test; refusing to run against %q", appCfg.Env)
	}
	db, err := newDatabase(ctx, appCfg, logger)
	if err != nil {
		return Outcome{}, err
	}
	defer db.close(ctx, cfg.KeepSchema)
	if err := db.migrate(ctx); err != nil {
		return Outcome{}, err
	}
	if err := db.ensureExperimentTables(ctx); err != nil {
		return Outcome{}, err
	}
	if err := db.seedShop(ctx); err != nil {
		return Outcome{}, err
	}

	input, err := buildInput(cfg)
	if err != nil {
		return Outcome{}, err
	}
	inputHash, err := orderload.InputHash(input)
	if err != nil {
		return Outcome{}, err
	}
	for _, record := range input {
		if err := ev.input.write(record); err != nil {
			return Outcome{}, err
		}
	}

	s := &state{
		cfg: cfg, runID: runID, db: db, ev: ev, log: logger,
		sim:      syncing.NewSimulator(db.pool),
		inbound:  orders.NewInboundService(db.pool),
		orders:   orders.NewService(db.pool),
		channels: newChannelModel(db),
		startAt:  time.Now(),
	}
	policy, err := syncing.NewQuotaPolicy(cfg.Weights)
	if err != nil {
		return Outcome{}, err
	}
	s.poller = syncing.NewPoller(db.pool, s.sim, policy, logger)
	s.poller.Interval = cfg.PollInterval

	stopSampler := s.startSampler(ctx)
	runErr := s.execute(ctx, input)
	stopSampler()

	outcome := Outcome{RunID: runID, OutputDir: outputDir, ConfigHash: configHash, InputHash: inputHash, Schema: db.schema}
	if runErr != nil {
		outcome.Status = "failed"
	} else {
		outcome.Status = "succeeded"
	}
	summary, err := s.summarise(ctx, runErr)
	if err != nil {
		return outcome, err
	}
	outcome.Summary = summary

	if err := ev.writeJSON("config.json", cfg); err != nil {
		return outcome, err
	}
	if err := ev.writeJSON("summary.json", summary); err != nil {
		return outcome, err
	}
	if err := ev.writeJSON("manifest.json", s.manifest(ctx, cfg, configHash, inputHash, outcome)); err != nil {
		return outcome, err
	}
	if err := ev.writeText("README.md", ev.readme(outcome, cfg)); err != nil {
		return outcome, err
	}
	logger.Info("experiment finished", "run_id", runID, "status", outcome.Status, "output", outputDir)
	return outcome, runErr
}

// execute dispatches to the scenario. Each scenario returns when its workload is done; the
// caller owns the schema lifecycle.
func (s *state) execute(ctx context.Context, input []orderload.InputRecord) error {
	switch s.cfg.Scenario {
	case ScenarioTraffic:
		return s.runTraffic(ctx, input)
	case ScenarioAToB:
		return s.runAToB(ctx)
	case ScenarioContention:
		return s.runContention(ctx)
	case ScenarioStaleChannel:
		return s.runStaleChannel(ctx)
	case ScenarioFailureRecovery:
		return s.runFailureRecovery(ctx)
	default:
		return fmt.Errorf("unknown scenario %q", s.cfg.Scenario)
	}
}

func (s *state) startSampler(ctx context.Context) func() {
	sampleCtx, cancel := context.WithCancel(ctx)
	go func() {
		ticker := time.NewTicker(200 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-sampleCtx.Done():
				return
			case <-ticker.C:
				s.sample(sampleCtx)
			}
		}
	}()
	return cancel
}

func (s *state) sample(ctx context.Context) {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	for _, variantID := range []string{Variant41, Variant42} {
		snap, err := s.db.coreSnapshot(ctx, variantID)
		if err != nil {
			continue
		}
		_ = s.ev.snapshots.write(map[string]any{
			"observed_at": now, "variant_id": variantID,
			"on_hand": snap.OnHand, "reserved": snap.Reserved,
			"safety_buffer": snap.SafetyBuffer, "global_ats": snap.GlobalATS, "version": snap.Version,
		})
	}
	for _, row := range s.channels.rows(time.Now().UTC()) {
		_ = s.ev.channelState.write(row)
	}
}

// coreSale is a direct Core sale, the way a till that is not a marketplace channel sells. It
// bypasses the channel model on purpose: it is how the Core's stock moves ahead of what a
// channel was last told.
func (s *state) coreSale(ctx context.Context, sequence int, sku string, quantity int64) (OrderResult, error) {
	reference := fmt.Sprintf("EXP-POS-%06d", sequence)
	started := time.Now()
	order, err := s.orders.Create(ctx, reference, orders.CreateRequest{
		Reference:   reference,
		ChannelCode: "pos",
		Lines:       []orders.Line{{SKU: sku, Quantity: quantity}},
	})
	result := OrderResult{Sequence: sequence, Source: "core-pos", SKU: sku, Quantity: quantity,
		LatencyMS: time.Since(started).Milliseconds(), CoreDecidedAt: time.Now().UTC().Format(time.RFC3339Nano)}
	if err != nil {
		result.CoreStatus, result.CoreReason = classify(err)
	} else {
		result.CoreStatus = "confirmed"
		result.OrderID = order.ID
	}
	if err := s.record(ctx, result); err != nil {
		return result, err
	}
	return result, nil
}

func classify(err error) (string, string) {
	switch {
	case err == nil:
		return "confirmed", ""
	case errors.Is(err, orders.ErrInsufficientStock):
		return "insufficient_stock", err.Error()
	case errors.Is(err, orders.ErrInboundConflict):
		return "conflict", err.Error()
	case errors.Is(err, orders.ErrDuplicateReference):
		return "duplicate_reference", err.Error()
	case errors.Is(err, orders.ErrValidation):
		return "invalid", err.Error()
	case errors.Is(err, orders.ErrInboundSourceNotFound):
		return "source_not_found", err.Error()
	default:
		return "failed", err.Error()
	}
}

// deliverChannelOrder is the heart of the experiment. It asks the simulated channel to accept
// the order, then submits whatever the channel accepted to the Core, and records both answers.
// The channel never sees the Core's answer and the Core never sees the channel's stock, which is
// the separation that produces a measurable oversell.
func (s *state) deliverChannelOrder(ctx context.Context, sequence int, event orderload.InputRecord, channelCode, externalSKU, sku, variantID string) error {
	raw, err := json.Marshal(event.Payload)
	if err != nil {
		return err
	}
	result := OrderResult{
		Sequence: sequence, Source: "channel", ChannelCode: channelCode,
		ExternalOrderID: event.Payload.ExternalOrderID, ExternalListingID: externalSKU,
		SKU: sku, VariantID: variantID, Quantity: event.Payload.Lines[0].Quantity,
	}
	decision, err := s.channels.accept(ctx, externalSKU, result.Quantity)
	if err != nil {
		return err
	}
	published := decision.published
	available := decision.availableBefore
	accepted := decision.accepted
	result.ChannelPublished = &published
	result.ChannelAvailableBefore = &available
	result.ChannelAccepted = &accepted
	result.AcceptedAt = time.Now().UTC().Format(time.RFC3339Nano)
	if !accepted {
		result.RefusalReason = decision.reason
		result.CoreStatus = "not_submitted"
	} else {
		started := time.Now()
		inboundResult, inboundErr := s.inbound.Receive(ctx, orders.SimulatorAdapter{}, raw)
		result.LatencyMS = time.Since(started).Milliseconds()
		result.CoreDecidedAt = time.Now().UTC().Format(time.RFC3339Nano)
		if inboundErr != nil {
			result.CoreStatus, result.CoreReason = classify(inboundErr)
		} else {
			result.CoreStatus = coreStatusOf(inboundResult.Status)
			result.CoreReason = inboundResult.Reason
			result.OrderID = inboundResult.OrderID
		}
		if result.CoreStatus != "confirmed" {
			result.OversellQuantity = result.Quantity
		}
	}
	if err := s.record(ctx, result); err != nil {
		return err
	}
	return nil
}

// record persists one decision to the streamed evidence, the counters and the experiment table.
// Both the channel workload and the direct Core sales go through it, so no order can be counted
// without also being written down.
func (s *state) record(ctx context.Context, result OrderResult) error {
	s.counters.add(result)
	if err := s.ev.orders.write(result); err != nil {
		return err
	}
	return s.channels.recordOrder(ctx, s.runID, result)
}

func coreStatusOf(inboundStatus string) string {
	switch inboundStatus {
	case "processed":
		return "confirmed"
	case "quarantined":
		return "quarantined"
	case "rejected":
		return "rejected"
	default:
		return inboundStatus
	}
}

// stepOnce runs exactly one polling cycle and folds the result into the channel model. The
// scenarios call this rather than Run so the sequence of poll/sale/poll is explicit in the code
// that measures it.
func (s *state) stepOnce(ctx context.Context) error {
	if _, err := s.poller.Step(ctx); err != nil {
		return err
	}
	s.pollSteps++
	if err := s.channels.observe(ctx, Variant41); err != nil {
		return err
	}
	return s.channels.observe(ctx, Variant42)
}

func (s *state) summarise(ctx context.Context, runErr error) (Summary, error) {
	counters := s.counters.snapshot()
	attempts, err := s.db.pollAttempts(ctx)
	if err != nil {
		return Summary{}, err
	}
	for _, attempt := range attempts {
		if err := s.ev.attempts.write(attempt); err != nil {
			return Summary{}, err
		}
	}
	summary := Summary{
		Scenario: s.cfg.Scenario, RunID: s.runID,
		StartedAt: s.startAt.UTC().Format(time.RFC3339Nano), FinishedAt: time.Now().UTC().Format(time.RFC3339Nano),
		DurationSeconds: time.Since(s.startAt).Seconds(),
		PollSteps:       s.pollSteps,
		ChannelOrders:   counters.channelOrders, CoreOrders: counters.coreOrders,
		AcceptedByChannel: counters.acceptedByChannel, RefusedByChannel: counters.refusedByChannel,
		CoreConfirmed: counters.coreConfirmed, CoreRejected: counters.coreRejected,
		CoreQuarantined: counters.coreQuarantined, CoreOther: counters.coreOther,
		Latency:   percentileSummary(counters.latencies),
		FinalCore: map[string]coreSnapshot{},
	}
	summary.Oversell = s.oversellStatus(counters)
	for _, variantID := range []string{Variant41, Variant42} {
		snap, err := s.db.coreSnapshot(ctx, variantID)
		if err != nil {
			return Summary{}, err
		}
		summary.FinalCore[variantID] = snap
		if snap.OnHand < 0 || snap.Reserved < 0 || snap.SafetyBuffer < 0 {
			summary.InvariantViolations = append(summary.InvariantViolations, fmt.Sprintf("variant %s has a negative balance", variantID))
		}
		if snap.Reserved > snap.OnHand || snap.SafetyBuffer > snap.OnHand-snap.Reserved {
			summary.InvariantViolations = append(summary.InvariantViolations, fmt.Sprintf("variant %s breaks on_hand >= reserved + safety_buffer", variantID))
		}
	}
	if runErr != nil {
		summary.InvariantViolations = append(summary.InvariantViolations, "run did not finish: "+runErr.Error())
	}
	return summary, nil
}

// oversellStatus is deliberately "not_measured" rather than zero when nothing exercised the
// path. A zero that means "we never looked" reads exactly like a zero that means "we looked and
// found none", and a report that conflates them is worse than one that admits the gap.
func (s *state) oversellStatus(counters counterTotals) oversellStatus {
	if s.cfg.Scenario != ScenarioStaleChannel && counters.acceptedByChannel == 0 {
		return oversellStatus{Status: "not_measured", Reason: "no order was accepted by a simulated channel in this scenario, so the channel could not oversell"}
	}
	if s.cfg.Scenario != ScenarioStaleChannel {
		return oversellStatus{Status: "not_measured", Reason: "oversell is only expected in the stale-channel scenario where the Core moves without telling the channel"}
	}
	return oversellStatus{
		Status: "measured",
		Reason: "channel accepted orders against a publication the Core had already invalidated",
		Orders: counters.oversellOrders, Units: counters.oversellUnits,
	}
}

func (s *state) manifest(ctx context.Context, cfg Config, configHash, inputHash string, outcome Outcome) map[string]any {
	return map[string]any{
		"run_id":             s.runID,
		"scenario":           cfg.Scenario,
		"status":             outcome.Status,
		"seed":               cfg.Seed,
		"mode":               cfg.Mode,
		"config_hash":        configHash,
		"input_hash":         inputHash,
		"generator_version":  orderload.GeneratorVersion,
		"commit":             commitSHA(),
		"go_version":         runtime.Version(),
		"postgres_version":   s.db.postgresVersion(ctx),
		"schema":             s.db.schema,
		"logical_start_at":   logicalStart().Format(time.RFC3339),
		"started_at":         outcome.Summary.StartedAt,
		"finished_at":        outcome.Summary.FinishedAt,
		"allocation_weights": cfg.Weights,
		"poll_interval_ms":   cfg.PollInterval.Milliseconds(),
		"simulated_only":     true,
	}
}

func commitSHA() string {
	root := repoRoot()
	cmd := exec.Command("git", "-C", root, "rev-parse", "HEAD")
	output, err := cmd.Output()
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(string(output))
}

func percentileSummary(values []float64) latencySummary {
	if len(values) == 0 {
		return latencySummary{}
	}
	sort.Float64s(values)
	at := func(q float64) float64 {
		index := int(q * float64(len(values)-1))
		return values[index]
	}
	return latencySummary{Count: len(values), P50MS: at(0.5), P95MS: at(0.95), MaxMS: values[len(values)-1]}
}

func withDefaults(cfg Config) Config {
	defaults := DefaultConfig()
	if cfg.Scenario == "" {
		cfg.Scenario = defaults.Scenario
	}
	if cfg.Mode == "" {
		cfg.Mode = defaults.Mode
	}
	if cfg.Rate == 0 {
		cfg.Rate = defaults.Rate
	}
	if cfg.BurstRate == 0 {
		cfg.BurstRate = defaults.BurstRate
	}
	if cfg.BurstDuration == 0 {
		cfg.BurstDuration = defaults.BurstDuration
	}
	if cfg.Duration == 0 {
		cfg.Duration = defaults.Duration
	}
	if cfg.MaxEvents == 0 {
		cfg.MaxEvents = defaults.MaxEvents
	}
	if cfg.PollInterval == 0 {
		cfg.PollInterval = defaults.PollInterval
	}
	if cfg.Output == "" {
		cfg.Output = defaults.Output
	}
	return cfg
}

func randomSuffix() string {
	var raw [4]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano()%1_000_000)
	}
	return hex.EncodeToString(raw[:])
}

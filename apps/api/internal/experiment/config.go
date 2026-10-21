// Package experiment is the one-command runner for the polling/allocation baseline.
//
// It is a research harness, not a product feature: it drives the real PostgreSQL schema, the
// real Poller, the real quota policy and the real inbound order path in an isolated schema,
// and it exports the raw rows those components produced. Nothing here talks to a marketplace
// or a sandbox credential; every channel it seeds is environment = 'simulated', which the
// Simulator adapter refuses to interpret any other way.
//
// The reason it exists as code rather than as a shell script is reproducibility: seed 42 must
// produce the same logical input on two different days, and "the same" has to be a hash a
// reviewer can recompute, not a claim in prose.
package experiment

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orderload"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
)

// The four identities the experiment owns. They are fixed so that two runs against two
// schemas describe the same shop: a manifest whose shop id changed between runs could not be
// compared with the previous one, which is most of what the manifest is for.
const (
	ShopID       = "10000000-0000-4000-8000-00000000e001"
	ChannelAID   = "30000000-0000-4000-8000-00000000e0a1"
	ChannelBID   = "30000000-0000-4000-8000-00000000e0b1"
	ChannelACode = "shop-a"
	ChannelBCode = "shop-b"

	Variant41 = "20000000-0000-4000-8000-000000000001"
	Variant42 = "20000000-0000-4000-8000-000000000002"
	SKU41     = "SHOE-001-BLK-41"
	SKU42     = "SHOE-001-BLK-42"

	externalA41 = "EXPERIMENT-A-41"
	externalB41 = "EXPERIMENT-B-41"
	externalA42 = "EXPERIMENT-A-42"
	externalB42 = "EXPERIMENT-B-42"
)

// logicalStart is the generator clock, not the wall clock. The orderload generator puts a
// timestamp in every payload, so anchoring it to time.Now() would make two runs of the same
// seed produce different input hashes for no reason a reviewer cares about. Anchoring it to a
// constant makes the hash a property of the parameters alone; the actual scheduling of sends
// still uses wall-clock offsets from the run's start.
func logicalStart() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }

// Scenario names. They map to the four experiments the task names plus the traffic workload.
const (
	ScenarioTraffic         = "traffic"
	ScenarioAToB            = "a-to-b"
	ScenarioContention      = "contention"
	ScenarioStaleChannel    = "stale-channel"
	ScenarioFailureRecovery = "failure-recovery"
)

var scenarios = map[string]bool{
	ScenarioTraffic: true, ScenarioAToB: true, ScenarioContention: true,
	ScenarioStaleChannel: true, ScenarioFailureRecovery: true,
}

// Config is the whole experiment. It contains no credentials on purpose: what gets written to
// config.json is this struct, so a password could only leak if it were a field here.
type Config struct {
	Scenario      string
	Seed          int64
	Mode          string
	Rate          float64
	BurstRate     float64
	BurstAfter    time.Duration
	BurstDuration time.Duration
	Duration      time.Duration
	MaxEvents     int
	PollInterval  time.Duration
	Weights       map[string]int64
	InitialOnHand int64
	SafetyBuffer  int64
	Output        string
	KeepSchema    bool
}

func DefaultConfig() Config {
	return Config{
		Scenario: ScenarioTraffic, Seed: 42, Mode: string(orderload.ModeNormal),
		Rate: 10, BurstRate: 50, BurstAfter: 4 * time.Second, BurstDuration: 2 * time.Second,
		Duration: 10 * time.Second, MaxEvents: 1000, PollInterval: 2 * time.Second,
		InitialOnHand: 100, SafetyBuffer: 0,
	}
}

func (c Config) Validate() error {
	if !scenarios[c.Scenario] {
		return fmt.Errorf("scenario must be one of traffic, a-to-b, contention, stale-channel, failure-recovery")
	}
	if c.Seed < 0 {
		return errors.New("seed must not be negative")
	}
	if c.Mode != string(orderload.ModeNormal) && c.Mode != string(orderload.ModeBurst) {
		return errors.New("mode must be normal or burst")
	}
	if c.Rate <= 0 || c.Rate > 1000 {
		return errors.New("rate must be greater than 0 and at most 1000 events per second")
	}
	if c.Duration <= 0 || c.Duration > time.Hour {
		return errors.New("duration must be greater than 0 and at most 1h")
	}
	if c.MaxEvents <= 0 || c.MaxEvents > 100000 {
		return errors.New("max-events must be between 1 and 100000")
	}
	if c.PollInterval <= 0 || c.PollInterval > time.Minute {
		return errors.New("poll-interval must be greater than 0 and at most 1m")
	}
	if c.InitialOnHand < 0 || c.InitialOnHand > 1_000_000 {
		return errors.New("on-hand must be between 0 and 1000000")
	}
	if c.SafetyBuffer < 0 || c.SafetyBuffer > c.InitialOnHand {
		return errors.New("safety-buffer must be between 0 and on-hand")
	}
	if c.Mode == string(orderload.ModeBurst) {
		if c.BurstRate <= 0 || c.BurstRate > 5000 {
			return errors.New("burst-rate must be greater than 0 and at most 5000")
		}
		if c.BurstAfter < 0 || c.BurstAfter >= c.Duration {
			return errors.New("burst-after must be inside the total duration")
		}
		if c.BurstDuration <= 0 || c.BurstAfter+c.BurstDuration > c.Duration {
			return errors.New("burst-duration must fit inside the total duration")
		}
	}
	if _, err := syncing.NewQuotaPolicy(c.Weights); err != nil {
		return fmt.Errorf("allocation weights: %w", err)
	}
	return nil
}

// ParseWeights reads the same channel=weight syntax the server accepts in
// INVENTORY_ALLOCATION_WEIGHTS, so a value copied out of a deployment config is valid here.
func ParseWeights(raw string) (map[string]int64, error) {
	weights := map[string]int64{}
	for _, entry := range strings.Split(raw, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		channel, value, ok := strings.Cut(entry, "=")
		channel = strings.TrimSpace(channel)
		if !ok || channel == "" {
			return nil, fmt.Errorf("allocation weight %q must look like channel=weight", entry)
		}
		weight, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		if err != nil || weight <= 0 {
			return nil, fmt.Errorf("allocation weight %q must be a positive integer", entry)
		}
		if _, duplicate := weights[channel]; duplicate {
			return nil, fmt.Errorf("allocation weight %q repeats channel %q", entry, channel)
		}
		weights[channel] = weight
	}
	return weights, nil
}

// hashConfig is what config_hash covers. Output, KeepSchema and the run id are excluded: they
// describe where evidence was written, not what was measured, and two runs that differ only
// in those fields are the same experiment.
type hashConfig struct {
	Scenario       string           `json:"scenario"`
	Seed           int64            `json:"seed"`
	Mode           string           `json:"mode"`
	Rate           float64          `json:"rate"`
	BurstRate      float64          `json:"burst_rate,omitempty"`
	BurstAfterMS   int64            `json:"burst_after_ms,omitempty"`
	BurstDurMS     int64            `json:"burst_duration_ms,omitempty"`
	DurationMS     int64            `json:"duration_ms"`
	MaxEvents      int              `json:"max_events"`
	PollIntervalMS int64            `json:"poll_interval_ms"`
	Weights        map[string]int64 `json:"allocation_weights,omitempty"`
	InitialOnHand  int64            `json:"initial_on_hand"`
	SafetyBuffer   int64            `json:"safety_buffer"`
	ShopID         string           `json:"shop_id"`
	ChannelAID     string           `json:"channel_a_id"`
	ChannelBID     string           `json:"channel_b_id"`
	LogicalStart   string           `json:"logical_start_at"`
}

func (c Config) ConfigHash() (string, error) {
	hashed := hashConfig{
		Scenario: c.Scenario, Seed: c.Seed, Mode: c.Mode, Rate: c.Rate,
		DurationMS: c.Duration.Milliseconds(), MaxEvents: c.MaxEvents,
		PollIntervalMS: c.PollInterval.Milliseconds(), Weights: c.Weights,
		InitialOnHand: c.InitialOnHand, SafetyBuffer: c.SafetyBuffer,
		ShopID: ShopID, ChannelAID: ChannelAID, ChannelBID: ChannelBID,
		LogicalStart: logicalStart().Format(time.RFC3339),
	}
	if c.Mode == string(orderload.ModeBurst) {
		hashed.BurstRate = c.BurstRate
		hashed.BurstAfterMS = c.BurstAfter.Milliseconds()
		hashed.BurstDurMS = c.BurstDuration.Milliseconds()
	}
	data, err := json.Marshal(hashed)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:]), nil
}

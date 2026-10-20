package orderload

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
)

const GeneratorVersion = "orderload/v1"

type Mode string

const (
	ModeNormal Mode = "normal"
	ModeBurst  Mode = "burst"
)

type CatalogItem struct {
	ExternalListingID string `json:"external_listing_id"`
	ExternalVariantID string `json:"external_variant_id,omitempty"`
}

type Config struct {
	Mode          Mode          `json:"mode"`
	Seed          int64         `json:"seed"`
	Rate          float64       `json:"rate"`
	BurstRate     float64       `json:"burst_rate,omitempty"`
	BurstAfter    time.Duration `json:"burst_after,omitempty"`
	BurstDuration time.Duration `json:"burst_duration,omitempty"`
	Duration      time.Duration `json:"duration"`
	MaxEvents     int           `json:"max_events"`
	Concurrency   int           `json:"concurrency"`
	StartAt       time.Time     `json:"start_at"`
	ShopID        string        `json:"shop_id"`
	ChannelID     string        `json:"channel_id"`
	Catalog       []CatalogItem `json:"catalog"`
}

type Event struct {
	Sequence          int                        `json:"sequence"`
	ScheduledOffsetMS int64                      `json:"scheduled_offset_ms"`
	Payload           orders.CanonicalOrderEvent `json:"payload"`
}

type InputRecord struct {
	RunID             string                     `json:"run_id,omitempty"`
	Seed              int64                      `json:"seed"`
	Sequence          int                        `json:"sequence"`
	ScheduledOffsetMS int64                      `json:"scheduled_offset_ms"`
	GeneratorVersion  string                     `json:"generator_version"`
	Payload           orders.CanonicalOrderEvent `json:"payload"`
}

type ResultRecord struct {
	RunID            string `json:"run_id,omitempty"`
	Sequence         int    `json:"sequence"`
	SentAt           string `json:"sent_at,omitempty"`
	ReceivedAt       string `json:"received_at,omitempty"`
	HTTPStatus       int    `json:"http_status,omitempty"`
	ProcessingStatus string `json:"processing_status"`
	LatencyMS        int64  `json:"latency_ms,omitempty"`
	EventRecordID    string `json:"event_record_id,omitempty"`
	OrderID          string `json:"order_id,omitempty"`
	ErrorCode        string `json:"error_code,omitempty"`
}

func (c Config) Validate() error {
	if c.Mode != ModeNormal && c.Mode != ModeBurst {
		return errors.New("mode must be normal or burst")
	}
	if c.Rate <= 0 || c.Rate > 1000 {
		return errors.New("rate must be greater than 0 and at most 1000 events/second")
	}
	if c.Duration <= 0 || c.Duration > time.Hour {
		return errors.New("duration must be greater than 0 and at most 1h")
	}
	if c.MaxEvents <= 0 || c.MaxEvents > 100000 {
		return errors.New("max_events must be between 1 and 100000")
	}
	if c.Concurrency <= 0 || c.Concurrency > 100 {
		return errors.New("concurrency must be between 1 and 100")
	}
	if c.StartAt.IsZero() {
		return errors.New("start_at is required for reproducible timestamps")
	}
	if c.ShopID == "" || c.ChannelID == "" {
		return errors.New("shop_id and channel_id are required")
	}
	if len(c.Catalog) == 0 || len(c.Catalog) > 1000 {
		return errors.New("catalog must contain between 1 and 1000 listings")
	}
	seen := make(map[string]struct{}, len(c.Catalog))
	for _, item := range c.Catalog {
		if item.ExternalListingID == "" && item.ExternalVariantID == "" {
			return errors.New("every catalog item needs a listing or variant identifier")
		}
		key := item.ExternalListingID + "\x00" + item.ExternalVariantID
		if _, ok := seen[key]; ok {
			return fmt.Errorf("catalog contains duplicate item %q", key)
		}
		seen[key] = struct{}{}
	}
	if c.Mode == ModeBurst {
		if c.BurstRate <= 0 || c.BurstRate > 5000 {
			return errors.New("burst_rate must be greater than 0 and at most 5000 events/second")
		}
		if c.BurstAfter < 0 || c.BurstAfter >= c.Duration {
			return errors.New("burst_after must be inside the total duration")
		}
		if c.BurstDuration <= 0 || c.BurstAfter+c.BurstDuration > c.Duration {
			return errors.New("burst_duration must fit inside the total duration")
		}
	}
	return nil
}

func Generate(c Config) ([]Event, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	start := c.StartAt.UTC()
	rng := rand.New(rand.NewSource(c.Seed))
	prefix := eventPrefix(c.Seed)
	events := make([]Event, 0, min(c.MaxEvents, int(c.Duration.Seconds()*c.Rate)+1))
	for offset, sequence := time.Duration(0), 0; offset < c.Duration && sequence < c.MaxEvents; sequence++ {
		item := c.Catalog[rng.Intn(len(c.Catalog))]
		quantity := int64(1 + rng.Intn(2))
		eventID := fmt.Sprintf("%s-E-%06d", prefix, sequence)
		orderID := fmt.Sprintf("%s-O-%06d", prefix, sequence)
		events = append(events, Event{
			Sequence:          sequence,
			ScheduledOffsetMS: offset.Milliseconds(),
			Payload: orders.CanonicalOrderEvent{
				ShopID: shopID(c.ShopID), ChannelID: shopID(c.ChannelID),
				ExternalOrderID: orderID, EventID: eventID, EventType: orders.InboundCreated,
				ExternalStatus: "placed", EventTimestamp: start.Add(offset), Currency: "VND",
				Lines: []orders.CanonicalOrderLine{{ExternalListingID: item.ExternalListingID, ExternalVariantID: item.ExternalVariantID, Quantity: quantity}},
			},
		})
		rate := c.Rate
		if c.Mode == ModeBurst && offset >= c.BurstAfter && offset < c.BurstAfter+c.BurstDuration {
			rate = c.BurstRate
		}
		step := time.Duration(float64(time.Second) / rate)
		if step < time.Millisecond {
			step = time.Millisecond
		}
		offset += step
	}
	return events, nil
}

func eventPrefix(seed int64) string {
	digest := sha256.Sum256([]byte(fmt.Sprintf("%s:%d", GeneratorVersion, seed)))
	return strings.ToUpper(hex.EncodeToString(digest[:4]))
}

func shopID(value string) string { return value }

func ToInputRecords(runID string, seed int64, events []Event) []InputRecord {
	records := make([]InputRecord, len(events))
	for i, event := range events {
		records[i] = InputRecord{RunID: runID, Seed: seed, Sequence: event.Sequence, ScheduledOffsetMS: event.ScheduledOffsetMS, GeneratorVersion: GeneratorVersion, Payload: event.Payload}
	}
	return records
}

func InputHash(records []InputRecord) (string, error) {
	var b strings.Builder
	for _, record := range records {
		// Run IDs are persistence metadata. Excluding them keeps the hash comparable between
		// two runs while the downloaded JSONL can still identify its owning run.
		hashRecord := record
		hashRecord.RunID = ""
		data, err := json.Marshal(hashRecord)
		if err != nil {
			return "", err
		}
		b.Write(data)
		b.WriteByte('\n')
	}
	digest := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(digest[:]), nil
}

func ConfigHash(c Config) (string, error) {
	data, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:]), nil
}

func WriteJSONL(path string, records any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o640)
	if err != nil {
		return err
	}
	defer file.Close()
	encoder := json.NewEncoder(file)
	switch values := records.(type) {
	case []InputRecord:
		for _, value := range values {
			if err := encoder.Encode(value); err != nil {
				return err
			}
		}
	case []ResultRecord:
		for _, value := range values {
			if err := encoder.Encode(value); err != nil {
				return err
			}
		}
	default:
		return errors.New("unsupported JSONL record type")
	}
	return file.Sync()
}

func ReadInput(path string) ([]InputRecord, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var records []InputRecord
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var record InputRecord
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			return nil, err
		}
		if record.GeneratorVersion != GeneratorVersion || record.Payload.EventID == "" {
			return nil, errors.New("input file has an unsupported generator version or missing event id")
		}
		records = append(records, record)
	}
	if len(records) == 0 {
		return nil, errors.New("input file contains no events")
	}
	return records, nil
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

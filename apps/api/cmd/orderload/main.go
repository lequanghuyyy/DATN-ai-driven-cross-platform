package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orderload"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
)

type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }
func (s *stringList) Set(value string) error {
	if strings.TrimSpace(value) == "" {
		return errors.New("listing cannot be empty")
	}
	*s = append(*s, value)
	return nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "orderload:", err)
		os.Exit(1)
	}
}

func run() error {
	var listings stringList
	mode := flag.String("mode", "normal", "Workload mode: normal or burst")
	seed := flag.Int64("seed", 12345, "Deterministic generator seed")
	rate := flag.Float64("rate", 10, "Baseline events per second")
	burstRate := flag.Float64("burst-rate", 100, "Burst events per second")
	burstAfter := flag.Duration("burst-after", 20*time.Second, "Offset before burst starts")
	burstDuration := flag.Duration("burst-duration", 10*time.Second, "Duration of the burst")
	duration := flag.Duration("duration", 60*time.Second, "Total workload duration")
	maxEvents := flag.Int("max-events", 100000, "Maximum generated events")
	concurrency := flag.Int("concurrency", 8, "Maximum in-flight requests")
	startAt := flag.String("start-at", "1970-01-01T00:00:00Z", "Logical event timestamp origin in RFC3339")
	shopID := flag.String("shop-id", "", "Simulated shop UUID")
	channelID := flag.String("channel-id", "", "Simulated channel UUID")
	catalogPath := flag.String("catalog", "", "JSON file containing catalog items")
	baseURL := flag.String("base-url", "http://127.0.0.1:8080", "Local simulator API base URL; non-loopback URLs are refused")
	token := flag.String("token", os.Getenv("ORDERLOAD_TOKEN"), "Bearer token; never written to output")
	output := flag.String("output", "evidence/load-runs/orderload-input.jsonl", "Raw input JSONL output path")
	replay := flag.String("replay", "", "Replay a previously generated input JSONL file")
	dryRun := flag.Bool("dry-run", false, "Generate and write input without sending requests")
	flag.Var(&listings, "listing", "Allowed external listing ID; repeat for multiple listings")
	flag.Parse()

	if *replay != "" && *dryRun {
		return errors.New("--replay and --dry-run cannot be combined")
	}
	parsedStart, err := time.Parse(time.RFC3339Nano, *startAt)
	if err != nil {
		return fmt.Errorf("--start-at: %w", err)
	}
	var events []orderload.Event
	var config orderload.Config
	var records []orderload.InputRecord
	if *replay != "" {
		records, err = orderload.ReadInput(*replay)
		if err != nil {
			return err
		}
		if len(records) == 0 {
			return errors.New("--replay input contains no events")
		}
		events = make([]orderload.Event, len(records))
		for i, record := range records {
			events[i] = orderload.Event{Sequence: record.Sequence, ScheduledOffsetMS: record.ScheduledOffsetMS, Payload: record.Payload}
		}
		config = orderload.Config{Mode: orderload.ModeNormal, Seed: records[0].Seed, Rate: 1, Duration: time.Second, MaxEvents: len(events), Concurrency: *concurrency, StartAt: parsedStart, ShopID: records[0].Payload.ShopID, ChannelID: records[0].Payload.ChannelID, Catalog: []orderload.CatalogItem{{ExternalListingID: records[0].Payload.Lines[0].ExternalListingID, ExternalVariantID: records[0].Payload.Lines[0].ExternalVariantID}}}
	} else {
		catalog, catalogErr := readCatalog(*catalogPath, listings)
		if catalogErr != nil {
			return catalogErr
		}
		selectedMode := orderload.Mode(*mode)
		config = orderload.Config{Mode: selectedMode, Seed: *seed, Rate: *rate, BurstRate: *burstRate, BurstAfter: *burstAfter, BurstDuration: *burstDuration, Duration: *duration, MaxEvents: *maxEvents, Concurrency: *concurrency, StartAt: parsedStart, ShopID: *shopID, ChannelID: *channelID, Catalog: catalog}
		events, err = orderload.Generate(config)
		if err != nil {
			return err
		}
		records = orderload.ToInputRecords("", config.Seed, events)
	}
	inputHash, err := orderload.InputHash(records)
	if err != nil {
		return err
	}
	configHash, err := orderload.ConfigHash(config)
	if err != nil {
		return err
	}
	inputPath := *output
	if err := os.MkdirAll(filepath.Dir(inputPath), 0o750); err != nil {
		return err
	}
	if err := orderload.WriteJSONL(inputPath, records); err != nil {
		return err
	}
	configBytes, _ := json.MarshalIndent(config, "", "  ")
	if err := os.WriteFile(filepath.Join(filepath.Dir(inputPath), "config.json"), append(configBytes, '\n'), 0o640); err != nil {
		return err
	}

	resultRecords := make([]orderload.ResultRecord, 0, len(events))
	runSummary := orderload.RunResult{}
	if !*dryRun {
		if err := validateLocalURL(*baseURL); err != nil {
			return err
		}
		if strings.TrimSpace(*token) == "" {
			return errors.New("--token or ORDERLOAD_TOKEN is required unless --dry-run is used")
		}
		client := &http.Client{Timeout: 10 * time.Second}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		runSummary = orderload.Execute(ctx, time.Now().UTC(), config.Concurrency, events, func(sendCtx context.Context, event orderload.Event) orderload.Response {
			return sendEvent(sendCtx, client, *baseURL, *token, event)
		}, func(record orderload.ResultRecord) { resultRecords = append(resultRecords, record) })
	} else {
		runSummary.Results = resultRecords
	}
	sort.Slice(resultRecords, func(i, j int) bool { return resultRecords[i].Sequence < resultRecords[j].Sequence })
	resultsPath := strings.TrimSuffix(inputPath, filepath.Ext(inputPath)) + ".results.jsonl"
	if err := orderload.WriteJSONL(resultsPath, resultRecords); err != nil {
		return err
	}
	summary := map[string]any{"planned_events": len(events), "sent_events": runSummary.Sent, "processed_events": runSummary.Processed, "quarantined_events": runSummary.Quarantined, "failed_events": runSummary.Failed, "cancelled_events": runSummary.Cancelled, "input_hash": inputHash, "config_hash": configHash, "generator_version": orderload.GeneratorVersion, "dry_run": *dryRun}
	summaryBytes, _ := json.MarshalIndent(summary, "", "  ")
	if err := os.WriteFile(filepath.Join(filepath.Dir(inputPath), "summary.json"), append(summaryBytes, '\n'), 0o640); err != nil {
		return err
	}
	manifest := map[string]any{"input_hash": inputHash, "config_hash": configHash, "generator_version": orderload.GeneratorVersion, "event_count": len(events), "simulator_only": true, "access_token_written": false, "created_at": time.Now().UTC().Format(time.RFC3339Nano)}
	manifestBytes, _ := json.MarshalIndent(manifest, "", "  ")
	return os.WriteFile(filepath.Join(filepath.Dir(inputPath), "manifest.json"), append(manifestBytes, '\n'), 0o640)
}

func readCatalog(path string, listings []string) ([]orderload.CatalogItem, error) {
	if path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var catalog []orderload.CatalogItem
		if err := json.Unmarshal(data, &catalog); err != nil {
			return nil, err
		}
		return catalog, nil
	}
	if len(listings) == 0 {
		return nil, errors.New("--catalog or at least one --listing is required")
	}
	catalog := make([]orderload.CatalogItem, len(listings))
	for i, listing := range listings {
		catalog[i] = orderload.CatalogItem{ExternalListingID: listing}
	}
	return catalog, nil
}

func validateLocalURL(raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "http" || parsed.User != nil {
		return errors.New("--base-url must be an unauthenticated HTTP loopback URL")
	}
	host := strings.ToLower(parsed.Hostname())
	if host != "127.0.0.1" && host != "localhost" && host != "::1" {
		return errors.New("--base-url must target localhost, 127.0.0.1 or ::1")
	}
	return nil
}

func sendEvent(ctx context.Context, client *http.Client, baseURL, token string, event orderload.Event) orderload.Response {
	payload, err := json.Marshal(event.Payload)
	if err != nil {
		return orderload.Response{ProcessingStatus: "failed", ErrorCode: "PAYLOAD_ENCODING"}
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(baseURL, "/")+"/api/v1/channels/simulator/orders", bytes.NewReader(payload))
	if err != nil {
		return orderload.Response{ProcessingStatus: "failed", ErrorCode: "REQUEST_BUILD"}
	}
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Content-Type", "application/json")
	response, err := client.Do(request)
	if err != nil {
		return orderload.Response{ProcessingStatus: "failed", ErrorCode: "TRANSPORT"}
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(response.Body, 64<<10))
	if response.StatusCode != http.StatusOK && response.StatusCode != http.StatusAccepted {
		return orderload.Response{HTTPStatus: response.StatusCode, ProcessingStatus: "failed", ErrorCode: fmt.Sprintf("HTTP_%d", response.StatusCode)}
	}
	var result orders.InboundResult
	if err := json.Unmarshal(body, &result); err != nil {
		return orderload.Response{HTTPStatus: response.StatusCode, ProcessingStatus: "failed", ErrorCode: "RESPONSE_ENCODING"}
	}
	status := "processed"
	if response.StatusCode == http.StatusAccepted {
		status = "quarantined"
	}
	return orderload.Response{HTTPStatus: response.StatusCode, ProcessingStatus: status, EventRecordID: result.EventRecordID, OrderID: result.OrderID}
}

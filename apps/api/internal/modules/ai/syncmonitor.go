package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

// The Sync Health Monitor (apps/ai/sync_health) scores 60-second windows of one channel's delivery log with
// ten features. This file builds those features from sync_jobs / sync_job_attempts / reconciliation_attempts,
// sends them to the Python service, and reports the result. It only READS: an alarm is information for a
// person, never a trigger that retries, pauses or rewrites anything.

const (
	syncWindow         = 60 * time.Second
	syncRoll           = 5               // rates and latency cover the last five windows, as in training
	syncCycle          = 5 * time.Second // the push cycle of the training log: the staleness of a channel with nothing waiting
	syncMaxSeconds     = 3600.0
	syncMaxStreak      = 1000.0
	syncDefaultMinutes = 30
	syncMaxMinutes     = 240
)

// SyncFeatures is one window's feature vector. Field names are the Python contract (sync-health-features/v1).
type SyncFeatures struct {
	FailRate     float64  `json:"fail_rate"`
	SkipRate     float64  `json:"skip_rate"`
	RetryShare   float64  `json:"retry_share"`
	LatMeanMs    *float64 `json:"lat_mean_ms"`
	LatP95Ms     *float64 `json:"lat_p95_ms"`
	MismatchRate float64  `json:"mismatch_rate"`
	StalenessS   float64  `json:"staleness_s"`
	QueueAgeS    float64  `json:"queue_age_s"`
	FailStreak   float64  `json:"fail_streak"`
	PendingDepth float64  `json:"pending_depth"`
}

// SyncWindow is a feature window and whether anything happened in it.
type SyncWindow struct {
	End      time.Time
	Features SyncFeatures
	// Active is false for a window with no finished attempts and nothing waiting. The model was trained on
	// continuous traffic, so an empty window would read as "stale" and raise a false alarm; it is counted and
	// left out of scoring instead.
	Active bool
}

type attemptRow struct {
	No         int
	Status     string
	FinishedAt time.Time
	LatencyMs  *int64
}

type jobRow struct {
	QueuedAt   time.Time
	StartedAt  *time.Time
	FinishedAt *time.Time
}

type reconRow struct {
	Status     string
	FinishedAt time.Time
}

var mismatchStatuses = map[string]bool{
	"channel_drift": true, "behind_core": true, "stale_snapshot": true, "delivery_failed": true, "invalid_mapping": true, "channel_unavailable": true,
}

// BuildSyncWindows computes `count` consecutive windows ending at lastEnd (the last one is (lastEnd-60s, lastEnd]).
// The features follow apps/ai/sync_health/simulate.py, which the model learned from: rates, latency and the failure
// streak cover the last syncRoll windows, while staleness, queue age and depth describe the window's end. Attempts
// must be sorted by FinishedAt; attempts and jobs must reach back at least an hour before the first window.
func BuildSyncWindows(attempts []attemptRow, jobs []jobRow, recon []reconRow, lastEnd time.Time, count int) []SyncWindow {
	jobs = append([]jobRow(nil), jobs...)
	sort.Slice(jobs, func(i, j int) bool { return jobs[i].QueuedAt.After(jobs[j].QueuedAt) })
	windows := make([]SyncWindow, 0, count)
	for k := 0; k < count; k++ {
		end := lastEnd.Add(-time.Duration(count-1-k) * syncWindow)
		start, rollStart := end.Add(-syncWindow), end.Add(-syncRoll*syncWindow)
		f := SyncFeatures{}
		var finished, fails, skips, retries int
		var latencies []float64
		var streak float64
		var lastSuccess time.Time
		active := false
		for _, a := range attempts {
			if a.FinishedAt.After(end) {
				break
			}
			failed := a.Status == "failed" || a.Status == "dead"
			switch {
			case failed:
				streak++
			case a.Status == "succeeded":
				streak, lastSuccess = 0, a.FinishedAt
			}
			if !a.FinishedAt.After(rollStart) {
				continue
			}
			finished++
			active = active || a.FinishedAt.After(start)
			switch {
			case failed:
				fails++
				f.FailStreak = math.Max(f.FailStreak, math.Min(streak, syncMaxStreak))
			case a.Status == "superseded":
				skips++
			case a.Status == "succeeded" && a.LatencyMs != nil:
				latencies = append(latencies, float64(*a.LatencyMs))
			}
			if a.No > 1 {
				retries++
			}
		}
		if n := float64(finished); n > 0 {
			f.FailRate, f.SkipRate, f.RetryShare = float64(fails)/math.Max(n-float64(skips), 1), float64(skips)/n, float64(retries)/n
		}
		if len(latencies) > 0 {
			mean, p95 := meanOf(latencies), percentile95(latencies)
			f.LatMeanMs, f.LatP95Ms = &mean, &p95
		}
		var checks, mismatches int
		for _, r := range recon {
			if r.FinishedAt.After(rollStart) && !r.FinishedAt.After(end) {
				checks++
				if mismatchStatuses[r.Status] {
					mismatches++
				}
			}
		}
		if checks > 0 {
			f.MismatchRate = float64(mismatches) / float64(checks)
		}
		var oldest, busySince time.Time // the oldest job not started yet; the start of the unbroken stretch with work waiting
		for _, j := range jobs {        // newest first
			if j.QueuedAt.After(end) {
				continue
			}
			if j.FinishedAt == nil || j.FinishedAt.After(end) {
				f.PendingDepth++
				busySince = j.QueuedAt
				if j.StartedAt == nil || j.StartedAt.After(end) {
					oldest = j.QueuedAt
				}
			}
		}
		if !oldest.IsZero() {
			f.QueueAgeS = math.Min(end.Sub(oldest).Seconds(), syncMaxSeconds)
		}
		f.StalenessS = syncCycle.Seconds()
		if f.PendingDepth > 0 {
			for _, j := range jobs {
				if j.QueuedAt.Before(busySince) && (j.FinishedAt == nil || !j.FinishedAt.Before(busySince)) {
					busySince = j.QueuedAt
				}
			}
			progress := busySince
			if lastSuccess.After(progress) {
				progress = lastSuccess
			}
			f.StalenessS = math.Min(end.Sub(progress).Seconds(), syncMaxSeconds)
		}
		windows = append(windows, SyncWindow{End: end, Features: f, Active: active || f.PendingDepth > 0})
	}
	return windows
}

func meanOf(values []float64) float64 {
	var sum float64
	for _, v := range values {
		sum += v
	}
	return sum / float64(len(values))
}

// percentile95 interpolates between the two nearest values, like numpy.percentile in the training code.
func percentile95(values []float64) float64 {
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	at := 0.95 * float64(len(sorted)-1)
	low := int(at)
	if low+1 >= len(sorted) {
		return sorted[low]
	}
	return sorted[low] + (at-float64(low))*(sorted[low+1]-sorted[low])
}

// SyncMonitor calls the Python scoring service.
type SyncMonitor struct {
	BaseURL string
	Client  *http.Client
}

// NewSyncMonitorFromEnv returns nil unless AI_SYNC_HEALTH_URL is set.
func NewSyncMonitorFromEnv() *SyncMonitor {
	base := strings.TrimSpace(os.Getenv("AI_SYNC_HEALTH_URL"))
	if base == "" {
		return nil
	}
	return &SyncMonitor{BaseURL: strings.TrimRight(base, "/"), Client: &http.Client{Timeout: 15 * time.Second}}
}

// Explanation names a feature that pushed a window over the threshold.
type Explanation struct {
	Feature       string   `json:"feature"`
	Value         *float64 `json:"value,omitempty"`
	RobustZ       *float64 `json:"robust_z,omitempty"`
	RuleThreshold *float64 `json:"rule_threshold,omitempty"`
}

// WindowScore is the monitor's verdict on one window.
type WindowScore struct {
	End           time.Time     `json:"end"`
	Score         float64       `json:"score"`
	OverThreshold bool          `json:"over_threshold"`
	Alarm         bool          `json:"alarm"`
	Explanation   []Explanation `json:"explanation"`
}

type scoreResponse struct {
	Model                 string  `json:"model"`
	Version               string  `json:"version"`
	Threshold             float64 `json:"threshold"`
	SimulatedTrainingData bool    `json:"simulated_training_data"`
	ScoresAreProbability  bool    `json:"scores_are_probabilities"`
	Results               []struct {
		Score         float64       `json:"score"`
		OverThreshold bool          `json:"over_threshold"`
		Alarm         bool          `json:"alarm"`
		Explanation   []Explanation `json:"explanation"`
	} `json:"results"`
}

// Score sends consecutive active windows of ONE channel and returns one verdict per window, in order.
func (m *SyncMonitor) Score(ctx context.Context, channel string, windows []SyncWindow) (scoreResponse, error) {
	if m == nil || m.BaseURL == "" {
		return scoreResponse{}, ErrProviderUnavailable
	}
	features := make([]SyncFeatures, len(windows))
	for i, w := range windows {
		features[i] = w.Features
	}
	body, err := json.Marshal(map[string]any{"channel": channel, "windows": features})
	if err != nil {
		return scoreResponse{}, fmt.Errorf("%w: %v", ErrInvalidResponse, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.BaseURL+"/score", bytes.NewReader(body))
	if err != nil {
		return scoreResponse{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	client := m.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return scoreResponse{}, fmt.Errorf("%w: %v", ErrProviderFailed, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return scoreResponse{}, fmt.Errorf("%w: %v", ErrProviderFailed, err)
	}
	if resp.StatusCode != http.StatusOK {
		return scoreResponse{}, fmt.Errorf("%w: sync health service returned HTTP %d", ErrProviderFailed, resp.StatusCode)
	}
	var parsed scoreResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return scoreResponse{}, fmt.Errorf("%w: %v", ErrInvalidResponse, err)
	}
	if len(parsed.Results) != len(windows) || parsed.Model == "" {
		return scoreResponse{}, fmt.Errorf("%w: %d results for %d windows", ErrInvalidResponse, len(parsed.Results), len(windows))
	}
	for _, r := range parsed.Results {
		if math.IsNaN(r.Score) || math.IsInf(r.Score, 0) {
			return scoreResponse{}, fmt.Errorf("%w: non-finite score", ErrInvalidResponse)
		}
	}
	return parsed, nil
}

// ChannelHealth is the monitor's reading of one channel.
type ChannelHealth struct {
	Code          string `json:"code"`
	Name          string `json:"name"`
	Type          string `json:"type"`
	Environment   string `json:"environment"`
	Status        string `json:"status"` // alarm | watch | ok | idle
	ActiveWindows int    `json:"active_windows"`
	IdleWindows   int    `json:"idle_windows"`
	// PeakScore is the highest score in the period (0 when nothing was scored).
	PeakScore float64       `json:"peak_score"`
	Latest    *WindowScore  `json:"latest,omitempty"`
	Series    []WindowScore `json:"series"`
	// The fields below are filled by the channel_profile monitor: the recent window, the channel's own 7-day
	// baseline, and the rule that fired. The Isolation Forest monitor leaves them empty.
	Reasons  []string        `json:"reasons,omitempty"`
	Profile  *ChannelProfile `json:"profile,omitempty"`
	Baseline *ChannelProfile `json:"baseline,omitempty"`
}

// SyncHealthReport is the whole answer. Ready is false when no monitor is configured; nothing is invented.
type SyncHealthReport struct {
	Ready  bool   `json:"ready"`
	Reason string `json:"reason,omitempty"`
	// Method is the monitor the seller selected (iforest or channel_profile).
	Method        string          `json:"method"`
	GeneratedAt   time.Time       `json:"generated_at"`
	Minutes       int             `json:"minutes"`
	WindowSeconds int             `json:"window_seconds"`
	Model         string          `json:"model,omitempty"`
	Version       string          `json:"version,omitempty"`
	Threshold     float64         `json:"threshold,omitempty"`
	Simulated     bool            `json:"simulated_training_data"`
	Channels      []ChannelHealth `json:"channels"`
}

// WithSyncMonitor attaches the scoring service.
func (s *Service) WithSyncMonitor(monitor *SyncMonitor) *Service {
	s.monitor = monitor
	return s
}

// SyncHealth reads each channel's recent delivery log and asks the monitor to score it. channelCode filters to one channel.
func (s *Service) SyncHealth(ctx context.Context, minutes int, channelCode string) (SyncHealthReport, error) {
	if s == nil || s.repo == nil || dbgen.Missing(s.repo.db) {
		return SyncHealthReport{}, ErrInconsistent
	}
	if minutes == 0 {
		minutes = syncDefaultMinutes
	}
	if minutes < 5 || minutes > syncMaxMinutes {
		return SyncHealthReport{}, ErrValidation
	}
	now := s.now().UTC()
	report := SyncHealthReport{GeneratedAt: now, Minutes: minutes, WindowSeconds: int(syncWindow.Seconds()), Channels: []ChannelHealth{}}
	option, _ := s.selection(ctx, FeatureSyncMonitor)
	report.Method = option
	if option == MonitorChannelProfile {
		return s.channelProfileReport(ctx, report, minutes, channelCode)
	}
	if s.monitor == nil {
		report.Reason = "no_sync_monitor_configured"
		return report, nil
	}
	channels, err := s.repo.queries.SyncHealthChannels(ctx)
	if err != nil {
		return report, err
	}
	lastEnd := now.Truncate(syncWindow)
	since := lastEnd.Add(-time.Duration(minutes) * syncWindow).Add(-time.Hour)
	for _, channel := range channels {
		if channelCode != "" && channel.Code != channelCode {
			continue
		}
		var id pgtype.UUID
		if err := id.Scan(channel.ID); err != nil {
			return report, err
		}
		tsSince, tsUntil := pgtype.Timestamptz{Time: since, Valid: true}, pgtype.Timestamptz{Time: lastEnd, Valid: true}
		attemptRows, err := s.repo.queries.SyncHealthAttempts(ctx, dbgen.SyncHealthAttemptsParams{ChannelID: id, Since: tsSince, Until: tsUntil})
		if err != nil {
			return report, err
		}
		jobRows, err := s.repo.queries.SyncHealthJobs(ctx, dbgen.SyncHealthJobsParams{ChannelID: id, Since: tsSince, Until: tsUntil})
		if err != nil {
			return report, err
		}
		reconRows, err := s.repo.queries.SyncHealthReconciliation(ctx, dbgen.SyncHealthReconciliationParams{ChannelID: id, Since: tsSince, Until: tsUntil})
		if err != nil {
			return report, err
		}
		attempts := make([]attemptRow, 0, len(attemptRows))
		for _, r := range attemptRows {
			row := attemptRow{No: int(r.AttemptNo), Status: r.Status, FinishedAt: r.FinishedAt.Time}
			if r.LatencyMs >= 0 {
				latency := r.LatencyMs
				row.LatencyMs = &latency
			}
			attempts = append(attempts, row)
		}
		jobs := make([]jobRow, 0, len(jobRows))
		for _, r := range jobRows {
			row := jobRow{QueuedAt: r.QueuedAt.Time}
			if r.StartedAt.Valid {
				t := r.StartedAt.Time
				row.StartedAt = &t
			}
			if r.FinishedAt.Valid {
				t := r.FinishedAt.Time
				row.FinishedAt = &t
			}
			jobs = append(jobs, row)
		}
		recon := make([]reconRow, 0, len(reconRows))
		for _, r := range reconRows {
			recon = append(recon, reconRow{Status: r.Status, FinishedAt: r.FinishedAt.Time})
		}
		windows := BuildSyncWindows(attempts, jobs, recon, lastEnd, minutes)
		health := ChannelHealth{Code: channel.Code, Name: channel.Name, Type: channel.Type, Environment: channel.Environment, Status: "idle", Series: []WindowScore{}}
		active := make([]SyncWindow, 0, len(windows))
		for _, w := range windows {
			if w.Active {
				active = append(active, w)
			}
		}
		health.ActiveWindows, health.IdleWindows = len(active), len(windows)-len(active)
		if len(active) > 0 {
			scored, err := s.monitor.Score(ctx, channel.Code, active)
			if err != nil {
				return report, err
			}
			report.Model, report.Version, report.Threshold, report.Simulated = scored.Model, scored.Version, scored.Threshold, scored.SimulatedTrainingData
			for i, r := range scored.Results {
				ws := WindowScore{End: active[i].End, Score: r.Score, OverThreshold: r.OverThreshold, Alarm: r.Alarm, Explanation: r.Explanation}
				// The service counts neighbours in the list it was sent, which leaves idle minutes out. Two bad minutes
				// alarm only when nothing lies between them.
				if ws.Alarm && (i == 0 || !scored.Results[i-1].OverThreshold || active[i].End.Sub(active[i-1].End) != syncWindow) {
					ws.Alarm = false
				}
				if ws.Explanation == nil {
					ws.Explanation = []Explanation{}
				}
				health.Series = append(health.Series, ws)
				health.PeakScore = math.Max(health.PeakScore, r.Score)
			}
			last := health.Series[len(health.Series)-1]
			health.Latest = &last
			switch {
			case last.Alarm:
				health.Status = "alarm"
			case last.OverThreshold:
				health.Status = "watch"
			default:
				health.Status = "ok"
			}
		}
		report.Channels = append(report.Channels, health)
	}
	report.Ready = true
	return report, nil
}

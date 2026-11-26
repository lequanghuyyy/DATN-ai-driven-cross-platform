package ai

import (
	"context"
	"sort"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

// A channel profile is what the delivery log says about one channel: how long an inventory update takes to
// arrive and how often it fails. It feeds three things — the "channel_profile" sync monitor, the dynamic buffer's
// sync delay, and the allocation proposal's reserve — so all three read the same measurement instead of three
// separately typed numbers.
//
// What it is not: it is measured on whatever channels wrote to sync_jobs. In this deployment those are the
// simulated channels, and latency_ms is only written for delivered jobs. Every consumer says so.

const (
	// profileBaselineDays is the "normal" the recent window is compared with.
	profileBaselineDays = 7
	// profileMinLatencySamples is how many delivered updates make a p95 worth believing.
	profileMinLatencySamples = 20
	// profileMinAttempts is how many finished attempts make a failure rate worth believing.
	profileMinAttempts = 5
)

// ChannelProfile is the measured behaviour of one channel over a window.
type ChannelProfile struct {
	Code           string  `json:"code"`
	Attempts       int64   `json:"attempts"`
	Failed         int64   `json:"failed"`
	FailRate       float64 `json:"fail_rate"`
	LatencySamples int64   `json:"latency_samples"`
	// LatencyP50Ms / LatencyP95Ms are meaningful only when LatencySamples >= profileMinLatencySamples; otherwise
	// they are nil and the caller must say it has no measurement rather than use zero.
	LatencyP50Ms *float64 `json:"latency_p50_ms"`
	LatencyP95Ms *float64 `json:"latency_p95_ms"`
}

// Measured reports whether the latency numbers are backed by enough samples.
func (p ChannelProfile) Measured() bool {
	return p.LatencySamples >= profileMinLatencySamples && p.LatencyP95Ms != nil
}

// ChannelProfiles measures every channel that delivered anything in (until-window, until].
func (s *Service) ChannelProfiles(ctx context.Context, window time.Duration, until time.Time) (map[string]ChannelProfile, error) {
	if s == nil || s.repo == nil || dbgen.Missing(s.repo.db) {
		return nil, ErrInconsistent
	}
	rows, err := s.repo.queries.ChannelSyncProfile(ctx, dbgen.ChannelSyncProfileParams{
		Since: pgtype.Timestamptz{Time: until.Add(-window), Valid: true},
		Until: pgtype.Timestamptz{Time: until, Valid: true},
	})
	if err != nil {
		return nil, err
	}
	out := make(map[string]ChannelProfile, len(rows))
	for _, row := range rows {
		profile := ChannelProfile{Code: row.ChannelCode, Attempts: row.Attempts, Failed: row.Failed, LatencySamples: row.LatencySamples}
		if row.Attempts > 0 {
			profile.FailRate = float64(row.Failed) / float64(row.Attempts)
		}
		if row.LatencySamples >= profileMinLatencySamples {
			p50, p95 := row.LatencyP50Ms, row.LatencyP95Ms
			profile.LatencyP50Ms, profile.LatencyP95Ms = &p50, &p95
		}
		out[row.ChannelCode] = profile
	}
	return out, nil
}

// SlowestMeasuredDelay is the largest measured p95 among channels with enough samples, in seconds, and the
// channel it came from. ok is false when no channel has a trustworthy measurement.
func SlowestMeasuredDelay(profiles map[string]ChannelProfile) (seconds float64, channel string, ok bool) {
	codes := make([]string, 0, len(profiles))
	for code := range profiles {
		codes = append(codes, code)
	}
	sort.Strings(codes) // deterministic tie-break
	for _, code := range codes {
		profile := profiles[code]
		if !profile.Measured() {
			continue
		}
		delay := *profile.LatencyP95Ms / 1000
		if !ok || delay > seconds {
			seconds, channel, ok = delay, code, true
		}
	}
	return seconds, channel, ok
}

// ChannelState is the verdict of the channel_profile monitor.
type ChannelState string

const (
	ChannelIdle  ChannelState = "idle"
	ChannelOK    ChannelState = "ok"
	ChannelWatch ChannelState = "watch"
	ChannelAlarm ChannelState = "alarm"
)

// Thresholds of the channel_profile monitor. They are deliberately plain and few: the point of this monitor is that a
// seller can read the rule, which an anomaly score cannot offer.
const (
	failRateAlarm  = 0.5
	failRateWatch  = 0.2
	slowFactorWarn = 3.0 // recent p95 this many times the channel's own baseline: watch
	slowFactorHigh = 5.0 // ... and this many: alarm
	slowFloorMs    = 10_000.0
)

// ClassifyChannel compares a channel's recent window with its own baseline. A channel with too few recent
// attempts is idle (nothing to judge), never "ok".
func ClassifyChannel(recent, baseline ChannelProfile) (ChannelState, []string) {
	if recent.Attempts < profileMinAttempts {
		return ChannelIdle, nil
	}
	reasons := []string{}
	state := ChannelOK
	raise := func(to ChannelState) {
		rank := map[ChannelState]int{ChannelOK: 0, ChannelWatch: 1, ChannelAlarm: 2}
		if rank[to] > rank[state] {
			state = to
		}
	}
	switch {
	case recent.FailRate >= failRateAlarm:
		raise(ChannelAlarm)
		reasons = append(reasons, "fail_rate_high")
	case recent.FailRate >= failRateWatch:
		raise(ChannelWatch)
		reasons = append(reasons, "fail_rate_elevated")
	}
	if recent.Measured() && baseline.Measured() && *baseline.LatencyP95Ms > 0 {
		ratio := *recent.LatencyP95Ms / *baseline.LatencyP95Ms
		switch {
		case ratio >= slowFactorHigh && *recent.LatencyP95Ms >= slowFloorMs:
			raise(ChannelAlarm)
			reasons = append(reasons, "latency_far_above_baseline")
		case ratio >= slowFactorWarn && *recent.LatencyP95Ms >= slowFloorMs/2:
			raise(ChannelWatch)
			reasons = append(reasons, "latency_above_baseline")
		}
	}
	return state, reasons
}

// profileHealth reads recent and baseline windows and classifies every channel code in `codes`.
func (s *Service) profileHealth(ctx context.Context, minutes int, now time.Time) (recent, baseline map[string]ChannelProfile, err error) {
	recent, err = s.ChannelProfiles(ctx, time.Duration(minutes)*time.Minute, now)
	if err != nil {
		return nil, nil, err
	}
	baseline, err = s.ChannelProfiles(ctx, profileBaselineDays*24*time.Hour, now)
	if err != nil {
		return nil, nil, err
	}
	return recent, baseline, nil
}

// channelProfileReport is the sync-health answer when the selected monitor is the channel_profile rule set.
func (s *Service) channelProfileReport(ctx context.Context, report SyncHealthReport, minutes int, channelCode string) (SyncHealthReport, error) {
	now := s.now().UTC()
	recent, baseline, err := s.profileHealth(ctx, minutes, now)
	if err != nil {
		return report, err
	}
	channels, err := s.repo.queries.SyncHealthChannels(ctx)
	if err != nil {
		return report, err
	}
	report.Model, report.Version = "octoflow-channel-profile", "channel-profile/1.0.0"
	report.Simulated = false
	for _, channel := range channels {
		if channelCode != "" && channel.Code != channelCode {
			continue
		}
		state, reasons := ClassifyChannel(recent[channel.Code], baseline[channel.Code])
		health := ChannelHealth{Code: channel.Code, Name: channel.Name, Type: channel.Type, Environment: channel.Environment,
			Status: string(state), Series: []WindowScore{}, Reasons: reasons}
		if p, ok := recent[channel.Code]; ok {
			cp := p
			health.Profile = &cp
			health.ActiveWindows = int(p.Attempts)
		}
		if p, ok := baseline[channel.Code]; ok {
			cp := p
			health.Baseline = &cp
		}
		if health.Reasons == nil {
			health.Reasons = []string{}
		}
		report.Channels = append(report.Channels, health)
	}
	report.Ready = true
	return report, nil
}

func sortProfiles(list []ChannelProfile) {
	sort.Slice(list, func(i, j int) bool { return list[i].Code < list[j].Code })
}

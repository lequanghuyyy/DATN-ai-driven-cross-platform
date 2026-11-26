package ai

import (
	"context"
	"fmt"
	"time"
)

type bufferDelay struct {
	seconds float64
	source  string
}

// effectiveBuffer turns the seller's choice into the policy the suggestions are computed with.
//
//   - off (the default): the policy is disabled. Not a different number: disabled, so the suggestion says so.
//   - dynamic: the sync delay is the slowest MEASURED p95 among channels with enough delivered updates. If nothing
//     can be measured, the configured AI_SYNC_DELAY_SECONDS is the fallback and the suggestion says "configured";
//     if that is absent too the policy stays disabled. The oversell penalty is the seller's parameter.
//
// The thresholds of EX03 (delay >= 60 min and penalty >= 25) still apply inside SuggestBuffer: choosing "dynamic" asks
// for the policy, it does not override the evidence that the policy rarely pays.
func (s *Service) effectiveBuffer(ctx context.Context, now time.Time) (BufferConfig, bufferDelay) {
	option, params := s.selection(ctx, FeatureBuffer)
	config := s.buffer
	if config.Validity == 0 { // a Service built without WithBuffer
		config = DefaultBufferConfig()
	}
	if option != BufferDynamic {
		config.SyncDelay = 0
		return config, bufferDelay{source: "off"}
	}
	if ratio, ok := params[BufferParamPenaltyRatio].(float64); ok && ratio >= 1 {
		config.PenaltyRatio = ratio
	}
	profiles, err := s.ChannelProfiles(ctx, profileBaselineDays*24*time.Hour, now)
	if err == nil {
		if seconds, channel, ok := SlowestMeasuredDelay(profiles); ok {
			config.SyncDelay = time.Duration(seconds * float64(time.Second))
			return config, bufferDelay{seconds: seconds, source: fmt.Sprintf("measured:%s", channel)}
		}
	}
	if config.SyncDelay > 0 {
		return config, bufferDelay{seconds: config.SyncDelay.Seconds(), source: "configured"}
	}
	return config, bufferDelay{source: "none"}
}

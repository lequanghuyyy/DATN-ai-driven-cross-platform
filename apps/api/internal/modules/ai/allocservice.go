package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/dbgen"
)

// ErrVariantNotFound means the variant id matched nothing.
var ErrVariantNotFound = errors.New("variant not found")

const (
	proposalForecastMaxAge = 48 * time.Hour
	// proposalHealthMinutes is the "recent" window the channel rules compare with the 7-day baseline.
	proposalHealthMinutes = 30
)

// PreviewHint is the body a seller would send to POST /api/v1/inventory/allocations/preview to look at this proposal
// as a real plan. Sending it is the approval step; the proposal itself changes nothing.
type PreviewHint struct {
	VariantID  string           `json:"variant_id"`
	ListingIDs []string         `json:"listing_ids"`
	Weights    map[string]int64 `json:"weights,omitempty"`
}

// AllocationProposalResult is the API answer.
type AllocationProposalResult struct {
	ID                string `json:"id,omitempty"`
	CreatedAt         string `json:"created_at,omitempty"`
	VariantID         string `json:"variant_id"`
	SKU               string `json:"sku"`
	Strategy          string `json:"strategy"`
	RequestedStrategy string `json:"requested_strategy"`
	AvailableToSell   int64  `json:"available_to_sell"`
	POSDedicated      int64  `json:"pos_dedicated_quota"`
	OnlineBudget      int64  `json:"online_budget"`
	// DemandSource says where the expected demand came from: "forecast" (the newest audited forecast), or
	// "observed" (the last 28 days scaled to the horizon, used when no forecast exists).
	DemandSource  string  `json:"demand_source"`
	ForecastUnits float64 `json:"forecast_units"`
	HorizonDays   int     `json:"horizon_days"`
	// CoverDays is how many days the sellable stock lasts at the expected pace (nil when no demand is expected). It is
	// information, not a threshold: EX-ALLOC found the split matters when stock is about as large as demand and not
	// when stock is plentiful, but it did not establish a cut-off.
	CoverDays   *float64         `json:"cover_days"`
	Items       []ProposalItem   `json:"items"`
	Weights     map[string]int64 `json:"weights"`
	PreviewHint *PreviewHint     `json:"preview_request,omitempty"`
	Warnings    []string         `json:"warnings"`
	// Advisory is a fixed sentence so no client can present a proposal as an executed change.
	Advisory string `json:"advisory"`
}

const proposalAdvisory = "Chỉ là đề xuất. Chưa thay đổi tồn kho hay số lượng trên kênh nào; duyệt bằng cách xem trước phân bổ rồi thực thi."

// ProposeAllocation builds, guards and records an allocation proposal for one variant. strategy "" uses the seller's
// saved choice. It writes exactly one row, into ai_allocation_proposals.
func (s *Service) ProposeAllocation(ctx context.Context, variantID, strategy, actor string) (AllocationProposalResult, error) {
	if s == nil || s.repo == nil || dbgen.Missing(s.repo.db) {
		return AllocationProposalResult{}, ErrInconsistent
	}
	variantID = strings.ToLower(strings.TrimSpace(variantID))
	if !uuidPattern.MatchString(variantID) {
		return AllocationProposalResult{}, ErrValidation
	}
	requested := strings.TrimSpace(strategy)
	if requested == "" {
		requested, _ = s.selection(ctx, FeatureAllocation)
	}
	if !ValidStrategy(requested) {
		return AllocationProposalResult{}, ErrUnknownOption
	}
	var variantUUID pgtype.UUID
	if err := variantUUID.Scan(variantID); err != nil {
		return AllocationProposalResult{}, ErrValidation
	}
	now := s.now().UTC()

	stock, err := s.repo.queries.VariantAllocationInputs(ctx, variantUUID)
	if errors.Is(err, pgx.ErrNoRows) {
		return AllocationProposalResult{}, ErrVariantNotFound
	}
	if err != nil {
		return AllocationProposalResult{}, err
	}
	ats := stock.OnHand - stock.Reserved - stock.SafetyBuffer
	if ats < 0 {
		ats = 0
	}
	var posDedicated int64
	if stock.PosMode == "dedicated" {
		posDedicated = stock.PosQuota
	}
	result := AllocationProposalResult{VariantID: variantID, SKU: stock.SKU, RequestedStrategy: requested, Strategy: requested,
		AvailableToSell: ats, POSDedicated: posDedicated, HorizonDays: 7, Items: []ProposalItem{}, Warnings: []string{}, Advisory: proposalAdvisory}

	listings, err := s.repo.queries.VariantParticipatingListings(ctx, variantUUID)
	if err != nil {
		return AllocationProposalResult{}, err
	}
	if len(listings) == 0 {
		// Nothing shares this variant's stock, so there is nothing to split. Say so; do not store an empty proposal.
		result.Warnings = append(result.Warnings, "no_participating_listings")
		result.Weights = map[string]int64{}
		return result, nil
	}
	since := pgtype.Timestamptz{Time: now.Truncate(24*time.Hour).AddDate(0, 0, -(shareHorizonDays - 1)), Valid: true}
	until := pgtype.Timestamptz{Time: now.Truncate(24*time.Hour).AddDate(0, 0, 1), Valid: true}
	dailyRows, err := s.repo.queries.VariantChannelDailyUnits(ctx, dbgen.VariantChannelDailyUnitsParams{VariantID: variantUUID, Since: since, Until: until})
	if err != nil {
		return AllocationProposalResult{}, err
	}
	daily := make(map[string][]DayUnits)
	var observed28 int64
	for _, row := range dailyRows {
		daily[row.ChannelCode] = append(daily[row.ChannelCode], DayUnits{Date: row.Day.Time.UTC(), Units: row.Units})
		observed28 += row.Units
	}

	recent, baseline, err := s.profileHealth(ctx, proposalHealthMinutes, now)
	if err != nil {
		return AllocationProposalResult{}, err
	}
	channels := make([]AllocationChannel, 0, len(listings))
	for _, listing := range listings {
		state, _ := ClassifyChannel(recent[listing.ChannelCode], baseline[listing.ChannelCode])
		// A channel the platform itself reports as errored or disconnected cannot receive a quota, whatever its
		// delivery log says: it is treated exactly like an alarmed one.
		if listing.ChannelStatus == "error" || listing.ChannelStatus == "disconnected" {
			state = ChannelAlarm
			result.Warnings = append(result.Warnings, "channel_unavailable:"+listing.ChannelCode)
		}
		channel := AllocationChannel{Code: listing.ChannelCode, ListingID: listing.ListingID, Daily: daily[listing.ChannelCode], State: state}
		if base := baseline[listing.ChannelCode]; base.Measured() {
			channel.DelayP95Seconds = *base.LatencyP95Ms / 1000
		}
		channels = append(channels, channel)
	}

	forecast, source := s.demandFor(ctx, variantUUID, observed28, now)
	result.DemandSource, result.ForecastUnits = source, forecast
	if forecast > 0 {
		cover := float64(ats) / (forecast / 7)
		result.CoverDays = &cover
	}
	if source == "observed" {
		result.Warnings = append(result.Warnings, "no_recent_forecast_used_observed_sales")
	}

	proposal, err := ProposeAllocation(requested, AllocationInput{ATS: ats, POSDedicated: posDedicated, HeldOnline: stock.HeldOnline, HorizonDays: 7, ForecastUnits: forecast, Channels: channels, Now: now})
	if err != nil {
		return AllocationProposalResult{}, err
	}
	result.Items, result.Weights, result.OnlineBudget = proposal.Items, proposal.Weights, proposal.OnlineBudget
	if result.Weights == nil {
		result.Weights = map[string]int64{}
	}
	result.Warnings = append(result.Warnings, proposal.Warnings...)
	ids := make([]string, 0, len(listings))
	for _, listing := range listings {
		ids = append(ids, listing.ListingID)
	}
	result.PreviewHint = &PreviewHint{VariantID: variantID, ListingIDs: ids, Weights: proposal.Weights}
	s.recordProposal(ctx, &result, actor)
	return result, nil
}

// demandFor returns the expected units of the whole variant over 7 days and where the figure came from: the newest
// audited forecast if there is a recent one, otherwise the last 28 days scaled to a week. It never calls the model: a
// proposal is a cheap read, and the forecast is refreshed by whoever opens the recommendations screen.
func (s *Service) demandFor(ctx context.Context, variant pgtype.UUID, observed28 int64, now time.Time) (float64, string) {
	row, err := s.repo.queries.LatestVariantForecast(ctx, dbgen.LatestVariantForecastParams{VariantID: variant, NotBefore: pgtype.Timestamptz{Time: now.Add(-proposalForecastMaxAge), Valid: true}})
	if err == nil {
		units := row.ExpectedUnits
		if row.HorizonDays > 0 && row.HorizonDays != 7 {
			units = units / float64(row.HorizonDays) * 7
		}
		return units, "forecast"
	}
	return float64(observed28) / shareHorizonDays * 7, "observed"
}

// recordProposal stores the audit row. A failure is logged and leaves the id empty, which is how a reader can tell.
func (s *Service) recordProposal(ctx context.Context, result *AllocationProposalResult, actor string) {
	weights, _ := json.Marshal(result.Weights)
	detail, _ := json.Marshal(map[string]any{"items": result.Items, "warnings": result.Warnings, "demand_source": result.DemandSource,
		"forecast_units": result.ForecastUnits, "cover_days": result.CoverDays, "online_budget": result.OnlineBudget, "pos_dedicated_quota": result.POSDedicated})
	var variant, actorID pgtype.UUID
	_ = variant.Scan(result.VariantID)
	if uuidPattern.MatchString(actor) {
		_ = actorID.Scan(actor)
	}
	row, err := s.repo.queries.InsertAIAllocationProposal(context.WithoutCancel(ctx), dbgen.InsertAIAllocationProposalParams{
		VariantID: variant, Strategy: result.Strategy, RequestedStrategy: result.RequestedStrategy, AvailableToSell: result.AvailableToSell,
		Weights: weights, Detail: detail, Actor: actorID,
	})
	if err != nil {
		slog.Warn("ai allocation proposal audit write failed", "error", err.Error())
		return
	}
	result.ID = row.ID
	result.CreatedAt = row.CreatedAt.Time.UTC().Format(time.RFC3339)
}

// String is for logs and test failures only.
func (r AllocationProposalResult) String() string {
	return fmt.Sprintf("%s %s weights=%v", r.SKU, r.Strategy, r.Weights)
}

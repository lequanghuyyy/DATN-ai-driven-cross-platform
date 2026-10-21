package experiment

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orderload"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
)

type listingRef struct {
	channelID   string
	channelCode string
	externalSKU string
	sku         string
	variantID   string
}

var listingRefs = []listingRef{
	{ChannelAID, "exp-shop-a", externalA41, SKU41, Variant41},
	{ChannelAID, "exp-shop-a", externalA42, SKU42, Variant42},
	{ChannelBID, "exp-shop-b", externalB41, SKU41, Variant41},
	{ChannelBID, "exp-shop-b", externalB42, SKU42, Variant42},
}

func refFor(channelID, externalSKU string) (listingRef, bool) {
	for _, ref := range listingRefs {
		if ref.channelID == channelID && ref.externalSKU == externalSKU {
			return ref, true
		}
	}
	return listingRef{}, false
}

// makeRecord builds one canonical channel order at a deterministic logical timestamp. The
// timestamp is derived from the offset rather than from time.Now so the input hash does not
// change between two runs of the same scenario.
func makeRecord(seed int64, sequence int, offsetMS int64, ref listingRef, quantity int64) orderload.InputRecord {
	return orderload.InputRecord{
		Seed: seed, Sequence: sequence, ScheduledOffsetMS: offsetMS,
		GeneratorVersion: orderload.GeneratorVersion,
		Payload: orders.CanonicalOrderEvent{
			ShopID: ShopID, ChannelID: ref.channelID,
			ExternalOrderID: fmt.Sprintf("EXP-O-%06d", sequence),
			EventID:         fmt.Sprintf("EXP-%06d", sequence),
			EventType:       orders.InboundCreated, ExternalStatus: "placed",
			EventTimestamp: logicalStart().Add(time.Duration(offsetMS) * time.Millisecond),
			Currency:       "VND",
			Lines:          []orders.CanonicalOrderLine{{ExternalListingID: ref.externalSKU, Quantity: quantity}},
		},
	}
}

// buildInput produces the exact events a scenario will send. Traffic generates them from the
// orderload generator; the other scenarios state them explicitly, because their timing IS the
// experiment and a generator would only obscure it.
func buildInput(cfg Config) ([]orderload.InputRecord, error) {
	switch cfg.Scenario {
	case ScenarioTraffic:
		return trafficInput(cfg)
	case ScenarioAToB:
		return []orderload.InputRecord{makeRecord(cfg.Seed, 1, 0, listingRefs[0], 2)}, nil
	case ScenarioFailureRecovery:
		return []orderload.InputRecord{makeRecord(cfg.Seed, 1, 0, listingRefs[0], 2)}, nil
	case ScenarioStaleChannel:
		ref := listingRefs[2] // channel B, variant 41
		records := make([]orderload.InputRecord, 0, 10)
		for i := 0; i < 10; i++ {
			records = append(records, makeRecord(cfg.Seed, i+1, int64(i), ref, 1))
		}
		return records, nil
	default:
		return nil, nil
	}
}

func trafficInput(cfg Config) ([]orderload.InputRecord, error) {
	base := orderload.Config{
		Mode: orderload.Mode(cfg.Mode), Seed: cfg.Seed, Rate: cfg.Rate,
		BurstRate: cfg.BurstRate, BurstAfter: cfg.BurstAfter, BurstDuration: cfg.BurstDuration,
		Duration: cfg.Duration, MaxEvents: cfg.MaxEvents, Concurrency: 1,
		StartAt: logicalStart(), ShopID: ShopID,
	}
	catalogA := []orderload.CatalogItem{{ExternalListingID: externalA41}, {ExternalListingID: externalA42}}
	catalogB := []orderload.CatalogItem{{ExternalListingID: externalB41}, {ExternalListingID: externalB42}}

	configA := base
	configA.ChannelID, configA.Catalog = ChannelAID, catalogA
	configB := base
	configB.ChannelID, configB.Catalog, configB.Seed = ChannelBID, catalogB, cfg.Seed+1

	eventsA, err := orderload.Generate(configA)
	if err != nil {
		return nil, err
	}
	eventsB, err := orderload.Generate(configB)
	if err != nil {
		return nil, err
	}

	type merged struct {
		ref   listingRef
		event orderload.Event
	}
	all := make([]merged, 0, len(eventsA)+len(eventsB))
	for _, event := range eventsA {
		ref, ok := refFor(ChannelAID, event.Payload.Lines[0].ExternalListingID)
		if !ok {
			return nil, fmt.Errorf("generated event names an unmapped listing %q", event.Payload.Lines[0].ExternalListingID)
		}
		all = append(all, merged{ref, event})
	}
	for _, event := range eventsB {
		ref, ok := refFor(ChannelBID, event.Payload.Lines[0].ExternalListingID)
		if !ok {
			return nil, fmt.Errorf("generated event names an unmapped listing %q", event.Payload.Lines[0].ExternalListingID)
		}
		all = append(all, merged{ref, event})
	}
	// Stable order: by scheduled offset, then by external listing id, so two runs interleave the
	// two channels identically.
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].event.ScheduledOffsetMS != all[j].event.ScheduledOffsetMS {
			return all[i].event.ScheduledOffsetMS < all[j].event.ScheduledOffsetMS
		}
		return all[i].ref.externalSKU < all[j].ref.externalSKU
	})

	records := make([]orderload.InputRecord, 0, len(all))
	for i, item := range all {
		event := item.event.Payload
		event.EventID = fmt.Sprintf("EXP-T-%06d", i)
		event.ExternalOrderID = fmt.Sprintf("EXP-T-O-%06d", i)
		records = append(records, orderload.InputRecord{
			Seed: cfg.Seed, Sequence: i, ScheduledOffsetMS: item.event.ScheduledOffsetMS,
			GeneratorVersion: orderload.GeneratorVersion, Payload: event,
		})
	}
	return records, nil
}

func (s *state) runTraffic(ctx context.Context, input []orderload.InputRecord) error {
	if err := s.db.setBalance(ctx, Variant41, s.cfg.InitialOnHand, s.cfg.SafetyBuffer); err != nil {
		return err
	}
	if err := s.db.setBalance(ctx, Variant42, s.cfg.InitialOnHand, s.cfg.SafetyBuffer); err != nil {
		return err
	}
	if err := s.stepOnce(ctx); err != nil {
		return err
	}
	pollCtx, stopPoll := context.WithCancel(ctx)
	defer stopPoll()
	go func() {
		ticker := time.NewTicker(s.cfg.PollInterval)
		defer ticker.Stop()
		for {
			select {
			case <-pollCtx.Done():
				return
			case <-ticker.C:
				if err := s.stepOnce(pollCtx); err != nil && pollCtx.Err() == nil {
					s.log.Warn("background polling step failed", "error", err)
				}
			}
		}
	}()

	base := time.Now()
	for _, record := range input {
		due := base.Add(time.Duration(record.ScheduledOffsetMS) * time.Millisecond)
		if wait := time.Until(due); wait > 0 {
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}
		line := record.Payload.Lines[0]
		ref, ok := refFor(record.Payload.ChannelID, line.ExternalListingID)
		if !ok {
			return fmt.Errorf("event names an unmapped listing %q", line.ExternalListingID)
		}
		if err := s.deliverChannelOrder(ctx, record.Sequence, record, ref.channelCode, ref.externalSKU, ref.sku, ref.variantID); err != nil {
			return err
		}
	}
	stopPoll()
	return nil
}

func (s *state) runAToB(ctx context.Context) error {
	if err := s.db.setBalance(ctx, Variant41, 20, 0); err != nil {
		return err
	}
	if err := s.stepOnce(ctx); err != nil {
		return err
	}
	s.log.Info("after first poll", "channel_a", s.channels.lookup(externalA41), "channel_b", s.channels.lookup(externalB41))

	record := makeRecord(s.cfg.Seed, 1, 0, listingRefs[0], 2)
	if err := s.deliverChannelOrder(ctx, 1, record, listingRefs[0].channelCode, listingRefs[0].externalSKU, listingRefs[0].sku, listingRefs[0].variantID); err != nil {
		return err
	}
	snap, err := s.db.coreSnapshot(ctx, Variant41)
	if err != nil {
		return err
	}
	s.log.Info("after two-unit sale on channel a", "core_on_hand", snap.OnHand, "core_ats", snap.GlobalATS, "core_version", snap.Version)

	if err := s.stepOnce(ctx); err != nil {
		return err
	}
	s.log.Info("after second poll", "channel_a", s.channels.lookup(externalA41), "channel_b", s.channels.lookup(externalB41))
	return nil
}

func (s *state) runContention(ctx context.Context) error {
	if err := s.db.setBalance(ctx, Variant41, 3, 0); err != nil {
		return err
	}
	if err := s.db.setBalance(ctx, Variant42, 1, 0); err != nil {
		return err
	}
	if err := s.sellConcurrently(ctx, 4, 1000, SKU41, 1); err != nil {
		return err
	}
	if err := s.sellConcurrently(ctx, 6, 2000, SKU42, 1); err != nil {
		return err
	}
	snap, err := s.db.coreSnapshot(ctx, Variant41)
	if err != nil {
		return err
	}
	last, err := s.db.coreSnapshot(ctx, Variant42)
	if err != nil {
		return err
	}
	s.log.Info("after contention", "variant41_on_hand", snap.OnHand, "variant42_on_hand", last.OnHand)
	return nil
}

func (s *state) sellConcurrently(ctx context.Context, count, sequenceBase int, sku string, quantity int64) error {
	var wg sync.WaitGroup
	errCh := make(chan error, count)
	for i := 0; i < count; i++ {
		wg.Add(1)
		go func(sequence int) {
			defer wg.Done()
			if _, err := s.coreSale(ctx, sequence, sku, quantity); err != nil {
				errCh <- err
			}
		}(sequenceBase + i)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *state) runStaleChannel(ctx context.Context) error {
	if err := s.db.setBalance(ctx, Variant41, 20, 0); err != nil {
		return err
	}
	if err := s.stepOnce(ctx); err != nil {
		return err
	}
	// A sale the Core processes directly. The channels are NOT told: the poller is what would
	// tell them, and it has not run since this sale. That gap is the whole experiment.
	if _, err := s.coreSale(ctx, 5000, SKU41, 18); err != nil {
		return err
	}
	snap, err := s.db.coreSnapshot(ctx, Variant41)
	if err != nil {
		return err
	}
	s.log.Info("core sold 18 directly without telling the channels", "core_on_hand", snap.OnHand, "channel_b_available", s.channels.lookup(externalB41).available())

	input, err := buildInput(s.cfg)
	if err != nil {
		return err
	}
	for _, record := range input {
		ref := listingRefs[2]
		if err := s.deliverChannelOrder(ctx, record.Sequence, record, ref.channelCode, ref.externalSKU, ref.sku, ref.variantID); err != nil {
			return err
		}
	}
	if err := s.stepOnce(ctx); err != nil {
		return err
	}
	snap, err = s.db.coreSnapshot(ctx, Variant41)
	if err != nil {
		return err
	}
	s.log.Info("after the stale channel oversold and polling caught up", "core_on_hand", snap.OnHand, "channel_b_available", s.channels.lookup(externalB41).available())
	return nil
}

func (s *state) runFailureRecovery(ctx context.Context) error {
	if err := s.db.setBalance(ctx, Variant41, 20, 0); err != nil {
		return err
	}
	if err := s.stepOnce(ctx); err != nil {
		return err
	}
	s.sim.FailNext(1)
	if err := s.stepOnce(ctx); err != nil {
		return err
	}
	if _, err := s.coreSale(ctx, 6000, SKU41, 2); err != nil {
		return err
	}
	if err := s.stepOnce(ctx); err != nil {
		return err
	}
	if err := s.stepOnce(ctx); err != nil {
		return err
	}
	snap, err := s.db.coreSnapshot(ctx, Variant41)
	if err != nil {
		return err
	}
	s.log.Info("after failure and recovery", "core_on_hand", snap.OnHand, "channel_a", s.channels.lookup(externalA41), "channel_b", s.channels.lookup(externalB41))
	return nil
}

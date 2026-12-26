package ai

import (
	"sort"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/posquota"
)

// The shop counter (POS) sells the same units as the online listings. For the 24-hour advice it is therefore one more
// seller: its sales are part of the SKU's forecast, its share is measured the same way, and a split gives it its own
// part. The advice never divides more than the stock, counter included.
//
// Two things differ from a listing. The counter's part is held by posquota as a dedicated quota, not by a listing. And
// a person may have fixed that quota by hand: the advice then leaves it alone and divides only what is left.

// counterChannel is the channel code of a counter order (orders.channel_code).
const counterChannel = "pos"

const (
	counterByAdvice = "advice"
	counterByHand   = "manual"
)

// skuCounter is the counter's state for one SKU.
type skuCounter struct {
	sells     bool // sold this SKU in the lookback window
	manual    bool // a person fixed its quota
	dedicated bool // holds its own quota now
	pending   bool // a change of that quota is still being verified on the channels
	remaining int64
	revision  int64
	// returned is what a quota given by earlier advice puts back into the stock that is divided again.
	returned int64
}

// present is true when the counter takes part in this SKU's stock beyond the default of selling whatever is left.
func (c skuCounter) present() bool { return c.sells || c.dedicated }

// divided is true when the advice decides the counter's part together with the listings' parts.
func (c skuCounter) divided() bool { return c.present() && !c.manual }

// StockModeCounter is the counter's line in the advice.
type StockModeCounter struct {
	ManagedBy string  `json:"managed_by"` // advice, or manual when a person fixed the quota
	Share     float64 `json:"share"`      // of recent sales; 0 when unknown
	// QuotaNow is what the counter may still sell from its own part; nil when it sells from the common stock.
	QuotaNow *int64 `json:"quota_now"`
	// QuotaIfSplit is the part it would get; nil when the rule did not run or the quota is fixed by hand.
	QuotaIfSplit *int64 `json:"quota_if_split"`
}

func (c *StockModeCounter) equal(other *StockModeCounter) bool {
	if c == nil || other == nil {
		return c == other
	}
	same := func(a, b *int64) bool { return a == b || a != nil && b != nil && *a == *b }
	return c.ManagedBy == other.ManagedBy && c.Share == other.Share && same(c.QuotaNow, other.QuotaNow) && same(c.QuotaIfSplit, other.QuotaIfSplit)
}

// StockModeCounterTarget asks the allocation plan to change the counter's quota together with the listings' parts.
type StockModeCounterTarget struct {
	Mode            posquota.Mode
	Quota, Revision int64
}

func (in *skuInputs) counterView() *StockModeCounter {
	c := in.counter
	if !c.present() {
		return nil
	}
	view := &StockModeCounter{ManagedBy: counterByAdvice}
	if c.manual {
		view.ManagedBy = counterByHand
	}
	if c.dedicated {
		view.QuotaNow = &c.remaining
	}
	return view
}

// counterTarget is where the recommended mode puts the counter: its own part in a split, the common stock otherwise.
// nil means it is already there, or is not the advice's to change.
func (in *skuInputs) counterTarget(mode string, view *StockModeCounter) *StockModeCounterTarget {
	c := in.counter
	switch {
	case !c.divided():
		return nil
	case mode == StockModeSplit && c.sells:
		if view == nil || view.QuotaIfSplit == nil || c.dedicated && c.remaining == *view.QuotaIfSplit {
			return nil
		}
		return &StockModeCounterTarget{Mode: posquota.Dedicated, Quota: *view.QuotaIfSplit, Revision: c.revision}
	case c.dedicated:
		return &StockModeCounterTarget{Mode: posquota.Shared, Revision: c.revision}
	}
	return nil
}

// sellers counts the places that sell this SKU's stock.
func (in *skuInputs) sellers() int {
	if in.counter.present() {
		return len(in.listings) + 1
	}
	return len(in.listings)
}

// currentMode is how the stock is held now. A counter with its own part means the stock is split, whatever the listings
// do. With one listing and no such part it is shared: that listing's own mode says nothing.
func (in *skuInputs) currentMode() string {
	switch {
	case in.counter.divided() && in.counter.dedicated:
		return StockModeSplit
	case in.stockMode == StockModeShared, len(in.listings) == 1 && in.counter.divided():
		return StockModeShared
	}
	return StockModeSplit
}

// scope is the set of channel codes whose sales the forecast covers, sorted.
func (in *skuInputs) scope() []string {
	if !in.counter.sells {
		return in.channelCodes
	}
	codes := append(make([]string, 0, len(in.channelCodes)+1), in.channelCodes...)
	codes = append(codes, counterChannel)
	sort.Strings(codes)
	return codes
}

// skuChannels lists the sellers with their recent sales, the counter last.
func (in *skuInputs) skuChannels() []SKUChannel {
	out := make([]SKUChannel, 0, in.sellers())
	for _, l := range in.listings {
		out = append(out, SKUChannel{ID: l.ListingID, Quota: l.Quota, Daily: in.perChannel[l.ChannelCode]})
	}
	if in.counter.sells {
		out = append(out, SKUChannel{ID: counterChannel, Daily: in.perChannel[counterChannel]})
	}
	return out
}

// onlineShare is the part of the SKU's demand that arrives through the listings: 1 when the counter does not sell it.
func (in *skuInputs) onlineShare() float64 {
	if !in.counter.sells {
		return 1
	}
	shares, _, why := skuSalesShares(in.skuChannels())
	if why != "" {
		return 1 // no usable history: every rule that needs shares refuses on its own
	}
	return 1 - shares[counterChannel]
}

// onlineCodes drops the counter from a forecast's scope, leaving the listings it covers.
func onlineCodes(codes []string) []string {
	out := make([]string, 0, len(codes))
	for _, code := range codes {
		if code != counterChannel {
			out = append(out, code)
		}
	}
	return out
}

// CounterDelay is the average time until another seller stops offering a unit that was just sold, when the last weight
// is the counter's. A listing's order takes the order delay to reach the system and the push delay to reach the other
// listings. The counter works on the system's own stock: it sees a listing's order without the push, and its own sale
// needs no order delay. So a pair with the counter waits for one of the two, and two listings wait for both.
func CounterDelay(orderDelay, pushDelay float64, weights []float64) float64 {
	counter := weights[len(weights)-1]
	online := 1 - counter
	listings := online * online
	for _, w := range weights[:len(weights)-1] {
		listings -= w * w
	}
	withCounter := counter * online
	total := listings + 2*withCounter
	if !(total > 0) {
		return orderDelay + pushDelay
	}
	return (orderDelay + pushDelay) * (listings + withCounter) / total
}

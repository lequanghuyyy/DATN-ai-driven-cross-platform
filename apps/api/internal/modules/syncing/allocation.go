package syncing

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
)

const maxAllocationWeight int64 = 1_000_000

var channelCodePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// AllocationListing identifies one mapped channel listing. ChannelCode, rather than a UUID,
// is the policy key so an exported experiment config is readable and portable across seeds.
type AllocationListing struct {
	ID          string
	ChannelCode string
}

// QuotaPolicy partitions the Core's global ATS. An empty weight map means equal shares across
// all mapped listings; a non-empty map gives unconfigured channels a zero quota.
type QuotaPolicy struct {
	weights map[string]int64
}

func NewQuotaPolicy(weights map[string]int64) (*QuotaPolicy, error) {
	policy := &QuotaPolicy{weights: make(map[string]int64, len(weights))}
	var total int64
	for channel, weight := range weights {
		if !channelCodePattern.MatchString(channel) || weight <= 0 || weight > maxAllocationWeight-total {
			return nil, fmt.Errorf("%w: invalid allocation weight for %q", ErrValidation, channel)
		}
		policy.weights[channel] = weight
		total += weight
	}
	return policy, nil
}

// Weights returns a copy so a saved allocation plan cannot be changed through policy state.
func (p *QuotaPolicy) Weights() map[string]int64 {
	weights := make(map[string]int64)
	if p == nil {
		return weights
	}
	for channel, weight := range p.weights {
		weights[channel] = weight
	}
	return weights
}

// Allocate uses largest remainder apportionment. It is deterministic under input reordering,
// never returns a negative target, and never allocates more than globalATS.
func (p *QuotaPolicy) Allocate(globalATS int64, listings []AllocationListing) (map[string]int64, error) {
	if p == nil || globalATS < 0 {
		return nil, ErrValidation
	}
	result := make(map[string]int64, len(listings))
	type share struct {
		AllocationListing
		weight    int64
		remainder int64
	}
	shares := make([]share, 0, len(listings))
	seen := make(map[string]bool, len(listings))
	var totalWeight int64
	for _, listing := range listings {
		if listing.ID == "" || !channelCodePattern.MatchString(listing.ChannelCode) || seen[listing.ID] {
			return nil, ErrValidation
		}
		seen[listing.ID] = true
		weight := int64(1)
		if len(p.weights) > 0 {
			weight = p.weights[listing.ChannelCode]
		}
		if weight < 0 || weight > maxAllocationWeight-totalWeight {
			return nil, ErrValidation
		}
		totalWeight += weight
		shares = append(shares, share{AllocationListing: listing, weight: weight})
		result[listing.ID] = 0
	}
	if globalATS == 0 || totalWeight == 0 || len(shares) == 0 {
		return result, nil
	}

	var allocated int64
	whole, residual := globalATS/totalWeight, globalATS%totalWeight
	for i := range shares {
		// This form is equivalent to globalATS*weight/totalWeight without overflowing int64.
		base := whole*shares[i].weight + residual*shares[i].weight/totalWeight
		shares[i].remainder = residual * shares[i].weight % totalWeight
		result[shares[i].ID] = base
		allocated += base
	}
	sort.Slice(shares, func(i, j int) bool {
		if shares[i].remainder != shares[j].remainder {
			return shares[i].remainder > shares[j].remainder
		}
		if shares[i].ChannelCode != shares[j].ChannelCode {
			return shares[i].ChannelCode < shares[j].ChannelCode
		}
		return shares[i].ID < shares[j].ID
	})
	for left, i := globalATS-allocated, 0; left > 0; i++ {
		if i >= len(shares) {
			return nil, errors.New("quota allocation did not converge")
		}
		if shares[i].weight == 0 {
			continue
		}
		result[shares[i].ID]++
		left--
	}
	return result, nil
}

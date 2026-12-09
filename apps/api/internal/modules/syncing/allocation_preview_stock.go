package syncing

import (
	"context"
	"time"
)

// Read before opening the preview transaction so channel latency never holds its snapshot open.
func (s *InventoryResyncService) readAllocationPreviewStock(ctx context.Context, variantID string, requested map[string]bool) (map[string]ChannelStockSnapshot, map[string]string, error) {
	ids := make([]string, 0, len(requested))
	for id := range requested {
		ids = append(ids, id)
	}
	rows, err := s.pool.Query(ctx, `SELECT id::text FROM channel_listings
		WHERE variant_id=$1::uuid AND id=ANY($2::uuid[]) ORDER BY id`, variantID, ids)
	if err != nil {
		return nil, nil, err
	}
	listingIDs := make([]string, 0, len(ids))
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, nil, err
		}
		listingIDs = append(listingIDs, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	if len(listingIDs) != len(requested) {
		return nil, nil, ErrValidation
	}
	observations := make(map[string]ChannelStockSnapshot, len(ids))
	issues := make(map[string]string)
	for _, id := range listingIDs {
		if s.previewReader == nil {
			issues[id] = "REMOTE_READ_UNVERIFIED"
			continue
		}
		var snapshot ChannelStockSnapshot
		err := withListingLease(ctx, s.pool, id, func(verify func(context.Context) error) error {
			if err := verify(ctx); err != nil {
				return err
			}
			var err error
			snapshot, err = s.previewReader.ReadStock(ctx, id)
			if err != nil {
				return err
			}
			return verify(ctx)
		})
		switch {
		case err != nil:
			issues[id] = "REMOTE_READ_UNVERIFIED"
		case snapshot.ListingID != "" && snapshot.ListingID != id:
			issues[id] = "REMOTE_IDENTITY_MISMATCH"
		case snapshot.Quantity < 0:
			issues[id] = "REMOTE_QUANTITY_INVALID"
		default:
			if snapshot.ObservedAt.IsZero() {
				snapshot.ObservedAt = time.Now()
			}
			observations[id] = snapshot
		}
	}
	return observations, issues, nil
}

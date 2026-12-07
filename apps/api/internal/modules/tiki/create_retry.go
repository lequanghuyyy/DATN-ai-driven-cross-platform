package tiki

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strconv"
)

// Reconcile known pending creates before an explicitly confirmed retry; never automatically replay a POST.
func (c *Client) verifyCreateRetry(ctx context.Context, token, sku string) error {
	return c.verifyCreateRetrySKUs(ctx, token, []string{sku})
}

func (c *Client) verifyCreateRetrySKUs(ctx context.Context, token string, skus []string) error {
	wanted := map[string]bool{}
	for _, sku := range skus {
		wanted[sku] = true
	}
	var tracks []struct {
		State     string    `json:"state"`
		RequestID *RemoteID `json:"request_id"`
	}
	if err := c.get(ctx, "/integration/v2/tracking", token, nil, &tracks); err != nil {
		return err
	}
	if tracks == nil || len(tracks) > 1000 {
		return ErrInvalid
	}
	for _, track := range tracks {
		if !slices.Contains([]string{"queuing", "processing", "drafted", "bot_awaiting_approve", "md_awaiting_approve", "awaiting_approve", "approved", "rejected", "deleted"}, track.State) {
			return ErrInvalid
		}
		if track.State != "rejected" && track.State != "deleted" && track.State != "approved" && track.RequestID == nil {
			return fmt.Errorf("TIKI_CREATE_RECONCILIATION_PENDING")
		}
	}
	for page := 1; page <= 10; page++ {
		var requests struct {
			Data []struct {
				Kind     string `json:"kind"`
				State    string `json:"state"`
				Products []struct {
					SKU string `json:"original_sku"`
				} `json:"products"`
			} `json:"data"`
			Paging Paging `json:"paging"`
		}
		if err := c.get(ctx, "/integration/v2/requests", token, url.Values{"include": {"products"}, "limit": {"50"}, "page": {strconv.Itoa(page)}}, &requests); err != nil {
			return err
		}
		if requests.Data == nil || len(requests.Data) > 50 || requests.Paging.PerPage < 1 || requests.Paging.PerPage > 50 || requests.Paging.Total < len(requests.Data) || requests.Paging.CurrentPage != page || requests.Paging.LastPage < 0 || requests.Paging.LastPage > 10 || requests.Paging.LastPage < page && !(page == 1 && requests.Paging.Total == 0 && len(requests.Data) == 0) {
			return ErrInvalid
		}
		for _, request := range requests.Data {
			if request.Kind != "create_product" || request.State == "rejected" || request.State == "deleted" {
				continue
			}
			if len(request.Products) == 0 {
				return fmt.Errorf("TIKI_CREATE_RECONCILIATION_PENDING")
			}
			for _, product := range request.Products {
				if wanted[product.SKU] {
					return fmt.Errorf("TIKI_SELLER_SKU_ALREADY_REQUESTED")
				}
			}
		}
		if page >= requests.Paging.LastPage {
			return nil
		}
	}
	return fmt.Errorf("TIKI_CREATE_RECONCILIATION_PENDING")
}

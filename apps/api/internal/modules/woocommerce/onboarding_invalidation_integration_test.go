//go:build integration

package woocommerce

import (
	"context"
	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testfixtures/membership"
	"testing"
)

func TestOnboardingR4WooInvalidationAuthority(t *testing.T) {
	membership.Run(t, "woocommerce", func(ctx context.Context, tx pgx.Tx, channel, listing string) error {
		return deactivateWooListing(ctx, tx, channel, listing)
	})
}

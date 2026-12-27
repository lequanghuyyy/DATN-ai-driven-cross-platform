package pricing

import (
	"context"
	"strings"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/writegate"
)

// Reconcile only schedules readback of an ambiguous immutable intent. It cannot resend it.
func (s *Service) Reconcile(ctx context.Context, productID, channelID, variantID string) error {
	if s == nil || s.pool == nil {
		return ErrUnavailable
	}
	if !uuidPattern.MatchString(productID) || !uuidPattern.MatchString(channelID) || !uuidPattern.MatchString(variantID) {
		return ErrInvalid
	}
	actor, ok := auth.PrincipalFromContext(ctx)
	if !ok || actor.Role != auth.RoleAdmin || !uuidPattern.MatchString(actor.ID) {
		return ErrForbidden
	}
	if !s.writeEnabled["tiki"] && !s.writeEnabled["lazada"] {
		return ErrDisabled
	}
	if e := writegate.Check(ctx, s.pool, writegate.Target{ChannelID: channelID, VariantID: variantID, ProductID: productID}); e != nil {
		return ErrDisabled
	}
	tag, err := s.pool.Exec(ctx, `UPDATE channel_price_sync_jobs j SET state='sending',updated_at=clock_timestamp()-interval '3 minutes',
 recovery_count=recovery_count+1,recovered_by=$4::uuid FROM channel_variant_price_audit a JOIN channels c ON c.id=a.channel_id
 WHERE a.id=j.audit_id AND a.product_id=$1::uuid AND j.channel_id=$2::uuid AND j.variant_id=$3::uuid AND ((c.code='tiki' AND $5) OR (c.code='lazada' AND $6)) AND j.state='unknown'`,
		strings.ToLower(productID), strings.ToLower(channelID), strings.ToLower(variantID), actor.ID, s.writeEnabled["tiki"], s.writeEnabled["lazada"])
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrConflict
	}
	return nil
}

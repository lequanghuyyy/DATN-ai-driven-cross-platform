// Package hmcatalog contains the additional requirements for publishing the
// imported assortment. Connector-specific checks still run in each adapter.
package hmcatalog

import (
	"context"

	"github.com/jackc/pgx/v5"
)

type queryer interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}
type Issue struct{ Code, Message, Field, VariantID string }

// Check validates the whole product for an unscoped catalogue read.
func Check(ctx context.Context, q queryer, productID string) (Issue, error) {
	return check(ctx, q, productID, "", nil, nil)
}

// CheckSelection runs before the proposed channel selection has been saved.
func CheckSelection(ctx context.Context, q queryer, productID string, selected []string) (Issue, error) {
	return check(ctx, q, productID, "", selected, nil)
}

// CheckChannel allows verified existing listings to retain their remote package.
// New SKUs still need catalogue measures or an adapter-validated override.
func CheckChannel(ctx context.Context, q queryer, productID, channelID string, packages []string) (Issue, error) {
	return check(ctx, q, productID, channelID, nil, packages)
}

func check(ctx context.Context, q queryer, productID, channelID string, selected, packages []string) (Issue, error) {
	var issue Issue
	var sku string
	err := q.QueryRow(ctx, `WITH reviewed AS (
      SELECT h.variant_id,h.sku,CASE
        WHEN EXISTS (SELECT FROM hm_demo_scope) THEN 'HM_DEMO_ONLY'
        WHEN v.product_id<>h.product_id OR p.master_sku IS DISTINCT FROM h.master_sku OR v.sku<>h.sku OR v.size<>'FREE'
          THEN 'HM_IDENTITY'
        WHEN p.currency<>'VND' OR COALESCE(v.price_minor,0)<=0 THEN 'HM_PRICE'
        WHEN NOT EXISTS(SELECT FROM product_media m WHERE m.product_id=p.id AND
          (m.variant_id=v.id OR (m.variant_id IS NULL AND m.color_code=v.color))) THEN 'HM_COLOR_IMAGE'
        WHEN NOT (v.id::text=ANY(COALESCE($2::text[],ARRAY[]::text[])))
          AND NOT EXISTS (SELECT FROM channel_listings l
            WHERE l.channel_id=NULLIF($4::text,'')::uuid AND l.variant_id=v.id
              AND l.external_product_id<>'' AND l.external_variant_id<>''
              AND l.external_verified_at IS NOT NULL AND listing_identity_verified(l.id))
          AND NOT (COALESCE(p.catalog_metadata->>'weight_grams','') ~ '^[1-9][0-9]*$'
          AND COALESCE(p.catalog_metadata->>'length_mm','') ~ '^[1-9][0-9]*$'
          AND COALESCE(p.catalog_metadata->>'width_mm','') ~ '^[1-9][0-9]*$'
          AND COALESCE(p.catalog_metadata->>'height_mm','') ~ '^[1-9][0-9]*$') THEN 'HM_PACKAGE'
        END issue
        FROM hm_catalog_items h JOIN products p ON p.id=h.product_id JOIN product_variants v ON v.id=h.variant_id
        WHERE (h.product_id=$1::uuid OR v.product_id=$1::uuid)
          AND (v.product_id<>h.product_id OR (
            ($3::uuid[] IS NULL OR v.id=ANY($3))
            AND publication_selected(NULLIF($4::text,'')::uuid,v.product_id,v.id)
          ))
    ) SELECT variant_id::text,sku,issue FROM reviewed WHERE issue IS NOT NULL ORDER BY sku LIMIT 1`, productID, packages, selected, channelID).Scan(&issue.VariantID, &sku, &issue.Code)
	if err == pgx.ErrNoRows {
		return Issue{}, nil
	}
	if err != nil {
		return Issue{}, err
	}
	switch issue.Code {
	case "HM_DEMO_ONLY":
		issue.Field, issue.Message = "channel_id", "Kho demo chỉ kết nối hai kênh mô phỏng A và B."
	case "HM_IDENTITY":
		issue.Field, issue.Message = "sku", "Đối chiếu lại sản phẩm, mã SKU và biến thể FREE với danh mục H&M."
	case "HM_PRICE":
		issue.Field, issue.Message = "price_minor", "Kiểm tra giá bán bằng VND trước khi đăng."
	case "HM_COLOR_IMAGE":
		issue.Field, issue.Message = "media", "Bổ sung ảnh đúng màu hoặc đúng biến thể."
	case "HM_PACKAGE":
		issue.Field, issue.Message = "weight_grams", "Nhập cân nặng (g) và ba kích thước đóng gói (mm) đã đo trong Thông tin sản phẩm."
	}
	issue.Message = sku + " · " + issue.Message
	return issue, nil
}

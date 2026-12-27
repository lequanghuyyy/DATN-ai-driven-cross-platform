package publications

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/tiki"
)

func (s *Service) WithTikiConfig(cfg config.TikiConfig) *Service {
	s.tikiEnabled, s.tikiSeller, s.tikiCredentials = cfg.Enabled, cfg.ExpectedSellerID, tiki.CredentialFingerprint(cfg)
	s.tikiInventoryWrite = cfg.InventoryWriteEnabled
	s.tikiMediaPublicURL = cfg.MediaPublicURL
	s.tikiProductWrite = cfg.Enabled && cfg.WriteEnabled && cfg.ProductWriteEnabled
	return s
}

func (s *Service) tikiPreflight(ctx context.Context, q queryer, productID string, input ActionInput, result Preview) (Preview, error) {
	result.Supported, result.Ready = false, false
	var shops int
	if err := q.QueryRow(ctx, `SELECT count(*) FROM shops`).Scan(&shops); err != nil {
		return Preview{}, err
	}
	if shops != 1 {
		return Preview{}, ErrInvalid
	}
	var connected bool
	if err := q.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM channels c
		JOIN tiki_connections t ON t.channel_id=c.id AND t.shop_id=c.shop_id
		WHERE c.id=$1::uuid AND c.code='tiki' AND c.environment='production' AND c.status='connected'
		AND t.status='connected' AND t.seller_id=$2 AND t.credential_fingerprint=$3
		AND (SELECT count(*) FROM shops)=1)`, input.ChannelID, s.tikiSeller, s.tikiCredentials).Scan(&connected); err != nil {
		return Preview{}, err
	}
	if !s.tikiEnabled || !connected {
		result.addIssue("TIKI_CONNECTION_NOT_VERIFIED", "Cần một Core shop và kết nối Tiki đúng seller/credentials/environment hiện hành.", "channel_id")
	}
	spec := input.TikiSpec
	if spec == nil {
		var raw []byte
		err := q.QueryRow(ctx, `SELECT configuration->'tiki_spec' FROM channel_product_publications
			WHERE channel_id=$1::uuid AND product_id=$2::uuid`, input.ChannelID, productID).Scan(&raw)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return Preview{}, err
		}
		if len(raw) > 0 && string(raw) != "null" && json.Unmarshal(raw, &spec) != nil {
			return Preview{}, ErrInvalid
		}
	}
	spec = tiki.WithOctoflowDefaults(spec)
	if !tiki.ValidPublicationSpec(spec) {
		return Preview{}, ErrInvalid
	}
	core := tiki.PublicationProjection{Variants: []tiki.PublicationVariant{}}
	var catalog []byte
	if err := q.QueryRow(ctx, `SELECT name,COALESCE(description,''),currency,catalog_metadata FROM products WHERE id=$1::uuid`, productID).
		Scan(&core.Name, &core.Description, &core.Currency, &catalog); err != nil {
		return Preview{}, err
	}
	if json.Unmarshal(catalog, &core.PublicationCatalogFields) != nil {
		return Preview{}, ErrInvalid
	}
	if strings.TrimSpace(core.Description) == "" {
		core.Description = core.ShortDescription
	}
	rows, err := q.Query(ctx, `SELECT v.sku,
		CASE WHEN cp.override_amount IS NOT NULL AND cp.currency<>p.currency THEN ''
			ELSE COALESCE(cp.override_amount::text,v.price_minor::text,'') END,
		CASE WHEN cp.override_amount IS NOT NULL THEN 'channel_override' ELSE 'core' END,
		COALESCE(v.color,''),COALESCE(v.size,'')
		FROM product_variants v JOIN products p ON p.id=v.product_id
		LEFT JOIN channel_variant_prices cp ON cp.channel_id=$2::uuid AND cp.variant_id=v.id
		WHERE v.product_id=$1::uuid AND v.is_active AND publication_selected($2,v.product_id,v.id) ORDER BY v.sku,v.id`, productID, input.ChannelID)
	if err != nil {
		return Preview{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var variant tiki.PublicationVariant
		if err := rows.Scan(&variant.SKU, &variant.Price, &variant.Source, &variant.Color, &variant.Size); err != nil {
			return Preview{}, err
		}
		// PostgreSQL numeric scale is not a fractional price when all decimal places are zero.
		variant.Price = normalizeTikiPrice(variant.Price)
		core.Variants = append(core.Variants, variant)
	}
	if err := rows.Err(); err != nil {
		return Preview{}, err
	}
	rows.Close()
	mediaRows, err := q.Query(ctx, `SELECT m.id::text,m.sha256,m.mime_type,m.image_data,COALESCE(m.color_code,''),COALESCE(m.variant_id::text,'') FROM product_media m
		WHERE m.product_id=$1::uuid AND (m.variant_id IS NULL OR m.variant_id IN (SELECT id FROM product_variants WHERE product_id=$1::uuid AND is_active AND publication_selected($2,product_id,id)))
        AND (m.color_code IS NULL OR EXISTS (SELECT FROM product_variants v WHERE v.product_id=m.product_id
            AND v.color=m.color_code AND publication_selected($2,m.product_id,v.id)))
		ORDER BY (m.variant_id IS NULL AND m.color_code IS NULL) DESC,m.is_primary DESC,m.position,m.id LIMIT 12`, productID, input.ChannelID)
	if err != nil {
		return Preview{}, err
	}
	usableImages := 0
	for mediaRows.Next() {
		var image tiki.PublicationMedia
		var data []byte
		if err := mediaRows.Scan(&image.ID, &image.SHA256, &image.MimeType, &data, &image.ColorCode, &image.VariantID); err != nil {
			mediaRows.Close()
			return Preview{}, err
		}
		core.Media = append(core.Media, image)
		if tiki.UsableCoreImage(image.MimeType, data) {
			usableImages++
		}
	}
	mediaErr := mediaRows.Err()
	mediaRows.Close()
	if mediaErr != nil {
		return Preview{}, mediaErr
	}
	result.TikiProduct = &core
	if input.AutoPublish && !s.tikiInventoryWrite {
		result.addIssue("TIKI_INVENTORY_WRITE_DISABLED", "Bật đồng bộ tồn Tiki để tự mở bán sau khi duyệt.", "operation")
	}
	issues := tiki.PublicationIssues(spec, core, string(input.Operation))
	if input.Operation == OperationDraft && spec != nil && len(spec.ImageURLs) == 0 && len(core.Media) > 0 {
		if err := tiki.CheckCoreMediaGateway(ctx, s.tikiMediaPublicURL); err != nil {
			result.addIssue("TIKI_CORE_MEDIA_GATEWAY_UNREACHABLE", "Ảnh sản phẩm đã có trong OctoFlow, nhưng cổng HTTPS phục vụ ảnh chưa được cấu hình hoặc không truy cập được. Cập nhật cổng ảnh hoặc mở mục Ảnh Tiki và nhập liên kết HTTPS thay thế.", "image_urls")
		}
	}
	if s.tikiProductWrite && input.Operation == OperationDraft {
		issues = tiki.CreateIssues(spec, core)
		if spec != nil && len(spec.ImageURLs) == 0 && len(core.Media) > 0 && usableImages == 0 {
			result.addIssue("TIKI_MEDIA_IMAGE_INVALID", "Không thể chuẩn bị hoặc tự resize ảnh cho Tiki. Thêm ảnh JPG/PNG hợp lệ khác trong Thông tin sản phẩm.", "image_urls")
		}
		result.Supported = true
		retryID := ""
		if input.RetryRequestID != "" {
			eligible, err := tikiRetryEligible(ctx, q, productID, input.ChannelID, input.RetryRequestID)
			if err != nil {
				return Preview{}, err
			}
			if eligible {
				retryID = input.RetryRequestID
				result.RetryRequestID = retryID
			} else {
				result.addIssue("TIKI_RETRY_NOT_AVAILABLE", "Lần gửi đã thay đổi hoặc đang được theo dõi. Tải lại trạng thái trước khi tiếp tục.", "operation")
			}
		}
		var exists bool
		if err := q.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tiki_publication_deliveries WHERE channel_id=$1::uuid AND product_id=$2::uuid AND payload->>'operation'='draft' AND superseded_by_request_id IS NULL AND request_id IS DISTINCT FROM NULLIF($3,'')::uuid AND (sent_at IS NOT NULL OR state NOT IN ('failed','superseded')) AND NOT (state='failed' AND COALESCE(payload->>'create_outcome','')='rejected')) OR EXISTS(SELECT 1 FROM channel_listings l JOIN product_variants v ON v.id=l.variant_id WHERE l.channel_id=$1::uuid AND v.product_id=$2::uuid)`, input.ChannelID, productID, retryID).Scan(&exists); err != nil {
			return Preview{}, err
		}
		if exists {
			result.addIssue("TIKI_CREATE_ALREADY_REQUESTED", "Đã có yêu cầu tạo hoặc mapping; xem tracking/lịch sử trước khi tiếp tục.", "operation")
		}
	}
	if s.tikiProductWrite && (input.Operation == OperationPublish || input.Operation == OperationUnpublish) {
		issues = nil
		result.Supported = true
		var eligible bool
		if err := q.QueryRow(ctx, `SELECT count(*)=$3 AND count(*)>0 AND bool_and(l.external_verified_at IS NOT NULL AND l.allocation_state='excluded' AND m.scope_generation=t.generation AND m.scope_verified_at IS NOT NULL AND m.stock_baseline=0 AND m.active IS NOT NULL)
		 FROM channel_listings l JOIN product_variants v ON v.id=l.variant_id JOIN tiki_listing_metadata m ON m.listing_id=l.id JOIN tiki_connections t ON t.channel_id=l.channel_id
		 WHERE l.channel_id=$1::uuid AND v.product_id=$2::uuid AND v.is_active AND publication_selected($1,v.product_id,v.id)`, input.ChannelID, productID, len(core.Variants)).Scan(&eligible); err != nil {
			return Preview{}, err
		}
		if !eligible {
			result.addIssue("TIKI_ACTIVE_REQUIRES_ZERO_EXCLUDED", "Tất cả SKU cần được xác minh kho, tồn remote bằng 0 và đang ngoài phân bổ.", "operation")
		}
	}
	for _, issue := range issues {
		result.addIssue(issue.Code, issue.Message, issue.Field)
	}
	result.Ready = result.Supported && len(result.Issues) == 0
	return result, nil
}

func (s *Service) enqueueTiki(ctx context.Context, tx pgx.Tx, id, product string, input ActionInput, preview Preview) error {
	spec := input.TikiSpec
	if spec == nil && input.Operation == OperationDraft {
		var raw []byte
		if err := tx.QueryRow(ctx, `SELECT configuration->'tiki_spec' FROM channel_product_publications WHERE channel_id=$1::uuid AND product_id=$2::uuid`, input.ChannelID, product).Scan(&raw); err != nil {
			return err
		}
		if json.Unmarshal(raw, &spec) != nil {
			return ErrInvalid
		}
	}
	payload := tiki.DeliveryPayload{AutoPublish: input.AutoPublish, Operation: string(input.Operation), Spec: tiki.WithOctoflowDefaults(spec), Core: *preview.TikiProduct, ProductVersion: input.ExpectedProductVersion, RetryOfRequestID: input.RetryRequestID}
	if input.Operation == OperationPublish || input.Operation == OperationUnpublish {
		rows, err := tx.Query(ctx, `SELECT v.sku,l.external_product_id,m.tiki_sku,m.warehouse_id FROM channel_listings l JOIN product_variants v ON v.id=l.variant_id JOIN tiki_listing_metadata m ON m.listing_id=l.id WHERE l.channel_id=$1::uuid AND v.product_id=$2::uuid AND v.is_active AND publication_selected($1,v.product_id,v.id) ORDER BY v.sku,v.id`, input.ChannelID, product)
		if err != nil {
			return err
		}
		defer rows.Close()
		warehouse := ""
		for rows.Next() {
			var remote tiki.PublicationRemoteVariant
			var scope string
			if err := rows.Scan(&remote.OriginalSKU, &remote.ProductID, &remote.SKU, &scope); err != nil {
				return err
			}
			if warehouse != "" && warehouse != scope {
				return ErrInvalid
			}
			warehouse = scope
			payload.RemoteVariants = append(payload.RemoteVariants, remote)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		rows.Close()
		if len(payload.RemoteVariants) == 0 || len(payload.RemoteVariants) != len(payload.Core.Variants) {
			return ErrInvalid
		}
		payload.RemoteProductID, payload.RemoteSKU = payload.RemoteVariants[0].ProductID, payload.RemoteVariants[0].SKU
		payload.Spec = &tiki.PublicationSpec{WarehouseIDs: []string{warehouse}}
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO tiki_publication_deliveries(request_id,channel_id,product_id,generation,credential_fingerprint,payload)
	 SELECT $1::uuid,channel_id,$2::uuid,generation,credential_fingerprint,$3::jsonb FROM tiki_connections WHERE channel_id=$4::uuid AND status='connected'`, id, product, raw, input.ChannelID)
	return err
}

func normalizeTikiPrice(value string) string {
	for i := 0; i < len(value); i++ {
		if value[i] != '.' {
			continue
		}
		for _, digit := range value[i+1:] {
			if digit != '0' {
				return value
			}
		}
		return value[:i]
	}
	return value
}

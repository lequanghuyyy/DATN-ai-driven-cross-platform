package publicationworkflows

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/hmcatalog"
	"net"
	"net/url"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/ebay"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/publications"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/tiki"
)

type previewVariant struct {
	id, sku, color, size string
	active               bool
	productActive        bool
	hasBalance           bool
	onHand               int64
	reserved             int64
	safetyBuffer         int64
	coreVersion          int64
	allocationRevision   int64
	issues               []Blocker
}

type previewChannel struct {
	id, code, name, environment, status string
	shopifyConnection                   bool
	ebayConnection, ebayEnvironment     string
	ebayMarketplace                     string
	ebayScopes                          []string
	wooConnection, wooEnvironment       string
	productWrite, publicationWrite      string
}

type previewListing struct {
	id, channelID, channelCode, externalSKU string
	listed, participating                   bool
	allocationState, quantityBasis          string
	externalProduct, externalOffer          string
	externalListing                         string
	hasExternalID, verified, channelReady   bool
	target                                  pgtype.Int8
}

// Preview is read-only by construction. It never calls PreviewAllocation or StartAllocation:
// both persist plans and advance allocation revisions. The projection mirrors those rules so a
// seller can confirm the exact split before anything is written.
func (s *Service) Preview(ctx context.Context, productID string, input PreviewInput) (Preview, error) {
	if s == nil || s.pool == nil {
		return Preview{}, ErrUnavailable
	}
	input = normalizeSelection(input)
	productID = strings.ToLower(strings.TrimSpace(productID))
	if !validProductID(productID) || input.ExpectedProductVersion <= 0 || len(input.VariantIDs) == 0 || len(input.VariantIDs) > 100 ||
		len(input.Channels) == 0 || len(input.Channels) > 3 {
		return Preview{}, ErrInvalid
	}
	selectedVariants := make(map[string]bool, len(input.VariantIDs))
	variantIDs := make([]string, 0, len(input.VariantIDs))
	for _, id := range input.VariantIDs {
		id = strings.ToLower(strings.TrimSpace(id))
		if !uuidPattern.MatchString(id) || selectedVariants[id] {
			return Preview{}, ErrInvalid
		}
		selectedVariants[id] = true
		variantIDs = append(variantIDs, id)
	}
	input.VariantIDs = variantIDs
	selectedChannels := make(map[string]bool, len(input.Channels))
	channels := make([]ChannelSelection, 0, len(input.Channels))
	for _, selection := range input.Channels {
		selection.ChannelID = strings.ToLower(strings.TrimSpace(selection.ChannelID))
		selection.PublicationID = strings.TrimSpace(selection.PublicationID)
		if !uuidPattern.MatchString(selection.ChannelID) || selectedChannels[selection.ChannelID] {
			return Preview{}, ErrInvalid
		}
		selectedChannels[selection.ChannelID] = true
		channels = append(channels, selection)
	}
	sort.Slice(channels, func(i, j int) bool { return channels[i].ChannelID < channels[j].ChannelID })
	input.Channels = channels

	preview := Preview{ProductID: productID, ProductVersion: input.ExpectedProductVersion,
		SelectedVariantIDs: append([]string{}, input.VariantIDs...), Channels: []ChannelPreview{},
		Variants: []VariantPreview{}, Allocations: []VariantAllocation{}, Blockers: []Blocker{}}

	var status string
	var active bool
	err := s.pool.QueryRow(ctx, `SELECT name,currency,shopify_sync_version,status,is_active FROM products WHERE id=$1::uuid`, productID).
		Scan(&preview.ProductName, &preview.Currency, &preview.ProductVersion, &status, &active)
	if errors.Is(err, pgx.ErrNoRows) {
		return Preview{}, ErrNotFound
	}
	if err != nil {
		return Preview{}, err
	}
	if preview.ProductVersion != input.ExpectedProductVersion {
		return Preview{}, ErrStaleProductVersion
	}
	if status != "active" || !active {
		preview.Blockers = append(preview.Blockers, Blocker{Code: "PRODUCT_NOT_PUBLISHABLE", Message: "Sản phẩm phải đang kinh doanh trước khi đăng lên kênh."})
	}

	variants, err := s.loadPreviewVariants(ctx, productID)
	if err != nil {
		return Preview{}, err
	}
	ownedVariants := make(map[string]bool, len(variants))
	for _, variant := range variants {
		ownedVariants[variant.id] = true
	}
	for variantID := range selectedVariants {
		if !ownedVariants[variantID] {
			return Preview{}, ErrInvalid
		}
	}
	issue, err := hmcatalog.CheckSelection(ctx, s.pool, productID, input.VariantIDs)
	if err != nil {
		return Preview{}, err
	}
	if issue.Code != "" {
		preview.Blockers = append(preview.Blockers, Blocker{Code: issue.Code, Message: issue.Message, VariantID: issue.VariantID})
	}
	preview.Variants, preview.Blockers = mergeVariantPreview(preview.Blockers, variants, selectedVariants)

	selectedSKUs := make([]string, 0, len(selectedVariants))
	for _, v := range variants {
		if selectedVariants[v.id] {
			selectedSKUs = append(selectedSKUs, v.sku)
		}
	}
	channelPreviews, channelBlockers, err := s.loadPreviewChannels(ctx, productID, preview.ProductVersion, input.Channels, selectedSKUs)
	if err != nil {
		return Preview{}, err
	}
	preview.Channels, preview.Blockers = channelPreviews, append(preview.Blockers, channelBlockers...)
	for index := range preview.Channels {
		channel := &preview.Channels[index]
		channel.InventoryWriteEnabled = s.inventoryCapability != nil && s.inventoryCapability.InventoryWriteEnabled(ctx, channel.ChannelID)
		if !channel.InventoryWriteEnabled {
			blocker := Blocker{Code: "INVENTORY_WRITE_DISABLED", Message: "Kênh chưa sẵn sàng ghi tồn kho an toàn.", ChannelID: channel.ChannelID}
			channel.Issues = append(channel.Issues, blocker)
			preview.Blockers = append(preview.Blockers, blocker)
			channel.Ready = false
		}
	}

	publications, err := s.loadPublicationStates(ctx, productID)
	if err != nil {
		return Preview{}, err
	}
	listedChannels, err := s.loadListedChannels(ctx, input.VariantIDs)
	if err != nil {
		return Preview{}, err
	}

	readyChannels := make(map[string]bool, len(channelPreviews))
	channelCodes := make(map[string]string, len(channelPreviews))
	for _, channel := range channelPreviews {
		readyChannels[channel.ChannelID] = channel.Ready
		channelCodes[channel.ChannelID] = channel.ChannelCode
	}
	for index := range preview.Channels {
		channel := &preview.Channels[index]
		state, exists := publications[channel.ChannelID]
		channel.AlreadyListed = listedChannels[channel.ChannelID]
		if exists {
			channel.MappingState, channel.PublicationState = state[0], state[1]
		} else {
			channel.PublicationState = "not_exported"
		}
	}

	for _, variant := range variants {
		if !selectedVariants[variant.id] {
			continue
		}
		allocation, err := s.previewVariantAllocation(ctx, variant, input.Channels, channelCodes, readyChannels)
		if err != nil {
			return Preview{}, err
		}
		preview.Allocations = append(preview.Allocations, allocation)
		for _, issue := range allocation.Issues {
			preview.Blockers = append(preview.Blockers, Blocker{Code: issue, Message: allocationIssueMessage(issue), VariantID: variant.id})
		}
	}
	if !active || status != "active" {
		preview.Blockers = append(preview.Blockers, Blocker{Code: "PRODUCT_NOT_ACTIVE", Message: "Sản phẩm chưa ở trạng thái đang kinh doanh."})
	}

	preview.Blockers = dedupeBlockers(preview.Blockers)
	preview.CanStart = len(preview.Blockers) == 0
	for _, channel := range preview.Channels {
		if !channel.Ready {
			preview.CanStart = false
		}
	}
	for _, allocation := range preview.Allocations {
		if !allocation.CanExecute {
			preview.CanStart = false
		}
	}
	for _, variant := range preview.Variants {
		if variant.Selected && !variant.Sellable {
			preview.CanStart = false
		}
	}
	snapshot, err := json.Marshal(preview.Allocations)
	if err != nil {
		return Preview{}, err
	}
	preview.AllocationSnapshot = hashText(string(snapshot))
	return preview, nil
}

func (s *Service) loadPreviewVariants(ctx context.Context, productID string) ([]previewVariant, error) {
	rows, err := s.pool.Query(ctx, `SELECT v.id::text,v.sku,v.color,v.size,v.is_active,(p.status='active'),
		COALESCE(b.variant_id IS NOT NULL),COALESCE(b.on_hand,0),COALESCE(b.reserved,0),COALESCE(b.safety_buffer,0),COALESCE(b.version,0),COALESCE(s.current_revision,0)
		FROM product_variants v JOIN products p ON p.id=v.product_id
		LEFT JOIN inventory_balances b ON b.variant_id=v.id
		LEFT JOIN variant_allocation_state s ON s.variant_id=v.id
		WHERE v.product_id=$1::uuid ORDER BY v.sku,v.id`, productID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	variants := make([]previewVariant, 0)

	for rows.Next() {
		var item previewVariant
		if err := rows.Scan(&item.id, &item.sku, &item.color, &item.size, &item.active, &item.productActive,
			&item.hasBalance, &item.onHand, &item.reserved, &item.safetyBuffer, &item.coreVersion, &item.allocationRevision); err != nil {
			return nil, err
		}

		variants = append(variants, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return variants, nil
}

// mergeVariantPreview returns every variant so the seller can compare Core stock across the
// whole product, while only the selected variants contribute blocking issues.
func mergeVariantPreview(blockers []Blocker, variants []previewVariant, selected map[string]bool) ([]VariantPreview, []Blocker) {
	sort.Slice(variants, func(i, j int) bool {
		if variants[i].sku != variants[j].sku {
			return variants[i].sku < variants[j].sku
		}
		return variants[i].id < variants[j].id
	})
	rows := make([]VariantPreview, 0, len(variants))
	for _, variant := range variants {
		validBalance := validVariantBalance(variant)
		row := VariantPreview{VariantID: variant.id, SKU: variant.sku, Color: variant.color, Size: variant.size,
			OnHand: variant.onHand, Reserved: variant.reserved, SafetyBuffer: variant.safetyBuffer,
			CoreVersion: variant.coreVersion, AllocationRevision: variant.allocationRevision,
			Selected: selected[variant.id], Issues: []Blocker{}}
		if !variant.active || !variant.productActive {
			row.Issues = append(row.Issues, Blocker{Code: "CORE_VARIANT_INACTIVE",
				Message: "Mẫu mã hoặc sản phẩm đang ngừng kinh doanh.", VariantID: variant.id})
		}
		if !validBalance {
			row.Issues = append(row.Issues, Blocker{Code: "CORE_BALANCE_INVALID",
				Message: "Tồn kho Core không hợp lệ; không thể tính phân bổ an toàn.", VariantID: variant.id})
		} else {
			row.AvailableToSell = variant.onHand - variant.reserved - variant.safetyBuffer
		}
		row.Sellable = variant.active && variant.productActive && validBalance
		rows = append(rows, row)
		if row.Selected {
			blockers = append(blockers, row.Issues...)
		}
	}
	return rows, blockers
}

func validVariantBalance(variant previewVariant) bool {
	return variant.hasBalance && variant.coreVersion > 0 && variant.onHand >= 0 && variant.reserved >= 0 &&
		variant.safetyBuffer >= 0 && variant.reserved <= variant.onHand && variant.safetyBuffer <= variant.onHand-variant.reserved
}

func (s *Service) loadPreviewChannels(ctx context.Context, productID string, productVersion int64, selections []ChannelSelection, allSKUs []string) ([]ChannelPreview, []Blocker, error) {
	previews := make([]ChannelPreview, 0, len(selections))
	blockers := make([]Blocker, 0)
	for _, selection := range selections {
		channel, err := s.loadPreviewChannel(ctx, selection.ChannelID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil, ErrNotFound
		}
		if err != nil {
			return nil, nil, err
		}
		if (channel.code != "tiki" && selection.TikiSpec != nil) || !tiki.ValidPublicationSpec(selection.TikiSpec) {
			return nil, nil, ErrInvalid
		}
		preview := ChannelPreview{ChannelID: channel.id, ChannelCode: channel.code, ChannelName: channel.name,
			Environment: channel.environment, ChannelStatus: channel.status, PublicationID: selection.PublicationID,
			EbaySpec: selection.EbaySpec, TikiSpec: selection.TikiSpec, Issues: []Blocker{}}
		add := func(code, message string) {
			preview.Issues = append(preview.Issues, Blocker{Code: code, Message: message, ChannelID: channel.id})
			blockers = append(blockers, Blocker{Code: code, Message: message, ChannelID: channel.id})
		}
		if channel.status != "connected" {
			add("CHANNEL_NOT_CONNECTED", "Kênh chưa kết nối hoặc chưa được xác minh.")
		}
		if channel.code == "shopify" || channel.code == "woocommerce" || channel.code == "lazada" || channel.code == "tiki" {
			var allowed bool
			if err := s.pool.QueryRow(ctx, `SELECT onboarding_product_write_allowed($1::uuid,$2::uuid) OR onboarding_first_draft($1,$2)`, channel.id, productID).Scan(&allowed); err != nil {
				return nil, nil, err
			}
			if !allowed {
				add("ONBOARDING_WRITE_BLOCKED", "Kênh chưa cho phép ghi tất cả SKU của sản phẩm. Kiểm tra phê duyệt liên kết trong thẻ Đối chiếu sản phẩm.")
			}
		}
		switch channel.code {
		case "tiki":
			add("TIKI_ASYNC_APPROVAL_REQUIRED", "Tạo và theo dõi yêu cầu Tiki trong wizard chung; sau khi duyệt, xác nhận bật bán rồi áp dụng phân bổ đa kênh.")
			if s.shopify == nil {
				add("TIKI_PUBLICATION_UNAVAILABLE", "Dịch vụ publication chung chưa được cấu hình.")
				break
			}
			preflight, err := s.shopify.Preview(ctx, productID, publications.ActionInput{
				ChannelID: channel.id, ExpectedProductVersion: productVersion,
				Operation: publications.OperationDraft, TikiSpec: selection.TikiSpec,
			})
			if err != nil {
				return nil, nil, err
			}
			preview.TikiProduct = preflight.TikiProduct
			preview.ConnectionVerified = channel.status == "connected"
			for _, issue := range preflight.Issues {
				add(issue.Code, issue.Message)
				if issue.Code == "TIKI_CONNECTION_NOT_VERIFIED" {
					preview.ConnectionVerified = false
				}
			}
		case "shopify":
			if !s.shopify.ShopifyPublishingEnabled() {
				add("SHOPIFY_PUBLICATION_WRITE_DISABLED", "Máy chủ đang tắt quyền tạo nháp, đăng bán hoặc chuẩn bị tồn Shopify.")
			}
			preview.ConnectionVerified = channel.shopifyConnection && channel.environment == "sandbox"
			if !preview.ConnectionVerified {
				add("SHOPIFY_CONNECTION_NOT_VERIFIED", "Chưa xác minh cửa hàng Shopify thử nghiệm.")
			}
			if channel.productWrite != "VERIFIED" {
				add("SHOPIFY_PRODUCT_WRITE_SCOPE_MISSING", "Cửa hàng chưa cấp quyền tạo sản phẩm (write_products).")
			}
			if channel.publicationWrite != "VERIFIED" && channel.publicationWrite != "GRANTED_UNTESTED" {
				add("SHOPIFY_PUBLICATION_SCOPE_MISSING", "Cửa hàng chưa cấp quyền write_publications.")
			}
			if !strings.HasPrefix(selection.PublicationID, "gid://shopify/Publication/") {
				add("SHOPIFY_PUBLICATION_REQUIRED", "Chọn nơi khách mua hàng trên Shopify.")
			}
		case "ebay":
			lifecycleReady := s.ebay != nil && s.ebay.Config.Enabled && s.ebay.Config.ProductPublishEnabled &&
				s.ebay.Config.AppEnvironment != "production"
			preview.ConnectionVerified = lifecycleReady && channel.ebayConnection == "connected" && channel.ebayEnvironment == "sandbox" &&
				channel.ebayMarketplace == strings.ToUpper(s.ebay.Config.MarketplaceID) &&
				containsString(channel.ebayScopes, "https://api.ebay.com/oauth/api_scope/sell.inventory")
			if !preview.ConnectionVerified {
				add("EBAY_CONNECTION_NOT_VERIFIED", "Tài khoản eBay chưa kết nối, chưa bật ghi sản phẩm, hoặc thiếu quyền sell.inventory.")
			}
			if selection.EbaySpec == nil {
				add("EBAY_SPEC_REQUIRED", "Bổ sung danh mục, địa điểm, chính sách và giá eBay cho từng SKU.")
			} else if err := validateEbaySpec(*selection.EbaySpec, allSKUs); err != nil {
				add("EBAY_SPEC_INCOMPLETE", "Thông tin bắt buộc của eBay chưa đầy đủ. "+err.Error())
			}
		case "woocommerce":
			lifecycleReady := s.woo != nil && s.woo.Config.Enabled && s.woo.Config.ProductWriteEnabled && s.woo.Config.InventoryWriteEnabled &&
				s.woo.Config.AppEnvironment != "production"
			preview.ConnectionVerified = lifecycleReady && channel.wooConnection == "connected" && channel.wooEnvironment == "development"
			if !preview.ConnectionVerified {
				add("WOOCOMMERCE_CONNECTION_NOT_VERIFIED", "Cửa hàng WooCommerce chưa kết nối, chưa bật ghi sản phẩm và tồn kho, hoặc chưa được xác minh.")
			}
		default:
			add("CHANNEL_OPERATION_UNSUPPORTED", "Kênh này chưa hỗ trợ đăng sản phẩm theo quy trình nhiều kênh.")
		}
		preview.Ready = len(preview.Issues) == 0
		previews = append(previews, preview)
	}
	return previews, blockers, nil
}

func (s *Service) loadPreviewChannel(ctx context.Context, channelID string) (previewChannel, error) {
	var channel previewChannel
	err := s.pool.QueryRow(ctx, `SELECT c.id::text,c.code,c.name,c.environment,c.status,
		COALESCE(sc.id IS NOT NULL,false),
		COALESCE(ec.connection_status,''),COALESCE(ec.environment,''),COALESCE(ec.marketplace_id,''),COALESCE(ec.granted_scopes,ARRAY[]::text[]),
		COALESCE(wc.connection_status,''),COALESCE(wc.environment,''),
		COALESCE((SELECT cap.verification_status FROM shopify_api_capabilities cap
			JOIN shopify_api_verification_runs run ON run.id=cap.run_id
			WHERE run.channel_id=c.id AND cap.capability_key='product_write'
			ORDER BY run.verified_at DESC,run.created_at DESC LIMIT 1),''),
		COALESCE((SELECT cap.verification_status FROM shopify_api_capabilities cap
			JOIN shopify_api_verification_runs run ON run.id=cap.run_id
			WHERE run.channel_id=c.id AND cap.capability_key='publication_write'
			ORDER BY run.verified_at DESC,run.created_at DESC LIMIT 1),'')
		FROM channels c
		LEFT JOIN shopify_connections sc ON sc.channel_id=c.id
		LEFT JOIN ebay_connections ec ON ec.channel_id=c.id
		LEFT JOIN woocommerce_connections wc ON wc.channel_id=c.id
		WHERE c.id=$1::uuid`, channelID).Scan(&channel.id, &channel.code, &channel.name, &channel.environment, &channel.status,
		&channel.shopifyConnection, &channel.ebayConnection, &channel.ebayEnvironment, &channel.ebayMarketplace, &channel.ebayScopes,
		&channel.wooConnection, &channel.wooEnvironment, &channel.productWrite, &channel.publicationWrite)
	return channel, err
}

func (s *Service) loadPublicationStates(ctx context.Context, productID string) (map[string][2]string, error) {
	rows, err := s.pool.Query(ctx, `SELECT channel_id::text,publication_state,mapping_state FROM channel_product_publications WHERE product_id=$1::uuid
		UNION ALL SELECT channel_id::text,publication_state,mapping_state FROM ebay_product_publications WHERE product_id=$1::uuid
		UNION ALL SELECT channel_id::text,publication_state,mapping_state FROM woocommerce_product_publications WHERE product_id=$1::uuid`, productID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[string][2]string{}
	for rows.Next() {
		var channelID, publication, mapping string
		if err := rows.Scan(&channelID, &publication, &mapping); err != nil {
			return nil, err
		}
		result[channelID] = [2]string{mapping, publication}
	}
	return result, rows.Err()
}

func (s *Service) loadListedChannels(ctx context.Context, variantIDs []string) (map[string]bool, error) {
	rows, err := s.pool.Query(ctx, `SELECT channel_id::text,count(*)=cardinality($1::uuid[]) AND bool_and(listed) FROM channel_listings
		WHERE variant_id=ANY($1::uuid[]) GROUP BY channel_id`, variantIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[string]bool{}
	for rows.Next() {
		var channelID string
		var listed bool
		if err := rows.Scan(&channelID, &listed); err != nil {
			return nil, err
		}
		result[channelID] = listed
	}
	return result, rows.Err()
}

func (s *Service) loadVariantListings(ctx context.Context, variantID string) ([]previewListing, error) {
	rows, err := s.pool.Query(ctx, `SELECT l.id::text,l.channel_id::text,c.code,COALESCE(l.external_sku,''),
		COALESCE(l.listed,false),COALESCE(l.allocation_state,'excluded'),COALESCE(l.quantity_basis,''),
		COALESCE(l.external_product_id,''),COALESCE(l.external_offer_id,''),COALESCE(l.external_listing_id,''),
		(l.external_verified_at IS NOT NULL),COALESCE(c.status,'')='connected',l.target_quantity
		FROM channel_listings l JOIN channels c ON c.id=l.channel_id WHERE l.variant_id=$1::uuid
		AND NOT (c.environment='simulated' AND c.code IN ('hm-demo-a','hm-demo-b')
			AND legacy_hm_first_publication(l.variant_id,NULL))
		ORDER BY c.code,l.id`, variantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	listings := make([]previewListing, 0)
	for rows.Next() {
		var item previewListing
		if err := rows.Scan(&item.id, &item.channelID, &item.channelCode, &item.externalSKU,
			&item.listed, &item.allocationState, &item.quantityBasis,
			&item.externalProduct, &item.externalOffer, &item.externalListing,
			&item.verified, &item.channelReady, &item.target); err != nil {
			return nil, err
		}
		item.participating = item.listed && item.allocationState == "participating"
		item.hasExternalID = item.externalProduct != "" || item.externalOffer != "" || item.externalListing != ""
		listings = append(listings, item)
	}
	return listings, rows.Err()
}

func (s *Service) previewVariantAllocation(ctx context.Context, variant previewVariant, selections []ChannelSelection, channelCodes map[string]string, readyChannels map[string]bool) (VariantAllocation, error) {
	allocation := VariantAllocation{VariantID: variant.id, SKU: variant.sku, Items: []AllocationItem{}, Issues: []string{}, Weights: map[string]int64{}}
	validBalance := validVariantBalance(variant)
	if !variant.active || !variant.productActive {
		allocation.Issues = append(allocation.Issues, "CORE_VARIANT_INACTIVE")
	}
	if !validBalance {
		allocation.Issues = append(allocation.Issues, "CORE_BALANCE_INVALID")
	} else {
		allocation.AvailableToSell = variant.onHand - variant.reserved - variant.safetyBuffer
	}
	listings, err := s.loadVariantListings(ctx, variant.id)
	if err != nil {
		return VariantAllocation{}, err
	}
	byChannel := make(map[string]previewListing, len(listings))
	for _, listing := range listings {
		// A different pending join or withdrawal is not a confirmed participant.
		// Let it settle before taking a new snapshot.
		if listing.allocationState == "joining" || listing.allocationState == "leaving" {
			allocation.Issues = appendUnique(allocation.Issues, "ALLOCATION_MEMBERSHIP_PENDING")
		}
		byChannel[listing.channelID] = listing
	}
	selected := make(map[string]bool, len(selections))
	participants := make([]syncing.AllocationListing, 0, len(listings)+len(selections))
	items := make([]AllocationItem, 0, len(listings)+len(selections))
	seen := make(map[string]bool, len(listings)+len(selections))
	for _, selection := range selections {
		selected[selection.ChannelID] = true
		listing, exists := byChannel[selection.ChannelID]
		item := AllocationItem{ChannelID: selection.ChannelID, ChannelCode: channelCodes[selection.ChannelID],
			ExternalSKU: variant.sku, Existing: exists, Selected: true, Eligible: true, Issues: []string{}}
		if exists {
			item.ListingID = listing.id
			if item.ChannelCode == "" {
				item.ChannelCode = listing.channelCode
			}
			item.AlreadyListed = listing.listed
			item.Participating = listing.participating
			item.CurrentTarget = nullableInt64(listing.target)
			item.ExternalSKU = listing.externalSKU
			if !listing.channelReady {
				item.Eligible = false
				item.Issues = append(item.Issues, "CHANNEL_UNAVAILABLE")
			}
			if !listing.hasExternalID || !listing.verified {
				item.RequiredChanges = appendUnique(item.RequiredChanges, "VERIFY_MAPPING")
			}
			if !listing.listed {
				item.RequiredChanges = appendUnique(item.RequiredChanges, "PUBLISH")
			}
			item.RequiredChanges = appendUnique(item.RequiredChanges, "JOIN_ALLOCATION")
		} else {
			// The listing row does not exist yet; the workflow creates it through the
			// connector's own draft/publish path. QuotaPolicy only needs a unique id and
			// the real channel code, both of which are stable before the row exists.
			item.ListingID = fmt.Sprintf("new:%s:%s", selection.ChannelID, variant.id)
			item.RequiredChanges = append(item.RequiredChanges, "CREATE_DRAFT", "PUBLISH", "JOIN_ALLOCATION")
		}
		if item.ChannelCode == "" || !readyChannels[selection.ChannelID] || s.inventoryCapability == nil || !s.inventoryCapability.InventoryWriteEnabled(ctx, selection.ChannelID) {
			item.Eligible = false
			if s.inventoryCapability == nil || !s.inventoryCapability.InventoryWriteEnabled(ctx, selection.ChannelID) {
				item.Issues = appendUnique(item.Issues, "INVENTORY_WRITE_DISABLED")
			} else {
				item.Issues = appendUnique(item.Issues, "CHANNEL_NOT_READY")
			}
		}
		if !variant.active || !variant.productActive {
			item.Eligible = false
		}
		seen[item.ListingID] = true
		participants = append(participants, syncing.AllocationListing{ID: item.ListingID, ChannelCode: item.ChannelCode})
		items = append(items, item)
	}
	for _, listing := range listings {
		if selected[listing.channelID] || !listing.participating || seen[listing.id] {
			continue
		}
		// Already-listed channels still rebalance: the confirmation must show the target
		// each of them keeps or receives, not only the newly selected three.
		item := AllocationItem{ListingID: listing.id, ChannelID: listing.channelID, ChannelCode: listing.channelCode,
			ExternalSKU: listing.externalSKU, Existing: true, AlreadyListed: listing.listed, Participating: true,
			Eligible:      listing.hasExternalID && listing.verified && listing.channelReady && s.inventoryCapability != nil && s.inventoryCapability.InventoryWriteEnabled(ctx, listing.channelID),
			CurrentTarget: nullableInt64(listing.target), RequiredChanges: []string{"REBALANCE"}, Issues: []string{}}
		if !listing.channelReady {
			item.Issues = append(item.Issues, "CHANNEL_UNAVAILABLE")
		}
		if s.inventoryCapability == nil || !s.inventoryCapability.InventoryWriteEnabled(ctx, listing.channelID) {
			item.Issues = appendUnique(item.Issues, "INVENTORY_WRITE_DISABLED")
		}
		if !listing.hasExternalID || !listing.verified {
			item.Issues = appendUnique(item.Issues, "MAPPING_INVALID")
		}
		participants = append(participants, syncing.AllocationListing{ID: item.ListingID, ChannelCode: item.ChannelCode})
		items = append(items, item)
	}
	policy, err := syncing.PolicyForVariant(ctx, s.pool, variant.id, s.policy)
	if err != nil {
		allocation.Issues = appendUnique(allocation.Issues, "ALLOCATION_POLICY_UNAVAILABLE")
		allocation.CanExecute = false
		allocation.Items = items
		return allocation, nil
	}
	if validBalance {
		var version int64
		err = s.pool.QueryRow(ctx, `SELECT core_version,pos_revision,default_shared,available_online
            FROM variant_publication_stock WHERE variant_id=$1::uuid`, variant.id).Scan(
			&version, &allocation.POSRevision, &allocation.DefaultShared, &allocation.AvailableOnline)
		if err != nil {
			return VariantAllocation{}, err
		}
		if version != variant.coreVersion {
			return VariantAllocation{}, ErrConflict
		}
		if allocation.DefaultShared {
			policy = policy.WithShared(true)
		}
	}
	allocation.Weights = policy.Weights()
	allocation.PolicyType = policy.Type()
	targets, err := policy.Allocate(allocation.AvailableOnline, participants)
	if err != nil {
		if errors.Is(err, syncing.ErrValidation) {
			allocation.Issues = appendUnique(allocation.Issues, "ALLOCATION_TARGET_UNAVAILABLE")
			allocation.CanExecute = false
			allocation.Items = items
			return allocation, nil
		}
		return VariantAllocation{}, err
	}
	canExecute := validBalance && variant.active && variant.productActive
	for index := range items {
		item := &items[index]
		if !item.Eligible {
			canExecute = false
		}
		item.ProposedTarget = targets[item.ListingID]
		if item.CurrentTarget != nil {
			delta := item.ProposedTarget - *item.CurrentTarget
			item.Delta = &delta
			switch {
			case delta > 0:
				item.Change = "increase"
			case delta < 0:
				item.Change = "decrease"
			default:
				item.Change = "unchanged"
			}
		} else {
			item.Change = "unknown"
		}
		if len(item.Issues) > 0 {
			for _, issue := range item.Issues {
				allocation.Issues = appendUnique(allocation.Issues, issue)
			}
		}
	}
	allocation.Items = items
	allocation.Issues = sortedUnique(allocation.Issues)
	allocation.CanExecute = canExecute && len(allocation.Issues) == 0
	return allocation, nil
}

func validateEbaySpec(spec ebay.EbayProductSpec, skus []string) error {
	if strings.TrimSpace(spec.CategoryID) == "" || strings.TrimSpace(spec.MerchantLocationKey) == "" ||
		strings.TrimSpace(spec.PaymentPolicyID) == "" || strings.TrimSpace(spec.FulfillmentPolicyID) == "" ||
		strings.TrimSpace(spec.ReturnPolicyID) == "" || len(spec.ImageURLs) == 0 || len(spec.ImageURLs) > 12 {
		return errors.New("missing required eBay configuration")
	}
	for _, image := range spec.ImageURLs {
		if !publicImageURL(image) {
			return errors.New("image URLs must be public HTTPS URLs")
		}
	}
	currency := strings.ToUpper(strings.TrimSpace(spec.PriceCurrency))
	if !validCurrency(currency) {
		return errors.New("invalid price currency")
	}
	if len(spec.Prices) != len(skus) {
		return errors.New("every active SKU needs an eBay price")
	}
	for _, sku := range skus {
		value := strings.TrimSpace(spec.Prices[sku])
		if value == "" || !positivePrice(value) {
			return fmt.Errorf("SKU %s has no valid eBay price", sku)
		}
	}
	if len(skus) > 1 && (len(spec.VariationAspects) == 0 || len(spec.VariationAspects) > 2) {
		return errors.New("variation aspects are required for a multi-SKU product")
	}
	return nil
}

func publicImageURL(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" || parsed.User != nil || parsed.Port() != "" {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") ||
		strings.HasSuffix(host, ".internal") || host == "test" || strings.HasSuffix(host, ".test") ||
		host == "example" || strings.HasSuffix(host, ".example") || host == "invalid" || strings.HasSuffix(host, ".invalid") {
		return false
	}
	if ip := net.ParseIP(host); ip != nil && (!ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast()) {
		return false
	}
	return len(raw) <= 2048
}

func validCurrency(value string) bool {
	if len(value) != 3 {
		return false
	}
	for _, char := range value {
		if char < 'A' || char > 'Z' {
			return false
		}
	}
	return true
}

func positivePrice(value string) bool {
	if strings.HasPrefix(value, ".") || strings.HasSuffix(value, ".") {
		return false
	}
	parts := strings.SplitN(value, ".", 2)
	if len(parts[0]) == 0 || len(parts[0]) > 12 {
		return false
	}
	for _, char := range parts[0] {
		if char < '0' || char > '9' {
			return false
		}
	}
	if parts[0] == "0" && (len(parts) == 1 || strings.Trim(parts[1], "0") == "") {
		return false
	}
	if len(parts) == 2 {
		if len(parts[1]) == 0 || len(parts[1]) > 3 {
			return false
		}
		for _, char := range parts[1] {
			if char < '0' || char > '9' {
				return false
			}
		}
	}
	return true
}

func nullableInt64(value pgtype.Int8) *int64 {
	if !value.Valid {
		return nil
	}
	copy := value.Int64
	return &copy
}

func validProductID(value string) bool { return uuidPattern.MatchString(value) }

func containsString(values []string, value string) bool {
	for _, candidate := range values {
		if candidate == value {
			return true
		}
	}
	return false
}

func appendUnique(values []string, value string) []string {
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}

func sortedUnique(values []string) []string {
	seen := make(map[string]bool, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		if !seen[value] {
			seen[value] = true
			result = append(result, value)
		}
	}
	sort.Strings(result)
	return result
}

func dedupeBlockers(values []Blocker) []Blocker {
	seen := make(map[string]bool, len(values))
	result := make([]Blocker, 0, len(values))
	for _, value := range values {
		key := value.Code + "|" + value.ChannelID + "|" + value.VariantID
		if seen[key] {
			continue
		}
		seen[key] = true
		result = append(result, value)
	}
	return result
}

func allocationIssueMessage(code string) string {
	messages := map[string]string{
		"CORE_BALANCE_INVALID":          "Tồn kho Core không hợp lệ; không thể tính phân bổ an toàn.",
		"CORE_VARIANT_INACTIVE":         "Mẫu mã hoặc sản phẩm đang ngừng kinh doanh.",
		"ALLOCATION_POLICY_UNAVAILABLE": "Chưa đọc được chính sách phân bổ hiện tại.",
		"ALLOCATION_MEMBERSHIP_PENDING": "Chờ kênh hoàn tất tham gia hoặc rút khỏi phân bổ rồi tính lại tồn.",
		"ALLOCATION_TARGET_UNAVAILABLE": "Không thể chia tồn kho cho các listing đã chọn.",
		"MAPPING_INVALID":               "Liên kết SKU trên kênh chưa được xác minh.",
		"CHANNEL_UNAVAILABLE":           "Kênh đang không khả dụng.",
		"LISTING_NOT_CREATED":           "Bản nháp/listing sẽ được tạo trước khi phân bổ.",
	}
	if message, ok := messages[code]; ok {
		return message
	}
	return "Chưa thể xác minh phân bổ tồn kho cho mẫu mã này."
}

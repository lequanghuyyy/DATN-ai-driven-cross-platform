package shopify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
)

const (
	CapabilityNotConfigured   = "NOT_CONFIGURED"
	CapabilityNotRequested    = "NOT_REQUESTED"
	CapabilityNotGranted      = "NOT_GRANTED"
	CapabilityGrantedUntested = "GRANTED_UNTESTED"
	CapabilityVerified        = "VERIFIED"
	CapabilityDenied          = "DENIED"
	CapabilityFailed          = "FAILED"
	CapabilityNotSupported    = "NOT_SUPPORTED"
)

var SandboxCanonicalSKUs = []string{
	"SHOE-001-BLK-41",
	"SHOE-001-BLK-42",
	"SHOE-001-WHT-41",
	"SHOE-001-WHT-42",
}

type VerificationRun struct {
	ID                 string    `json:"id"`
	ChannelID          string    `json:"channel_id"`
	Provider           string    `json:"provider"`
	ShopDomain         string    `json:"shop_domain"`
	ShopGID            string    `json:"shop_gid,omitempty"`
	ShopCurrency       string    `json:"shop_currency,omitempty"`
	Environment        string    `json:"environment"`
	APIversion         string    `json:"api_version"`
	ShopPlanName       string    `json:"shop_plan_name,omitempty"`
	PartnerDevelopment *bool     `json:"partner_development,omitempty"`
	RequestedScopes    []string  `json:"requested_scopes"`
	GrantedScopes      []string  `json:"granted_scopes"`
	Status             string    `json:"status"`
	VerifiedAt         time.Time `json:"verified_at"`
}

type CapabilityEvidence struct {
	Provider           string                 `json:"provider"`
	ShopDomain         string                 `json:"shop_domain"`
	Environment        string                 `json:"environment"`
	CapabilityKey      string                 `json:"capability_key"`
	APIversion         string                 `json:"api_version"`
	Endpoint           string                 `json:"endpoint"`
	Operation          string                 `json:"operation"`
	RequiredScopes     []string               `json:"required_scopes"`
	RequestedScopes    []string               `json:"requested_scopes"`
	GrantedScopes      []string               `json:"granted_scopes"`
	VerificationStatus string                 `json:"verification_status"`
	HTTPStatus         *int                   `json:"http_status,omitempty"`
	GraphQLErrors      []GraphQLErrorEvidence `json:"graphql_errors"`
	RequestID          string                 `json:"request_id,omitempty"`
	VerifiedAt         *time.Time             `json:"verified_at,omitempty"`
	RateLimit          RateLimitObservation   `json:"rate_limit"`
	RetryAfter         string                 `json:"retry_after,omitempty"`
	EvidenceReference  string                 `json:"evidence_reference"`
	Reason             string                 `json:"reason,omitempty"`
}

type SandboxSKUResult struct {
	CanonicalSKU            string `json:"canonical_sku"`
	CoreVariantID           string `json:"core_variant_id,omitempty"`
	ExternalProductID       string `json:"external_product_id,omitempty"`
	ExternalVariantID       string `json:"external_variant_id,omitempty"`
	ExternalInventoryItemID string `json:"external_inventory_item_id,omitempty"`
	VerificationStatus      string `json:"verification_status"`
	Reason                  string `json:"reason,omitempty"`
}

type VerificationReport struct {
	Run          VerificationRun      `json:"run"`
	Capabilities []CapabilityEvidence `json:"capabilities"`
	SKUs         []SandboxSKUResult   `json:"sandbox_skus"`
}

type StoredVerificationRun struct {
	ID          string    `json:"id"`
	ShopDomain  string    `json:"shop_domain"`
	Environment string    `json:"environment"`
	APIversion  string    `json:"api_version"`
	Status      string    `json:"status"`
	VerifiedAt  time.Time `json:"verified_at"`
}

type capabilityDefinition struct {
	key               string
	operation         string
	required          []string
	unsupportedReason string
}

func (r *Repository) verificationChannel(ctx context.Context, domain string) (string, error) {
	if r == nil || r.pool == nil || domain == "" {
		return "", ErrShopifyNotConnected
	}
	var channelID string
	err := r.pool.QueryRow(ctx, `SELECT c.id::text FROM shopify_connections s JOIN channels c ON c.id=s.channel_id
		WHERE s.shop_domain=$1 AND c.code='shopify' AND c.environment='sandbox'`, domain).Scan(&channelID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrShopifyNotConnected
	}
	return channelID, err
}

func (r *Repository) validateShopifyChannel(ctx context.Context, channelID string) error {
	if r == nil || r.pool == nil || !productUUIDPattern.MatchString(channelID) {
		return ErrShopifyNotConnected
	}
	var exists bool
	err := r.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM channels c JOIN shopify_connections s ON s.channel_id=c.id
		WHERE c.id=$1::uuid AND c.code='shopify' AND c.environment='sandbox')`, strings.ToLower(channelID)).Scan(&exists)
	if err != nil {
		return err
	}
	if !exists {
		return ErrShopifyNotConnected
	}
	return nil
}

func (r *Repository) PersistVerification(ctx context.Context, report VerificationReport) (VerificationReport, error) {
	if r == nil || r.pool == nil || report.Run.ChannelID == "" {
		return VerificationReport{}, ErrShopifyNotConnected
	}
	// PostgreSQL NOT NULL text[] columns distinguish NULL from an empty array. OAuth apps
	// commonly request no explicit scope list in this process config, and identity-only
	// capability rows have no required scopes, so normalize all arrays before persistence.
	report.Run.RequestedScopes = nonNilStringArray(report.Run.RequestedScopes)
	report.Run.GrantedScopes = nonNilStringArray(report.Run.GrantedScopes)
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return VerificationReport{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	run := &report.Run
	err = tx.QueryRow(ctx, `INSERT INTO shopify_api_verification_runs
		(channel_id,shop_domain,shop_gid,shop_currency,environment,api_version,shop_plan_name,is_partner_development,
		requested_scopes,granted_scopes,status,verified_at)
		VALUES($1::uuid,$2,NULLIF($3,''),NULLIF($4,''),$5,$6,NULLIF($7,''),$8,$9,$10,$11,COALESCE($12,clock_timestamp()))
		RETURNING id::text,verified_at`, run.ChannelID, run.ShopDomain, run.ShopGID, run.ShopCurrency, run.Environment, run.APIversion,
		run.ShopPlanName, run.PartnerDevelopment, run.RequestedScopes, run.GrantedScopes, run.Status, nullableVerificationTime(run.VerifiedAt)).
		Scan(&run.ID, &run.VerifiedAt)
	if err != nil {
		return VerificationReport{}, err
	}
	for i := range report.Capabilities {
		capability := &report.Capabilities[i]
		capability.RequiredScopes = nonNilStringArray(capability.RequiredScopes)
		capability.RequestedScopes = nonNilStringArray(capability.RequestedScopes)
		capability.GrantedScopes = nonNilStringArray(capability.GrantedScopes)
		if capability.GraphQLErrors == nil {
			capability.GraphQLErrors = []GraphQLErrorEvidence{}
		}
		errorsJSON, marshalErr := json.Marshal(capability.GraphQLErrors)
		if marshalErr != nil {
			return VerificationReport{}, marshalErr
		}
		rateJSON, marshalErr := json.Marshal(capability.RateLimit)
		if marshalErr != nil {
			return VerificationReport{}, marshalErr
		}
		_, err = tx.Exec(ctx, `INSERT INTO shopify_api_capabilities
			(run_id,capability_key,shop_domain,environment,api_version,endpoint,operation,required_scopes,
			requested_scopes,granted_scopes,verification_status,http_status,graphql_errors,request_id,verified_at,
			rate_limit,evidence_reference,reason)
			VALUES($1::uuid,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13::jsonb,NULLIF($14,''),$15,$16::jsonb,$17,NULLIF($18,''))`,
			run.ID, capability.CapabilityKey, capability.ShopDomain, capability.Environment, capability.APIversion,
			capability.Endpoint, capability.Operation, capability.RequiredScopes, capability.RequestedScopes,
			capability.GrantedScopes, capability.VerificationStatus, capability.HTTPStatus, string(errorsJSON),
			capability.RequestID, capability.VerifiedAt, string(rateJSON), capability.EvidenceReference, capability.Reason)
		if err != nil {
			return VerificationReport{}, err
		}
	}
	for _, sku := range report.SKUs {
		_, err = tx.Exec(ctx, `INSERT INTO shopify_sandbox_sku_evidence
			(run_id,canonical_sku,core_variant_id,external_product_id,external_variant_id,external_inventory_item_id,verification_status,reason)
			VALUES($1::uuid,$2,NULLIF($3,'')::uuid,NULLIF($4,''),NULLIF($5,''),NULLIF($6,''),$7,NULLIF($8,''))`,
			run.ID, sku.CanonicalSKU, sku.CoreVariantID, sku.ExternalProductID, sku.ExternalVariantID,
			sku.ExternalInventoryItemID, sku.VerificationStatus, sku.Reason)
		if err != nil {
			return VerificationReport{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return VerificationReport{}, err
	}
	return report, nil
}

func nonNilStringArray(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

func (r *Repository) UpdateCapabilityEvidence(ctx context.Context, runID string, capability CapabilityEvidence) error {
	if r == nil || r.pool == nil || !productUUIDPattern.MatchString(runID) {
		return ErrShopifyNotConnected
	}
	if capability.GraphQLErrors == nil {
		capability.GraphQLErrors = []GraphQLErrorEvidence{}
	}
	errorJSON, err := json.Marshal(capability.GraphQLErrors)
	if err != nil {
		return err
	}
	rateJSON, err := json.Marshal(capability.RateLimit)
	if err != nil {
		return err
	}
	result, err := r.pool.Exec(ctx, `UPDATE shopify_api_capabilities SET verification_status=$3,http_status=$4,
		graphql_errors=$5::jsonb,request_id=NULLIF($6,''),verified_at=$7,rate_limit=$8::jsonb,
		evidence_reference=$9,reason=NULLIF($10,'') WHERE run_id=$1::uuid AND capability_key=$2`, runID,
		capability.CapabilityKey, capability.VerificationStatus, capability.HTTPStatus, string(errorJSON),
		capability.RequestID, capability.VerifiedAt, string(rateJSON), capability.EvidenceReference, capability.Reason)
	if err != nil {
		return err
	}
	if result.RowsAffected() != 1 {
		return fmt.Errorf("Shopify capability evidence row was not found")
	}
	return nil
}

func nullableVerificationTime(value time.Time) any {
	if value.IsZero() {
		return nil
	}
	return value
}

func (r *Repository) LatestCapabilityReport(ctx context.Context, channelID string) (VerificationReport, error) {
	if r == nil || r.pool == nil {
		return VerificationReport{}, ErrShopifyNotConnected
	}
	var report VerificationReport
	run := &report.Run
	var plan pgtype.Text
	var partner pgtype.Bool
	err := r.pool.QueryRow(ctx, `SELECT id::text,channel_id::text,shop_domain,COALESCE(shop_gid,''),COALESCE(shop_currency,''),environment,api_version,
		shop_plan_name,is_partner_development,requested_scopes,granted_scopes,status,verified_at
		FROM shopify_api_verification_runs WHERE channel_id=$1::uuid ORDER BY verified_at DESC,id DESC LIMIT 1`, channelID).
		Scan(&run.ID, &run.ChannelID, &run.ShopDomain, &run.ShopGID, &run.ShopCurrency, &run.Environment, &run.APIversion,
			&plan, &partner, &run.RequestedScopes, &run.GrantedScopes, &run.Status, &run.VerifiedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return VerificationReport{Capabilities: []CapabilityEvidence{}, SKUs: []SandboxSKUResult{}}, nil
	}
	if err != nil {
		return VerificationReport{}, err
	}
	run.Provider = "shopify"
	if plan.Valid {
		run.ShopPlanName = plan.String
	}
	if partner.Valid {
		value := partner.Bool
		run.PartnerDevelopment = &value
	}
	report.Capabilities, err = r.capabilitiesForRun(ctx, run.ID)
	if err != nil {
		return VerificationReport{}, err
	}
	report.SKUs, err = r.skusForRun(ctx, run.ID)
	return report, err
}

func (r *Repository) capabilitiesForRun(ctx context.Context, runID string) ([]CapabilityEvidence, error) {
	rows, err := r.pool.Query(ctx, `SELECT provider,shop_domain,environment,capability_key,api_version,endpoint,operation,
		required_scopes,requested_scopes,granted_scopes,verification_status,http_status,graphql_errors,COALESCE(request_id,''),
		verified_at,rate_limit,evidence_reference,COALESCE(reason,'')
		FROM shopify_api_capabilities WHERE run_id=$1::uuid ORDER BY capability_key`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]CapabilityEvidence, 0)
	for rows.Next() {
		var item CapabilityEvidence
		var httpStatus pgtype.Int4
		var verifiedAt pgtype.Timestamptz
		var errorJSON, rateJSON []byte
		if err := rows.Scan(&item.Provider, &item.ShopDomain, &item.Environment, &item.CapabilityKey,
			&item.APIversion, &item.Endpoint, &item.Operation, &item.RequiredScopes, &item.RequestedScopes,
			&item.GrantedScopes, &item.VerificationStatus, &httpStatus, &errorJSON, &item.RequestID,
			&verifiedAt, &rateJSON, &item.EvidenceReference, &item.Reason); err != nil {
			return nil, err
		}
		if httpStatus.Valid {
			value := int(httpStatus.Int32)
			item.HTTPStatus = &value
		}
		if verifiedAt.Valid {
			value := verifiedAt.Time
			item.VerifiedAt = &value
		}
		if len(errorJSON) > 0 {
			_ = json.Unmarshal(errorJSON, &item.GraphQLErrors)
		}
		if len(rateJSON) > 0 {
			_ = json.Unmarshal(rateJSON, &item.RateLimit)
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repository) skusForRun(ctx context.Context, runID string) ([]SandboxSKUResult, error) {
	rows, err := r.pool.Query(ctx, `SELECT canonical_sku,COALESCE(core_variant_id::text,''),COALESCE(external_product_id,''),
		COALESCE(external_variant_id,''),COALESCE(external_inventory_item_id,''),verification_status,COALESCE(reason,'')
		FROM shopify_sandbox_sku_evidence WHERE run_id=$1::uuid ORDER BY canonical_sku`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]SandboxSKUResult, 0, len(SandboxCanonicalSKUs))
	for rows.Next() {
		var item SandboxSKUResult
		if err := rows.Scan(&item.CanonicalSKU, &item.CoreVariantID, &item.ExternalProductID,
			&item.ExternalVariantID, &item.ExternalInventoryItemID, &item.VerificationStatus, &item.Reason); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repository) VerificationRuns(ctx context.Context, channelID string) ([]StoredVerificationRun, error) {
	if r == nil || r.pool == nil {
		return nil, ErrShopifyNotConnected
	}
	rows, err := r.pool.Query(ctx, `SELECT id::text,shop_domain,environment,api_version,status,verified_at
		FROM shopify_api_verification_runs WHERE channel_id=$1::uuid ORDER BY verified_at DESC,id DESC LIMIT 25`, channelID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	runs := make([]StoredVerificationRun, 0)
	for rows.Next() {
		var run StoredVerificationRun
		if err := rows.Scan(&run.ID, &run.ShopDomain, &run.Environment, &run.APIversion, &run.Status, &run.VerifiedAt); err != nil {
			return nil, err
		}
		runs = append(runs, run)
	}
	return runs, rows.Err()
}

func (a *ShopifyAdapter) VerifyCapabilities(ctx context.Context) (VerificationReport, error) {
	if a == nil || !a.config.Enabled || a.client == nil || a.repo == nil {
		return VerificationReport{}, ErrShopifyNotConnected
	}
	channelID, err := a.repo.verificationChannel(ctx, a.config.ShopDomain)
	if err != nil {
		return VerificationReport{}, err
	}
	requested := append([]string(nil), a.config.RequestedScopes...)
	sort.Strings(requested)
	grantedMap, tokenErr := a.client.refreshScopes(ctx)
	granted := scopeList(grantedMap)
	baseEnv := "unknown"
	run := VerificationRun{ChannelID: channelID, Provider: "shopify", ShopDomain: a.config.ShopDomain,
		Environment: baseEnv, APIversion: a.config.APIVersion, RequestedScopes: requested, GrantedScopes: granted,
		Status: "partial", VerifiedAt: time.Now().UTC()}
	report := VerificationReport{Run: run, Capabilities: make([]CapabilityEvidence, 0, 14), SKUs: make([]SandboxSKUResult, 0, len(SandboxCanonicalSKUs))}
	coreRecords := make(map[string]coreSKURecord, len(SandboxCanonicalSKUs))
	endpoint := "/admin/api/" + a.config.APIVersion + "/graphql.json"
	defs := []capabilityDefinition{
		{key: "shop_identity", operation: shopQuery},
		{key: "product_read", operation: sandboxSKUQuery, required: []string{"read_products"}},
		{key: "product_write", operation: "OctoFlowProductIDDefinition query → OctoFlowCreateProductIDDefinition mutation (only if absent) → OctoFlowProductSet mutation → OctoFlowSandboxProductByIdentifier read-back", required: []string{"write_products"}},
		{key: "publication_read", operation: publicationsQuery, required: []string{"read_publications"}},
		{key: "publication_write", operation: "publishablePublish / publishableUnpublish with explicit seller confirmation and publication read-back", required: []string{"write_publications"}},
		{key: "location_read", operation: inventoryLocationQuery, required: []string{"read_locations"}},
		{key: "inventory_read", operation: inventoryCapabilityReadQuery, required: []string{"read_inventory"}},
		{key: "inventory_activation_write", operation: "inventoryItemUpdate(tracked:true) and inventoryActivate(available:0,onHand:0) with per-item idempotency key and read-back", required: []string{"write_inventory"}},
		{key: "inventory_write", operation: "OctoFlowInventoryRead query → OctoFlowSetAvailable mutation (inventorySetQuantities with @idempotent) → independent Shopify read-back", required: []string{"read_inventory", "write_inventory"}},
		{key: "orders_read", operation: "query OctoFlowOrdersRead { orders(first: 1) { nodes { id } } }", required: []string{"read_orders"}},
		{key: "webhook_subscription_read", operation: webhookSubscriptionReadQuery},
		{key: "webhook_subscription_write", operation: "OctoFlowWebhookSubscription mutation (webhookSubscriptionCreate) → OctoFlowWebhookSubscriptions read-back", required: []string{"read_orders", "read_products", "read_inventory"}},
		{key: "webhook_delivery", operation: "POST configured HTTPS receiver /api/v1/webhooks/shopify (real Shopify delivery proof)", required: []string{"read_orders"}},
		{key: "webhook_product_update", operation: "PRODUCTS_CREATE / PRODUCTS_UPDATE / PRODUCTS_DELETE → durable receipt, HMAC validation and bounded read-back drift evidence; Core remains authoritative", required: []string{"read_products"}},
		{key: "webhook_inventory_update", operation: "INVENTORY_LEVELS_UPDATE / INVENTORY_ITEMS_UPDATE → durable receipt, HMAC validation and allocation comparison; Core stock is never overwritten", required: []string{"read_inventory"}},
		{key: "webhook_orders_update", operation: "ORDERS_UPDATED → durable receipt; fully mapped IN_PROGRESS/FULFILLED states advance the Core lifecycle without another stock deduction; On hold remains Shopify evidence", required: []string{"read_orders"}},
		{key: "webhook_app_uninstalled", operation: "APP_UNINSTALLED → durable receipt and disconnected channel state"},
		{key: "fulfillment_read", operation: "Order.fulfillmentOrders and Order.fulfillments bounded read-back with Core line-item and location validation", required: []string{"read_merchant_managed_fulfillment_orders"}},
		{key: "fulfillment_progress_write", operation: "Core confirmed → fulfillmentOrderReportProgress for exact mapped merchant-managed fulfillment order lines → independent read-back; also requires fulfill_and_ship_orders user permission", required: []string{"read_merchant_managed_fulfillment_orders", "write_merchant_managed_fulfillment_orders"}},
		{key: "fulfillment_write", operation: "Core shipped → fulfillmentCreate with optional tracking → independent fulfillment read-back; also requires fulfill_and_ship_orders user permission", required: []string{"write_merchant_managed_fulfillment_orders"}},
		{key: "shipment_event_write", operation: "Core shipped → fulfillmentEventCreate(IN_TRANSIT) → independent fulfillment read-back; also requires fulfill_and_ship_orders user permission", required: []string{"write_fulfillments"}},
		{key: "delivery_event_write", operation: "Core delivered → fulfillmentEventCreate(DELIVERED) → independent fulfillment read-back; also requires fulfill_and_ship_orders user permission", required: []string{"write_fulfillments"}},
	}
	evidence := make(map[string]*CapabilityEvidence, len(defs))
	for _, def := range defs {
		item := CapabilityEvidence{Provider: "shopify", ShopDomain: a.config.ShopDomain, Environment: baseEnv,
			CapabilityKey: def.key, APIversion: a.config.APIVersion, Endpoint: endpoint,
			Operation: def.operation, RequiredScopes: append([]string(nil), def.required...),
			RequestedScopes: requested, GrantedScopes: granted, GraphQLErrors: []GraphQLErrorEvidence{},
			RateLimit: documentedRateLimitObservation(), EvidenceReference: "pending"}
		if def.unsupportedReason != "" {
			item.VerificationStatus, item.Reason = CapabilityNotSupported, def.unsupportedReason
		} else {
			item.VerificationStatus, item.Reason = statusForScopes(a.config, requested, grantedMap, def.required, tokenErr)
		}
		report.Capabilities = append(report.Capabilities, item)
		evidence[def.key] = &report.Capabilities[len(report.Capabilities)-1]
	}
	if strings.TrimSpace(a.config.LocationGID) == "" {
		evidence["location_read"].VerificationStatus = CapabilityNotConfigured
		evidence["location_read"].Reason = "SHOPIFY_LOCATION_GID is not configured"
	}
	for _, sku := range SandboxCanonicalSKUs {
		item := SandboxSKUResult{CanonicalSKU: sku, VerificationStatus: evidence["product_read"].VerificationStatus,
			Reason: evidence["product_read"].Reason}
		if core, coreErr := a.coreSKU(ctx, sku); coreErr == nil {
			item.CoreVariantID = core.ID
			coreRecords[sku] = core
		} else {
			item.VerificationStatus = "FAILED"
			item.Reason = "Canonical SKU is missing or ambiguous in Inventory Core"
		}
		report.SKUs = append(report.SKUs, item)
	}
	expectedSandboxProducts := sandboxProductIdentityBySKU(a.config.ShopDomain, coreRecords)
	if tokenErr != nil {
		for _, item := range report.Capabilities {
			if item.VerificationStatus != CapabilityNotConfigured && item.VerificationStatus != CapabilityNotSupported {
				item.VerificationStatus = CapabilityFailed
				item.Reason = safeShopifyError(tokenErr)
			}
		}
	} else {
		identityVerified := false
		if evidence["shop_identity"].VerificationStatus == CapabilityGrantedUntested {
			var shopResult struct {
				Shop ShopInfo `json:"shop"`
			}
			obs, queryErr := a.client.queryObserved(ctx, shopQuery, map[string]any{}, &shopResult)
			applyObservation(evidence["shop_identity"], obs)
			if queryErr != nil {
				setFailure(evidence["shop_identity"], queryErr)
			} else if !strings.EqualFold(shopResult.Shop.MyshopifyDomain, a.config.ShopDomain) || shopResult.Shop.ID == "" || shopResult.Shop.Name == "" || shopResult.Shop.CurrencyCode == "" {
				setFailure(evidence["shop_identity"], &ClientError{Code: "API_REJECTED"})
				missing := make([]string, 0, 4)
				if shopResult.Shop.ID == "" {
					missing = append(missing, "shop.id")
				}
				if shopResult.Shop.Name == "" {
					missing = append(missing, "shop.name")
				}
				if !strings.EqualFold(shopResult.Shop.MyshopifyDomain, a.config.ShopDomain) {
					missing = append(missing, "shop.myshopifyDomain mismatch")
				}
				if shopResult.Shop.CurrencyCode == "" {
					missing = append(missing, "shop.currencyCode")
				}
				evidence["shop_identity"].Reason = "Shopify shop query returned incomplete or mismatched identity fields: " + strings.Join(missing, ", ")
			} else if shopResult.Shop.Plan.PartnerDevelopment == nil {
				evidence["shop_identity"].VerificationStatus = CapabilityFailed
				evidence["shop_identity"].Reason = "Shopify did not return partnerDevelopment; the store environment is unknown and writes are blocked"
			} else {
				run.ShopGID, run.ShopPlanName, run.ShopCurrency = shopResult.Shop.ID, shopResult.Shop.Plan.PublicDisplayName, strings.ToUpper(shopResult.Shop.CurrencyCode)
				devStore := *shopResult.Shop.Plan.PartnerDevelopment
				run.PartnerDevelopment = &devStore
				if devStore {
					run.Environment = "sandbox"
				} else {
					run.Environment = "production"
				}
				evidence["shop_identity"].Environment = run.Environment
				if !devStore {
					evidence["shop_identity"].VerificationStatus = CapabilityDenied
					evidence["shop_identity"].Reason = "Shopify reports partnerDevelopment=false; sandbox writes are blocked"
				} else {
					setVerified(evidence["shop_identity"])
					identityVerified = true
				}
			}
		}
		if identityVerified && evidence["product_read"].VerificationStatus == CapabilityGrantedUntested {
			allRead := true
			for index, sku := range SandboxCanonicalSKUs {
				item := report.SKUs[index]
				if item.CoreVariantID == "" {
					allRead = false
					continue
				}
				var response struct {
					ProductVariants struct {
						Nodes []ProductVariant `json:"nodes"`
					} `json:"productVariants"`
				}
				query := fmt.Sprintf("sku:'%s'", sku)
				obs, queryErr := a.client.queryObserved(ctx, sandboxSKUQuery, map[string]any{"first": 10, "query": query}, &response)
				applyObservation(evidence["product_read"], obs)
				if queryErr != nil {
					item.VerificationStatus = CapabilityFailed
					item.Reason = safeShopifyError(queryErr)
					allRead = false
				} else {
					matches := make([]ProductVariant, 0, 1)
					for _, variant := range response.ProductVariants.Nodes {
						if variant.SKU == sku {
							matches = append(matches, variant)
						}
					}
					switch len(matches) {
					case 0:
						item.VerificationStatus = "MISSING"
						item.Reason = "SKU was not returned by Shopify; no product was created"
					case 1:
						core, coreErr := a.coreSKU(ctx, sku)
						if coreErr != nil {
							item.VerificationStatus = "FAILED"
							item.Reason = "Canonical SKU changed or became ambiguous in Inventory Core during verification"
							allRead = false
						} else {
							if expected, exists := expectedSandboxProducts[sku]; exists {
								item = classifySandboxSKUForProduct(core, matches, &expected)
							} else {
								item = classifySandboxSKU(core, matches)
							}
							item.CanonicalSKU = sku
						}
						if run.ShopCurrency != "VND" && item.VerificationStatus == CapabilityVerified {
							item.VerificationStatus = "CONFLICT"
							item.ExternalProductID, item.ExternalVariantID, item.ExternalInventoryItemID = "", "", ""
							item.Reason = "Shopify currency is not confirmed as VND; existing product was left unchanged"
						}
					default:
						item.VerificationStatus = "DUPLICATE"
						item.Reason = "More than one Shopify variant uses this SKU; no mapping was written"
					}
				}
				report.SKUs[index] = item
			}
			if allRead {
				setVerified(evidence["product_read"])
			}
		}
		if identityVerified && evidence["location_read"].VerificationStatus == CapabilityGrantedUntested {
			var response struct {
				Node *Location `json:"node"`
			}
			obs, queryErr := a.client.queryObserved(ctx, inventoryLocationQuery, map[string]any{"id": a.config.LocationGID}, &response)
			applyObservation(evidence["location_read"], obs)
			if queryErr != nil {
				setFailure(evidence["location_read"], queryErr)
			} else if response.Node == nil || response.Node.ID != a.config.LocationGID || !response.Node.IsActive {
				setFailure(evidence["location_read"], &ClientError{Code: "INVALID_LOCATION"})
				evidence["location_read"].Reason = "Configured Shopify inventory location was not returned as active for this shop"
			} else {
				setVerified(evidence["location_read"])
			}
		}
		if identityVerified && evidence["publication_read"].VerificationStatus == CapabilityGrantedUntested {
			var response struct {
				Publications struct {
					Nodes []struct {
						ID string `json:"id"`
					} `json:"nodes"`
				} `json:"publications"`
			}
			obs, queryErr := a.client.queryObserved(ctx, publicationsQuery, map[string]any{"first": 1, "after": nil}, &response)
			applyObservation(evidence["publication_read"], obs)
			if queryErr != nil {
				setFailure(evidence["publication_read"], queryErr)
			} else if response.Publications.Nodes == nil {
				setFailure(evidence["publication_read"], &ClientError{Code: "API_REJECTED"})
			} else {
				setVerified(evidence["publication_read"])
			}
		}
		if identityVerified && evidence["inventory_read"].VerificationStatus == CapabilityGrantedUntested {
			allRead := true
			mappingIssues := make([]string, 0)
			for index, sku := range SandboxCanonicalSKUs {
				var response struct {
					InventoryItems struct {
						Nodes []struct {
							ID      string `json:"id"`
							SKU     string `json:"sku"`
							Tracked bool   `json:"tracked"`
							Levels  struct {
								Nodes []struct {
									ID         string              `json:"id"`
									Quantities []InventoryQuantity `json:"quantities"`
								} `json:"nodes"`
							} `json:"inventoryLevels"`
						} `json:"nodes"`
					} `json:"inventoryItems"`
				}
				query := fmt.Sprintf("sku:'%s'", sku)
				obs, queryErr := a.client.queryObserved(ctx, inventoryCapabilityReadQuery, map[string]any{"first": 10, "query": query}, &response)
				applyObservation(evidence["inventory_read"], obs)
				if queryErr != nil {
					setFailure(evidence["inventory_read"], queryErr)
					allRead = false
					continue
				}
				if response.InventoryItems.Nodes == nil {
					setFailure(evidence["inventory_read"], &ClientError{Code: "API_REJECTED"})
					allRead = false
					continue
				}
				matches := make([]string, 0, 1)
				for _, item := range response.InventoryItems.Nodes {
					if item.SKU == sku && inventoryGIDPattern.MatchString(item.ID) {
						matches = append(matches, item.ID)
					}
				}
				if len(matches) != 1 {
					if len(matches) > 1 {
						mappingIssues = append(mappingIssues, sku+": multiple inventory items returned")
					} else {
						mappingIssues = append(mappingIssues, sku+": no inventory item returned")
					}
					continue
				}
				report.SKUs[index].ExternalInventoryItemID = matches[0]
			}
			if allRead {
				setVerified(evidence["inventory_read"])
				if len(mappingIssues) > 0 {
					evidence["inventory_read"].Reason = "Inventory read API operation succeeded; some SKU-to-inventory-item mappings remain unresolved: " + strings.Join(mappingIssues, "; ")
				}
			}
		}
		if identityVerified && evidence["orders_read"].VerificationStatus == CapabilityGrantedUntested {
			var response struct {
				Orders struct {
					Nodes []struct {
						ID string `json:"id"`
					} `json:"nodes"`
				} `json:"orders"`
			}
			obs, queryErr := a.client.queryObserved(ctx, ordersReadQuery, map[string]any{"first": 1}, &response)
			applyObservation(evidence["orders_read"], obs)
			if queryErr != nil {
				setFailure(evidence["orders_read"], queryErr)
			} else if response.Orders.Nodes == nil {
				setFailure(evidence["orders_read"], &ClientError{Code: "API_REJECTED"})
			} else {
				setVerified(evidence["orders_read"])
			}
		}
		if identityVerified && evidence["webhook_subscription_read"].VerificationStatus == CapabilityGrantedUntested {
			var response struct {
				WebhookSubscriptions struct {
					Nodes []struct {
						ID    string `json:"id"`
						Topic string `json:"topic"`
						URI   string `json:"uri"`
					} `json:"nodes"`
				} `json:"webhookSubscriptions"`
			}
			obs, queryErr := a.client.queryObserved(ctx, webhookSubscriptionReadQuery, map[string]any{"first": 100, "after": nil}, &response)
			applyObservation(evidence["webhook_subscription_read"], obs)
			if queryErr != nil {
				setFailure(evidence["webhook_subscription_read"], queryErr)
			} else if response.WebhookSubscriptions.Nodes == nil {
				setFailure(evidence["webhook_subscription_read"], &ClientError{Code: "API_REJECTED"})
			} else {
				found := false
				for _, sub := range response.WebhookSubscriptions.Nodes {
					if sub.URI == a.config.WebhookPublicURL && (sub.Topic == "ORDERS_CREATE" || sub.Topic == "ORDERS_CANCELLED") {
						found = true
					}
				}
				setVerified(evidence["webhook_subscription_read"])
				if found {
					evidence["webhook_subscription_read"].Reason = "Shopify confirmed a matching shop-scoped subscription; subscription creation remains a separate capability"
				} else {
					evidence["webhook_subscription_read"].Reason = "Webhook subscription list read succeeded; no matching OctoFlow subscription was confirmed"
				}
			}
		}
		if evidence["webhook_delivery"].VerificationStatus == CapabilityGrantedUntested && !identityVerified {
			evidence["webhook_delivery"].Reason = "Shop identity is not verified; callback delivery was not tested"
		} else if evidence["webhook_delivery"].VerificationStatus == CapabilityGrantedUntested {
			if a.config.WebhookPublicURL == "" {
				evidence["webhook_delivery"].VerificationStatus = CapabilityNotConfigured
				evidence["webhook_delivery"].Reason = "SHOPIFY_WEBHOOK_PUBLIC_URL is not configured"
			} else {
				evidence["webhook_delivery"].Reason = "No real Shopify-sent delivery confirmation was performed by this read-only check"
			}
		}
		if !identityVerified {
			for index := range report.Capabilities {
				if report.Capabilities[index].VerificationStatus == CapabilityGrantedUntested {
					report.Capabilities[index].Reason = "Shop identity is not verified as the configured Development Store; this operation was not sent"
				}
			}
		}
	}
	for i := range report.Capabilities {
		report.Capabilities[i].Environment = run.Environment
		if report.Capabilities[i].EvidenceReference == "pending" {
			report.Capabilities[i].EvidenceReference = "shopify-api-verification-run"
		}
	}
	// Keep the persisted run aligned with the identity fields learned from Shopify during
	// this run; report initially holds only the pre-request, unknown environment snapshot.
	report.Run = run
	verifiedCount := 0
	failedCount := 0
	for _, item := range report.Capabilities {
		if item.VerificationStatus == CapabilityVerified {
			verifiedCount++
		}
		if item.VerificationStatus == CapabilityFailed || item.VerificationStatus == CapabilityDenied {
			failedCount++
		}
	}
	if verifiedCount == 0 && failedCount > 0 {
		report.Run.Status = "failed"
	} else if verifiedCount == len(report.Capabilities) {
		report.Run.Status = "success"
	} else {
		report.Run.Status = "partial"
	}
	if tokenErr != nil {
		report.Run.Status = "failed"
	}
	saved, err := a.repo.PersistVerification(ctx, report)
	if err != nil {
		return VerificationReport{}, err
	}
	if run.Environment == "sandbox" && run.PartnerDevelopment != nil && *run.PartnerDevelopment && run.ShopGID != "" {
		if err := a.repo.ConfirmVerifiedDevelopmentShop(ctx, run); err != nil {
			return saved, err
		}
	}
	return saved, nil
}

const sandboxSKUQuery = `query OctoFlowSandboxSKU($first: Int!, $query: String!) {
  productVariants(first: $first, query: $query) {
    nodes { id sku price selectedOptions { name value } product {
      id title status
      octoflowCoreID: metafield(namespace: "octoflow", key: "core_product_id") { value }
    } }
  }
}`

const inventoryCapabilityReadQuery = `query OctoFlowInventoryRead($first: Int!, $query: String!) {
  inventoryItems(first: $first, query: $query) { nodes { id sku tracked inventoryLevels(first: 1) { nodes { id quantities(names: ["available"]) { name quantity } } } } }
}`

const ordersReadQuery = `query OctoFlowOrdersRead($first: Int!) { orders(first: $first) { nodes { id } } }`

const webhookSubscriptionReadQuery = `query OctoFlowWebhookSubscriptions($first: Int!, $after: String) {
  webhookSubscriptions(first: $first, after: $after) { nodes { id topic uri } }
}`

type coreSKURecord struct {
	ID           string
	ProductID    string
	ProductTitle string
	Currency     string
	Color        string
	Size         string
	Price        int64
}

func (a *ShopifyAdapter) coreSKU(ctx context.Context, sku string) (coreSKURecord, error) {
	var result coreSKURecord
	var price pgtype.Int8
	err := a.repo.pool.QueryRow(ctx, `SELECT v.id::text,p.id::text,p.name,p.currency,v.color,v.size,v.price_minor
		FROM product_variants v JOIN products p ON p.id=v.product_id WHERE v.sku=$1`, sku).
		Scan(&result.ID, &result.ProductID, &result.ProductTitle, &result.Currency, &result.Color, &result.Size, &price)
	if err != nil || !price.Valid {
		return coreSKURecord{}, fmt.Errorf("canonical SKU missing or incomplete")
	}
	result.Price = price.Int64
	return result, nil
}

func classifySandboxSKU(core coreSKURecord, matches []ProductVariant) SandboxSKUResult {
	return classifySandboxSKUForProduct(core, matches, nil)
}

type sandboxProductIdentity struct {
	ID    string
	Title string
}

func sandboxProductIdentityBySKU(domain string, cores map[string]coreSKURecord) map[string]sandboxProductIdentity {
	grouped := make(map[string][]coreVariantExport)
	for _, sku := range SandboxCanonicalSKUs {
		core, ok := cores[sku]
		if !ok {
			continue
		}
		grouped[core.ProductID] = append(grouped[core.ProductID], coreVariantExport{
			ID: core.ID, SKU: sku, Color: core.Color, Size: core.Size, Price: core.Price,
		})
	}
	result := make(map[string]sandboxProductIdentity, len(cores))
	for productID, variants := range grouped {
		identity := sandboxProductIdentity{ID: sandboxIdentifier(domain, productID, variants),
			Title: truncateMessage("OctoFlow sandbox SKU test - "+cores[variants[0].SKU].ProductTitle, 190)}
		for _, variant := range variants {
			result[variant.SKU] = identity
		}
	}
	return result
}

func classifySandboxSKUForProduct(core coreSKURecord, matches []ProductVariant, sandbox *sandboxProductIdentity) SandboxSKUResult {
	result := SandboxSKUResult{CanonicalSKU: "", CoreVariantID: core.ID}
	if len(matches) == 0 {
		result.VerificationStatus = "MISSING"
		result.Reason = "SKU was not returned by Shopify; no product was created"
		return result
	}
	if len(matches) > 1 {
		result.VerificationStatus = "DUPLICATE"
		result.Reason = "More than one Shopify variant uses this SKU; no mapping was written"
		return result
	}
	variant := matches[0]
	if !productGIDPattern.MatchString(variant.Product.ID) || !variantGIDPattern.MatchString(variant.ID) {
		result.VerificationStatus = "CONFLICT"
		result.Reason = "Shopify returned incomplete or invalid external identifiers"
		return result
	}
	if sandbox != nil && variant.Product.OctoflowCoreID != nil {
		if variant.Product.OctoflowCoreID.Value != sandbox.ID || variant.Product.Title != sandbox.Title || !strings.EqualFold(variant.Product.Status, "DRAFT") {
			result.VerificationStatus = "CONFLICT"
			result.Reason = "Shopify sandbox product identifier, title, or DRAFT status differs from the expected Core mapping"
			return result
		}
		core.ProductTitle = sandbox.Title
	}
	if variant.Product.Title != core.ProductTitle || !equalVNDPrice(variant.Price, core.Price) || !matchesCoreOptions(variant.SelectedOptions, core.Color, core.Size) {
		result.VerificationStatus = "CONFLICT"
		result.Reason = "Shopify product title, color, size, or VND price differs from Inventory Core; the existing listing was left unchanged"
		return result
	}
	if core.Currency != "VND" {
		result.VerificationStatus = "CONFLICT"
		result.Reason = "Inventory Core price is not VND; existing listing was left unchanged"
		return result
	}
	result.ExternalProductID, result.ExternalVariantID = variant.Product.ID, variant.ID
	if variant.InventoryItem != nil && inventoryGIDPattern.MatchString(variant.InventoryItem.ID) {
		result.ExternalInventoryItemID = variant.InventoryItem.ID
	}
	result.VerificationStatus = CapabilityVerified
	return result
}

func matchesCoreOptions(options []selectedOption, color, size string) bool {
	values := make(map[string]string, len(options))
	for _, option := range options {
		values[option.Name] = option.Value
	}
	return values["Color"] == color && values["Size"] == size
}

func scopeList(scopes map[string]struct{}) []string {
	items := make([]string, 0, len(scopes))
	for scope := range scopes {
		items = append(items, scope)
	}
	sort.Strings(items)
	return items
}

func statusForScopes(cfg config.ShopifyConfig, requested []string, granted map[string]struct{}, required []string, tokenErr error) (string, string) {
	if !cfg.Enabled || cfg.ClientID == "" || cfg.ClientSecret == "" {
		return CapabilityNotConfigured, "Shopify credentials are not configured"
	}
	if tokenErr != nil {
		return CapabilityFailed, safeShopifyError(tokenErr)
	}
	missing := make([]string, 0)
	for _, scope := range required {
		if !scopeGranted(granted, scope) {
			missing = append(missing, scope)
		}
	}
	if len(missing) == 0 {
		return CapabilityGrantedUntested, "Granted scopes are present; this operation has not been tested yet"
	}
	if len(requested) > 0 {
		requestedMap := make(map[string]struct{}, len(requested))
		for _, item := range requested {
			requestedMap[item] = struct{}{}
		}
		for _, scope := range missing {
			if _, ok := requestedMap[scope]; !ok {
				return CapabilityNotRequested, "Required scope is not listed in SHOPIFY_REQUESTED_SCOPES: " + strings.Join(missing, ", ")
			}
		}
	}
	return CapabilityNotGranted, "Required scope is not in the Shopify token grant: " + strings.Join(missing, ", ")
}

func applyObservation(item *CapabilityEvidence, obs APIObservation) {
	if obs.HTTPStatus > 0 {
		status := obs.HTTPStatus
		item.HTTPStatus = &status
	}
	item.RequestID, item.GraphQLErrors, item.RetryAfter = obs.RequestID, obs.Errors, obs.RetryAfter
	item.RateLimit = obs.RateLimit
	item.RateLimit.DocumentedStatus = "plan_dependent"
	item.RateLimit.DocumentedReference = "https://shopify.dev/docs/apps/build/apis/graphql-admin/rate-limits"
}

func setVerified(item *CapabilityEvidence) {
	now := time.Now().UTC()
	item.VerificationStatus, item.VerifiedAt = CapabilityVerified, &now
	item.Reason = ""
}

func setFailure(item *CapabilityEvidence, err error) {
	var apiErr *ClientError
	if errors.As(err, &apiErr) && apiErr.Code == "MISSING_SCOPE" {
		item.VerificationStatus = CapabilityNotGranted
	} else {
		item.VerificationStatus = CapabilityFailed
	}
	item.Reason = safeShopifyError(err)
}

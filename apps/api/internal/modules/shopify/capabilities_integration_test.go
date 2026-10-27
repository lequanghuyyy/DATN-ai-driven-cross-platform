//go:build integration

package shopify

import (
	"context"
	"testing"
	"time"
)

func TestCapabilityEvidencePersistsIsolatesAndRollsBack(t *testing.T) {
	db := integrationDatabase(t)
	ctx := context.Background()
	partnerDevelopment := true
	verifiedAt := time.Date(2026, 10, 27, 8, 0, 0, 0, time.UTC)
	report := VerificationReport{
		Run: VerificationRun{ChannelID: integrationChannelID, Provider: "shopify", ShopDomain: integrationDomain,
			ShopGID: "gid://shopify/Shop/9001", ShopCurrency: "VND", Environment: "sandbox", APIversion: "2026-10",
			ShopPlanName: "Development", PartnerDevelopment: &partnerDevelopment, RequestedScopes: []string{"read_products"},
			GrantedScopes: []string{"read_products"}, Status: "partial", VerifiedAt: verifiedAt},
		Capabilities: []CapabilityEvidence{{Provider: "shopify", ShopDomain: integrationDomain, Environment: "sandbox",
			CapabilityKey: "product_read", APIversion: "2026-10", Endpoint: "/admin/api/2026-10/graphql.json",
			Operation: "query OctoFlowSandboxSKU", RequiredScopes: []string{"read_products"},
			RequestedScopes: []string{"read_products"}, GrantedScopes: []string{"read_products"},
			VerificationStatus: CapabilityVerified, HTTPStatus: intPointer(200),
			GraphQLErrors: []GraphQLErrorEvidence{}, RequestID: "safe-request-id", VerifiedAt: &verifiedAt,
			RateLimit:         RateLimitObservation{DocumentedStatus: "plan_dependent", Source: "runtime"},
			EvidenceReference: "shopify-api-verification-run/product_read"}},
		SKUs: []SandboxSKUResult{{CanonicalSKU: "SHOE-001-BLK-41", CoreVariantID: integrationVariantID,
			ExternalProductID: "gid://shopify/Product/8001", ExternalVariantID: "gid://shopify/ProductVariant/7001",
			ExternalInventoryItemID: "gid://shopify/InventoryItem/6001", VerificationStatus: CapabilityVerified}},
	}
	saved, err := NewRepository(db.Pool).PersistVerification(ctx, report)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := NewRepository(db.Pool).LatestCapabilityReport(ctx, integrationChannelID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Run.ID != saved.Run.ID || loaded.Run.ShopCurrency != "VND" || loaded.Run.PartnerDevelopment == nil || !*loaded.Run.PartnerDevelopment ||
		len(loaded.Capabilities) != 1 || loaded.Capabilities[0].VerificationStatus != CapabilityVerified ||
		loaded.Capabilities[0].RequestID != "safe-request-id" || len(loaded.SKUs) != 1 || loaded.SKUs[0].ExternalInventoryItemID != "gid://shopify/InventoryItem/6001" {
		t.Fatalf("persisted permission evidence did not round-trip: %+v", loaded)
	}
	if _, err := db.Pool.Exec(ctx, `UPDATE channels SET status='disconnected' WHERE id=$1::uuid`, integrationChannelID); err != nil {
		t.Fatal(err)
	}
	if err := NewRepository(db.Pool).ConfirmVerifiedDevelopmentShop(ctx, saved.Run); err != nil {
		t.Fatalf("verified Development Store identity did not restore its connection state: %v", err)
	}
	capabilityUpdate := loaded.Capabilities[0]
	capabilityUpdate.GraphQLErrors = nil
	if err := NewRepository(db.Pool).UpdateCapabilityEvidence(ctx, saved.Run.ID, capabilityUpdate); err != nil {
		t.Fatalf("empty GraphQL error evidence did not update as an empty array: %v", err)
	}
	var connectionStatus string
	var isPartnerDevelopment bool
	if err := db.Pool.QueryRow(ctx, `SELECT c.status,s.partner_development FROM channels c
		JOIN shopify_connections s ON s.channel_id=c.id WHERE c.id=$1::uuid`, integrationChannelID).
		Scan(&connectionStatus, &isPartnerDevelopment); err != nil || connectionStatus != "connected" || !isPartnerDevelopment {
		t.Fatalf("verified identity was not reflected in connection state: status=%s partner_development=%v err=%v",
			connectionStatus, isPartnerDevelopment, err)
	}
	other, err := NewRepository(db.Pool).LatestCapabilityReport(ctx, "30000000-0000-4000-8000-0000000000f2")
	if err != nil || other.Run.ID != "" || len(other.Capabilities) != 0 || len(other.SKUs) != 0 {
		t.Fatalf("channel evidence leaked across channel boundary: report=%+v err=%v", other, err)
	}
	if _, err := NewRepository(db.Pool).PersistVerification(ctx, report); err != nil {
		t.Fatalf("a repeated verification run did not persist independently: %v", err)
	}
	emptyScopes := report
	emptyScopes.Run.RequestedScopes, emptyScopes.Run.GrantedScopes = nil, nil
	emptyScopes.Capabilities = []CapabilityEvidence{{Provider: "shopify", ShopDomain: integrationDomain, Environment: "sandbox",
		CapabilityKey: "shop_identity", APIversion: "2026-10", Endpoint: "/admin/api/2026-10/graphql.json",
		Operation: "query OctoFlowShopIdentity", VerificationStatus: CapabilityNotConfigured,
		RateLimit:         documentedRateLimitObservation(),
		EvidenceReference: "empty-scope-test"}}
	emptyScopes.SKUs = nil
	if _, err := NewRepository(db.Pool).PersistVerification(ctx, emptyScopes); err != nil {
		t.Fatalf("empty scope evidence did not persist as PostgreSQL empty arrays: %v", err)
	}
	var before int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM shopify_api_verification_runs WHERE channel_id=$1::uuid`, integrationChannelID).Scan(&before); err != nil {
		t.Fatal(err)
	}
	invalid := report
	invalid.Capabilities = []CapabilityEvidence{{Provider: "shopify", ShopDomain: integrationDomain, Environment: "sandbox",
		CapabilityKey: "invalid_capability", APIversion: "2026-10", Endpoint: "/admin/api/2026-10/graphql.json",
		Operation: "test", VerificationStatus: "INVALID_STATUS", GraphQLErrors: []GraphQLErrorEvidence{},
		RateLimit: documentedRateLimitObservation(), EvidenceReference: "rollback-test"}}
	if _, err := NewRepository(db.Pool).PersistVerification(ctx, invalid); err == nil {
		t.Fatal("invalid evidence unexpectedly committed")
	}
	var after int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM shopify_api_verification_runs WHERE channel_id=$1::uuid`, integrationChannelID).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if after != before {
		t.Fatalf("failed evidence transaction left a partial run: before=%d after=%d", before, after)
	}
}

func intPointer(value int) *int { return &value }

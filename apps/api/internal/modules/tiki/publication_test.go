package tiki

import (
	"encoding/json"
	"strings"
	"testing"
)

func completePublicationSpec() *PublicationSpec {
	return &PublicationSpec{
		CategoryID: "12345678901234567890123456789012", BrandID: "9007199254740993",
		Attributes: map[string]string{"origin": "viet nam"}, Certificates: []Certificate{},
		ImageURLs: []string{"https://cdn.tikicdn.com/media/product.jpg"}, OperationModel: "dropship",
		WarehouseIDs: []string{"9007199254740993"}, OptionAttributes: []string{}, InitialState: "inactive",
	}
}

func TestTikiPublicationConfigurationIsNotWriteEvidence(t *testing.T) {
	spec := completePublicationSpec()
	if !ValidPublicationSpec(spec) {
		t.Fatal("exact-string configuration rejected")
	}
	core := PublicationProjection{Name: "Core name", Description: "Core content", Currency: "VND",
		Variants: []PublicationVariant{{SKU: "CORE-A", Price: "90071992547409", Source: "channel_override"}}}
	found := map[string]bool{}
	for _, issue := range PublicationIssues(spec, core, "draft") {
		found[issue.Code] = true
	}
	for _, code := range []string{"TIKI_CREATE_WRITE_DISABLED", "TIKI_CATEGORY_SCHEMA_UNVERIFIED",
		"TIKI_DOCUMENT_REQUIREMENTS_UNVERIFIED", "TIKI_WAREHOUSE_SCOPE_UNVERIFIED",
		"TIKI_SAFE_CREATE_UNVERIFIED", "TIKI_CREATE_RECOVERY_UNVERIFIED"} {
		if !found[code] {
			t.Fatalf("configuration silently granted capability: %s", code)
		}
	}
	raw, _ := json.Marshal(spec)
	if !strings.Contains(string(raw), `"brand_id":"9007199254740993"`) {
		t.Fatal("identifier passed through a floating-point number")
	}
	for _, operation := range []string{"price_sync", "catalog_sync", "publish", "unpublish", "inventory_sync"} {
		if len(PublicationIssues(spec, core, operation)) == 0 {
			t.Fatalf("%s bypassed mutation preflight", operation)
		}
	}
}

func TestTikiPublicationTrustBoundary(t *testing.T) {
	for _, unsafe := range []string{"http://cdn.tikicdn.com/a", "https://localhost/a", "https://127.0.0.1/a",
		"https://10.0.0.1/a", "https://169.254.169.254/a", "https://media.internal/a",
		"https://user:password@cdn.tikicdn.com/a", "https://cdn.tikicdn.com/a?token=secret", "file:///image"} {
		spec := completePublicationSpec()
		spec.ImageURLs = []string{unsafe}
		if ValidPublicationSpec(spec) {
			t.Errorf("unsafe persisted media URL accepted: %s", unsafe)
		}
	}
	for _, mutate := range []func(*PublicationSpec){
		func(s *PublicationSpec) { s.CategoryID = "1e5" },
		func(s *PublicationSpec) { s.InitialState = "active" },
		func(s *PublicationSpec) { s.OperationModel = "guessed" },
		func(s *PublicationSpec) { s.Attributes = nil },
		func(s *PublicationSpec) { s.Attributes["origin"] = strings.Repeat("x", 2049) },
		func(s *PublicationSpec) { s.WarehouseIDs = []string{""} },
		func(s *PublicationSpec) { s.WarehouseIDs = []string{"1", "1"} },
		func(s *PublicationSpec) { s.OptionAttributes = []string{"size", "color", "model"} },
	} {
		spec := completePublicationSpec()
		mutate(spec)
		if ValidPublicationSpec(spec) {
			t.Fatal("invalid channel configuration accepted")
		}
	}
}

func TestTikiPublicationMissingDataAndExactPrices(t *testing.T) {
	core := PublicationProjection{Currency: "USD", Variants: []PublicationVariant{{SKU: "CORE-A", Price: "1.25"}}}
	issues := PublicationIssues(nil, core, "draft")
	found := map[string]bool{}
	for _, issue := range issues {
		found[issue.Code] = true
	}
	for _, code := range []string{"TIKI_CONFIGURATION_REQUIRED", "TIKI_CHANNEL_PRICE_REQUIRED", "TIKI_CURRENCY_UNVERIFIED", "TIKI_CORE_CONTENT_REQUIRED"} {
		if !found[code] {
			t.Fatalf("missing explicit data blocker: %s", code)
		}
	}
}

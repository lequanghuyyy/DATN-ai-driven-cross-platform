package channels

import "testing"

func TestFeatureStateRequiresConfigConnectionAndLiveVerification(t *testing.T) {
	tests := []struct {
		name           string
		supported      bool
		implemented    bool
		enabled        bool
		connection     string
		evidence       string
		wantExecutable bool
		wantReason     string
	}{
		{name: "verified and enabled", supported: true, implemented: true, enabled: true, connection: StatusConnected, evidence: "VERIFIED", wantExecutable: true},
		{name: "configured without live evidence", supported: true, implemented: true, enabled: true, connection: StatusConnected, evidence: "GRANTED_UNTESTED", wantReason: "LIVE_VERIFICATION_REQUIRED"},
		{name: "missing evidence", supported: true, implemented: true, enabled: true, connection: StatusConnected, wantReason: "CAPABILITY_NOT_VERIFIED"},
		{name: "feature disabled", supported: true, implemented: true, connection: StatusConnected, evidence: "VERIFIED", wantReason: "FEATURE_DISABLED"},
		{name: "disconnected", supported: true, implemented: true, enabled: true, evidence: "VERIFIED", wantReason: "CHANNEL_NOT_CONNECTED"},
		{name: "scope denied", supported: true, implemented: true, enabled: true, connection: StatusConnected, evidence: "NOT_GRANTED", wantReason: "SCOPE_NOT_GRANTED"},
		{name: "operation not implemented", supported: true, enabled: true, connection: StatusConnected, evidence: "VERIFIED", wantReason: "OPERATION_NOT_IMPLEMENTED"},
		{name: "not supported by platform", implemented: true, enabled: true, connection: StatusConnected, evidence: "VERIFIED", wantReason: "NOT_SUPPORTED"},
		{name: "connector did not verify support", supported: true, implemented: true, enabled: true, connection: StatusConnected, evidence: "NOT_SUPPORTED", wantReason: "CONNECTOR_CAPABILITY_UNSUPPORTED"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			state := featureState(test.supported, test.implemented, test.enabled, test.connection, test.evidence)
			if got := state["can_execute"]; got != test.wantExecutable {
				t.Fatalf("can_execute = %v, want %v", got, test.wantExecutable)
			}
			if test.wantReason != "" && state["reason_code"] != test.wantReason {
				t.Fatalf("reason_code = %v, want %s", state["reason_code"], test.wantReason)
			}
			if state["supported_by_platform"] != test.supported || state["implemented_in_connector"] != test.implemented ||
				state["enabled_by_config"] != test.enabled || state["connection_ready"] != (test.connection == StatusConnected) {
				t.Fatalf("capability gates do not preserve input facts: %#v", state)
			}
		})
	}
	unsupportedEbayProduct := featureStateWithUnimplementedCode(true, false, true, StatusConnected, "VERIFIED", "PRODUCT_PUBLISH_NOT_IMPLEMENTED")
	if unsupportedEbayProduct["can_execute"] != false || unsupportedEbayProduct["reason_code"] != "PRODUCT_PUBLISH_NOT_IMPLEMENTED" {
		t.Fatalf("unsupported eBay publication implementation was not explicit: %#v", unsupportedEbayProduct)
	}
}

func TestProductActionsRequireVerifiedConnectorEvidence(t *testing.T) {
	repository := (&Repository{}).WithRuntimeFeatures(RuntimeFeatures{
		ShopifyProductWrite: true, ShopifyPublicationWrite: true, ShopifyInventoryWrite: true,
	})
	actions := repository.productActions("shopify", StatusConnected, EnvironmentSandbox, map[string]string{
		"product_write": "GRANTED_UNTESTED", "publication_write": "VERIFIED", "inventory_write": "NOT_GRANTED",
	})
	if actions.Draft || actions.Publish || actions.CatalogSync || actions.PriceSync || actions.Inventory {
		t.Fatalf("unverified/denied capabilities enabled actions: %+v", actions)
	}
	verified := repository.productActions("shopify", StatusConnected, EnvironmentSandbox, map[string]string{
		"product_write": "VERIFIED", "publication_write": "VERIFIED", "inventory_write": "VERIFIED",
	})
	if !verified.Draft || !verified.Publish || !verified.CatalogSync || !verified.PriceSync || !verified.Inventory {
		t.Fatalf("verified configured capabilities did not enable their actions: %+v", verified)
	}
	if verified.Retry {
		t.Fatal("product summary advertised retry without an exact safe job identity")
	}
	unsupported := repository.productActions("ebay", StatusConnected, EnvironmentSandbox, map[string]string{"product_publish": "NOT_SUPPORTED"})
	if unsupported.Publish || unsupported.Draft || unsupported.CatalogSync || unsupported.PriceSync {
		t.Fatalf("unsupported connector capability enabled product actions: %+v", unsupported)
	}
	simulator := (&Repository{}).WithRuntimeFeatures(RuntimeFeatures{SimulatorInventoryWrite: true})
	simulatedActions := simulator.productActions("shop-a", StatusConnected, EnvironmentSimulated, nil)
	if !simulatedActions.Inventory || simulatedActions.CatalogSync || simulatedActions.Publish || simulatedActions.Draft {
		t.Fatalf("simulator exposed an unsupported product mutation: %+v", simulatedActions)
	}
}

func TestChannelsFilterValidation(t *testing.T) {
	for _, state := range []string{"all", "not_published", "draft", "syncing", "active", "needs_attention", "stopped"} {
		if !validProductState(state) {
			t.Errorf("product state %q was rejected", state)
		}
	}
	if validProductState("secret") {
		t.Fatal("unknown product state was accepted")
	}
	for _, domain := range []string{"", "catalog", "price", "inventory", "order"} {
		if !validActivityFilter(domain, "") {
			t.Errorf("activity domain %q was rejected", domain)
		}
	}
	if validActivityFilter("all", "") {
		t.Fatal("unknown activity domain was accepted")
	}
	for _, state := range []string{"preflight_failed", "publishing", "sync_pending", "verification_pending", "observed", "ignored", "skipped", "received", "rejected"} {
		if !validActivityFilter("", state) {
			t.Errorf("activity state %q was rejected", state)
		}
	}
}

func TestOrderPollCapabilityIsConnectorSpecificAndFailClosed(t *testing.T) {
	repository := (&Repository{}).WithRuntimeFeatures(RuntimeFeatures{
		ShopifyOrderPolling: true, WooCommerceOrderImport: true,
	})
	if !repository.orderPollEnabled("shopify") || repository.orderPollEnabled("ebay") ||
		!repository.orderPollEnabled("woocommerce") || repository.orderPollEnabled("simulator") {
		t.Fatal("manual polling capability did not respect connector configuration")
	}
}

package ebay

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/httpjson"
)

type Integration struct {
	Config         config.EbayConfig
	Repo           *Repository
	Client         *Client
	Pool           *pgxpool.Pool
	Inbound        InboundReceiver
	Timeout        time.Duration
	FrontendOrigin string
}

func (h Integration) Status(w http.ResponseWriter, r *http.Request) {
	if h.Repo == nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "EBAY_UNAVAILABLE", "eBay integration is not available")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	connections, err := h.Repo.ListConnections(ctx)
	if err != nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "EBAY_STATUS_UNAVAILABLE", "Could not read eBay connection status")
		return
	}
	h.write(w, http.StatusOK, Status{Enabled: h.Config.Enabled, Environment: "sandbox", MarketplaceID: h.Config.MarketplaceID, InventoryWriteEnabled: h.Config.InventoryWriteEnabled, ProductPublishEnabled: h.Config.ProductPublishEnabled, OrderWriteEnabled: h.Config.OrderWriteEnabled, Connections: connections})
}

func (h Integration) OAuthStart(w http.ResponseWriter, r *http.Request) {
	if !h.Config.Enabled || h.Client == nil || h.Repo == nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "EBAY_NOT_CONFIGURED", "eBay Sandbox is not configured. Configure the backend credentials and RuName first.")
		return
	}
	principal, ok := auth.PrincipalFromContext(r.Context())
	if !ok || principal.ID == "" {
		httpjson.WriteError(w, http.StatusUnauthorized, "AUTHENTICATION_REQUIRED", "Sign in as an administrator to connect eBay")
		return
	}
	stateBytes := make([]byte, 32)
	if _, err := rand.Read(stateBytes); err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "EBAY_OAUTH_UNAVAILABLE", "Could not start eBay authorization")
		return
	}
	state := base64.RawURLEncoding.EncodeToString(stateBytes)
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	if err := h.Repo.CreateState(ctx, state, principal.ID, time.Now().Add(10*time.Minute)); err != nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "EBAY_OAUTH_UNAVAILABLE", "Could not start eBay authorization")
		return
	}
	h.write(w, http.StatusOK, map[string]any{"authorization_url": h.Client.AuthorizationURL(state), "expires_in_seconds": 600, "environment": "sandbox"})
}

// OAuthCallback has no browser session by design: the eBay-issued RuName is the callback.
// A cryptographically-random, one-time, short-lived state is the CSRF and replay boundary.
func (h Integration) OAuthCallback(w http.ResponseWriter, r *http.Request) {
	if !h.Config.Enabled || h.Client == nil || h.Repo == nil {
		h.callbackError(w, r, "not_configured")
		return
	}
	state := r.URL.Query().Get("state")
	providerError := r.URL.Query().Get("error")
	outcome := "failed"
	if providerError != "" {
		outcome = "denied"
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	_, err := h.Repo.ConsumeState(ctx, state, outcome)
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "EBAY_OAUTH_STATE_INVALID", "eBay authorization expired or has already been used. Start the connection again.")
		return
	}
	if providerError != "" {
		_ = h.Repo.SetStateOutcome(ctx, state, "denied")
		h.redirect(w, r, "denied", "")
		return
	}
	code := r.URL.Query().Get("code")
	if code == "" || len(code) > 4096 {
		h.callbackError(w, r, "invalid_response")
		return
	}
	tokens, err := h.Client.ExchangeCode(ctx, code)
	if err != nil {
		h.callbackError(w, r, oauthFailureCode(err))
		return
	}
	granted := grantedScopes(tokens.Scope)
	if len(granted) == 0 {
		// eBay may omit scope when the grant matches the consent request.
		granted = append([]string(nil), h.Client.RequestedScopes()...)
	}
	for _, scope := range h.Client.RequestedScopes() {
		if !scopeGranted(granted, scope) {
			h.callbackError(w, r, "missing_scope")
			return
		}
	}
	// Persist the scopes established by the consent request when eBay omitted the
	// optional scope field, so later status and refresh flows retain the same grant.
	tokens.Scope = strings.Join(granted, " ")
	identity, _, err := h.Client.GetUser(ctx, tokens.AccessToken)
	if err != nil || identity.UserID == "" {
		h.callbackError(w, r, "identity_verification_failed")
		return
	}
	// This seller check is read-only; a Sandbox account that is authorized but not registered
	// to sell can connect, then appears as not ready in verification evidence.
	connection, err := h.Repo.SaveConnection(ctx, identity, h.Config.MarketplaceID, tokens)
	if err != nil {
		h.callbackError(w, r, "connection_save_failed")
		return
	}
	_ = h.Repo.SetStateOutcome(ctx, state, "connected")
	h.redirect(w, r, "connected", connection.ChannelID)
}

func (h Integration) Verify(w http.ResponseWriter, r *http.Request) {
	if !h.Config.Enabled || h.Repo == nil || h.Client == nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "EBAY_NOT_CONFIGURED", "eBay Sandbox is not configured")
		return
	}
	channelID := chi.URLParam(r, "channelId")
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	run, err := h.verify(ctx, channelID)
	if err != nil {
		var apiErr *APIError
		if errors.As(err, &apiErr) {
			status := http.StatusBadGateway
			if apiErr.Code == "AUTHORIZATION_REQUIRED" || apiErr.Code == "REFRESH_TOKEN_INVALID" {
				status = http.StatusConflict
			} else if apiErr.Code == "MISSING_SCOPE" {
				status = http.StatusForbidden
			}
			httpjson.WriteError(w, status, "EBAY_"+apiErr.Code, apiErr.Error())
			return
		}
		if errors.Is(err, ErrNotConnected) {
			httpjson.WriteError(w, http.StatusConflict, "EBAY_NOT_CONNECTED", "This channel has no connected eBay seller account")
			return
		}
		httpjson.WriteError(w, http.StatusServiceUnavailable, "EBAY_VERIFICATION_UNAVAILABLE", "Could not safely save eBay verification evidence")
		return
	}
	h.write(w, http.StatusOK, run)
}

func (h Integration) verify(ctx context.Context, channelID string) (VerificationRun, error) {
	token, err := h.Repo.AccessToken(ctx, channelID, h.Client)
	if err != nil {
		return VerificationRun{}, err
	}
	var sellerID string
	var scopes []string
	if err = h.Pool.QueryRow(ctx, `SELECT seller_user_id,granted_scopes FROM ebay_connections WHERE channel_id=$1::uuid`, channelID).Scan(&sellerID, &scopes); err != nil {
		return VerificationRun{}, err
	}
	evidence := make([]VerificationEvidence, 0, 12)
	status := "VERIFIED"
	run := VerificationRun{ChannelID: channelID, Status: status}
	failureCode := ""
	var sellerReady bool
	identity, identityObs, identityErr := h.Client.GetUser(ctx, token)
	identityStatus, identityCode := observeResult(identityObs, identityErr)
	if identityErr == nil && (identity.UserID == "" || identity.UserID != sellerID) {
		identityStatus = "FAILED"
		identityCode = "SELLER_IDENTITY_MISMATCH"
		identityErr = &APIError{Code: "REMOTE_VALIDATION_ERROR"}
	}
	evidence = append(evidence, VerificationEvidence{Key: "account_identity", Operation: "GET /commerce/identity/v1/user/", RequiredScopes: []string{requiredReadScopes[0]}, GrantedScopes: scopes, Status: capabilityStatus(identityStatus, scopes, requiredReadScopes[0]), HTTPStatus: identityObs.HTTPStatus, RequestID: identityObs.RequestID, ErrorCode: identityCode, EvidenceReference: "ebay-verifications/" + channelID + "/account_identity"})
	if identityErr != nil {
		status = "FAILED"
		failureCode = identityCode
	}
	privileges, privilegeObs, privilegeErr := h.Client.GetPrivileges(ctx, token)
	privilegeStatus, privilegeCode := observeResult(privilegeObs, privilegeErr)
	if privilegeErr == nil {
		ready := privileges.SellerRegistrationCompleted
		sellerReady = ready
		run.SellerRegistrationCompleted = &ready
		if !ready {
			privilegeStatus = "FAILED"
			privilegeCode = "SELLER_NOT_READY"
		}
	}
	evidence = append(evidence, VerificationEvidence{Key: "seller_account", Operation: "GET /sell/account/v1/privilege/", RequiredScopes: []string{requiredReadScopes[1]}, GrantedScopes: scopes, Status: capabilityStatus(privilegeStatus, scopes, requiredReadScopes[1]), HTTPStatus: privilegeObs.HTTPStatus, RequestID: privilegeObs.RequestID, ErrorCode: privilegeCode, EvidenceReference: "ebay-verifications/" + channelID + "/seller_account"})
	if privilegeErr != nil || !sellerReady {
		status = "FAILED"
		if failureCode == "" {
			failureCode = privilegeCode
			if failureCode == "" {
				failureCode = "SELLER_NOT_READY"
			}
		}
	}
	items, itemsObs, itemsErr := h.Client.GetInventoryItems(ctx, token, 25, 0)
	itemsStatus, itemsCode := observeResult(itemsObs, itemsErr)
	evidence = append(evidence, VerificationEvidence{Key: "inventory_items_read", Operation: "GET /sell/inventory/v1/inventory_item", RequiredScopes: []string{requiredReadScopes[2]}, GrantedScopes: scopes, Status: capabilityStatus(itemsStatus, scopes, requiredReadScopes[2]), HTTPStatus: itemsObs.HTTPStatus, RequestID: itemsObs.RequestID, ErrorCode: itemsCode, EvidenceReference: "ebay-verifications/" + channelID + "/inventory_items_read"})
	if itemsErr != nil {
		status = "FAILED"
		if failureCode == "" {
			failureCode = itemsCode
		}
	}
	offersStatus, offersCode, offersHTTP, offersRequestID := "GRANTED_UNTESTED", "", 0, ""
	if scopeGranted(scopes, requiredReadScopes[2]) && itemsErr == nil && len(items.InventoryItems) > 0 {
		offers, obs, callErr := h.Client.GetOffers(ctx, token, items.InventoryItems[0].SKU, 25, 0)
		_ = offers
		offersHTTP, offersRequestID = obs.HTTPStatus, obs.RequestID
		offersStatus, offersCode = observeResult(obs, callErr)
		if callErr != nil {
			status = "FAILED"
			if failureCode == "" {
				failureCode = offersCode
			}
		}
	} else if !scopeGranted(scopes, requiredReadScopes[2]) {
		offersStatus = "NOT_GRANTED"
	} else if itemsErr != nil {
		offersStatus = "GRANTED_UNTESTED"
	}
	evidence = append(evidence, VerificationEvidence{Key: "offers_read", Operation: "GET /sell/inventory/v1/offer?sku=…", RequiredScopes: []string{requiredReadScopes[2]}, GrantedScopes: scopes, Status: offersStatus, HTTPStatus: offersHTTP, RequestID: offersRequestID, ErrorCode: offersCode, EvidenceReference: "ebay-verifications/" + channelID + "/offers_read"})
	locations, locationsObs, locationsErr := h.Client.GetInventoryLocations(ctx, token, 25, 0)
	_ = locations
	locationsStatus, locationsCode := observeResult(locationsObs, locationsErr)
	evidence = append(evidence, VerificationEvidence{Key: "inventory_locations_read", Operation: "GET /sell/inventory/v1/location", RequiredScopes: []string{requiredReadScopes[2]}, GrantedScopes: scopes, Status: capabilityStatus(locationsStatus, scopes, requiredReadScopes[2]), HTTPStatus: locationsObs.HTTPStatus, RequestID: locationsObs.RequestID, ErrorCode: locationsCode, EvidenceReference: "ebay-verifications/" + channelID + "/inventory_locations_read"})
	if locationsErr != nil {
		status = "FAILED"
		if failureCode == "" {
			failureCode = locationsCode
		}
	}
	if locationsErr == nil && len(locations.Locations) == 0 {
		locationsStatus, locationsCode = "FAILED", "INVENTORY_LOCATION_MISSING"
	}
	evidence[len(evidence)-1].Status = locationsStatus
	evidence[len(evidence)-1].ErrorCode = locationsCode
	policyEvidence := []struct {
		key, operation string
		count          int
		obs            Observation
		err            error
	}{
		{key: "payment_policies", operation: "GET /sell/account/v1/payment_policy", count: -1},
		{key: "fulfillment_policies", operation: "GET /sell/account/v1/fulfillment_policy", count: -1},
		{key: "return_policies", operation: "GET /sell/account/v1/return_policy", count: -1},
	}
	paymentPolicies, paymentObs, paymentErr := h.Client.GetPaymentPolicies(ctx, token, h.Config.MarketplaceID)
	policyEvidence[0].count, policyEvidence[0].obs, policyEvidence[0].err = len(paymentPolicies), paymentObs, paymentErr
	fulfillmentPolicies, fulfillmentObs, fulfillmentErr := h.Client.GetFulfillmentPolicies(ctx, token, h.Config.MarketplaceID)
	policyEvidence[1].count, policyEvidence[1].obs, policyEvidence[1].err = len(fulfillmentPolicies), fulfillmentObs, fulfillmentErr
	returnPolicies, returnObs, returnErr := h.Client.GetReturnPolicies(ctx, token, h.Config.MarketplaceID)
	policyEvidence[2].count, policyEvidence[2].obs, policyEvidence[2].err = len(returnPolicies), returnObs, returnErr
	for _, check := range policyEvidence {
		checkStatus, checkCode := observeResult(check.obs, check.err)
		if check.err == nil && check.count == 0 {
			checkStatus, checkCode = "FAILED", "BUSINESS_POLICY_MISSING"
		}
		evidence = append(evidence, VerificationEvidence{Key: check.key, Operation: check.operation,
			RequiredScopes: []string{requiredReadScopes[1]}, GrantedScopes: scopes,
			Status: capabilityStatus(checkStatus, scopes, requiredReadScopes[1]), HTTPStatus: check.obs.HTTPStatus,
			RequestID: check.obs.RequestID, ErrorCode: checkCode, EvidenceReference: "ebay-verifications/" + channelID + "/" + check.key})
	}
	programs, programsObs, programsErr := h.Client.GetOptedInPrograms(ctx, token)
	programStatus, programCode := observeResult(programsObs, programsErr)
	if programsErr == nil {
		optedIn := false
		for _, program := range programs.Programs {
			if program.ProgramType == "SELLING_POLICY_MANAGEMENT" && (program.MarketplaceID == "" || program.MarketplaceID == h.Config.MarketplaceID) {
				optedIn = true
				break
			}
		}
		if !optedIn {
			programStatus, programCode = "FAILED", "SELLING_POLICY_OPT_IN_REQUIRED"
		}
	}
	evidence = append(evidence, VerificationEvidence{Key: "selling_policy_opt_in", Operation: "GET /sell/account/v1/program/get_opted_in_programs",
		RequiredScopes: []string{requiredReadScopes[1]}, GrantedScopes: scopes, Status: capabilityStatus(programStatus, scopes, requiredReadScopes[1]),
		HTTPStatus: programsObs.HTTPStatus, RequestID: programsObs.RequestID, ErrorCode: programCode,
		EvidenceReference: "ebay-verifications/" + channelID + "/selling_policy_opt_in"})
	from := time.Now().UTC().Add(-24 * time.Hour)
	orders, ordersObs, ordersErr := h.Client.GetOrders(ctx, token, from, time.Now().UTC(), 25, 0)
	_ = orders
	ordersStatus, ordersCode := observeResult(ordersObs, ordersErr)
	evidence = append(evidence, VerificationEvidence{Key: "orders_read", Operation: "GET /sell/fulfillment/v1/order", RequiredScopes: []string{requiredReadScopes[3]}, GrantedScopes: scopes, Status: capabilityStatus(ordersStatus, scopes, requiredReadScopes[3]), HTTPStatus: ordersObs.HTTPStatus, RequestID: ordersObs.RequestID, ErrorCode: ordersCode, EvidenceReference: "ebay-verifications/" + channelID + "/orders_read"})
	if ordersErr != nil {
		status = "FAILED"
		if failureCode == "" {
			failureCode = ordersCode
		}
	}
	writeStatus := func(enabled bool, scope string) (string, string) {
		if !enabled {
			return "NOT_REQUESTED", "WRITE_DISABLED"
		}
		if !scopeGranted(scopes, scope) {
			return "NOT_GRANTED", "MISSING_SCOPE"
		}
		return "GRANTED_UNTESTED", "REMOTE_WRITE_NOT_VERIFIED"
	}
	inventoryWriteStatus, inventoryWriteCode := writeStatus(h.Config.InventoryWriteEnabled, scopeInventoryWrite)
	productPublishStatus, productPublishCode := writeStatus(h.Config.ProductPublishEnabled, scopeInventoryWrite)
	fulfillmentWriteStatus, fulfillmentWriteCode := writeStatus(h.Config.OrderWriteEnabled, scopeFulfillmentWrite)
	evidence = append(evidence,
		VerificationEvidence{Key: "inventory_write", Operation: "POST /sell/inventory/v1/bulk_update_price_quantity", RequiredScopes: []string{scopeInventoryWrite}, GrantedScopes: scopes, Status: inventoryWriteStatus, ErrorCode: inventoryWriteCode, EvidenceReference: "ebay-verifications/" + channelID + "/inventory_write"},
		VerificationEvidence{Key: "product_publish", Operation: "Inventory Item, Inventory Item Group, Offer create/update/publish/withdraw", RequiredScopes: []string{scopeInventoryWrite}, GrantedScopes: scopes, Status: productPublishStatus, ErrorCode: productPublishCode, EvidenceReference: "ebay-verifications/" + channelID + "/product_publish"},
		VerificationEvidence{Key: "fulfillment_write", Operation: "POST /sell/fulfillment/v1/order/{orderId}/shipping_fulfillment", RequiredScopes: []string{scopeFulfillmentWrite}, GrantedScopes: scopes, Status: fulfillmentWriteStatus, ErrorCode: fulfillmentWriteCode, EvidenceReference: "ebay-verifications/" + channelID + "/fulfillment_write"},
		VerificationEvidence{Key: "notifications", Operation: "eBay Commerce Notification API topic discovery and subscription", RequiredScopes: []string{scopeNotificationSub}, GrantedScopes: scopes, Status: "NOT_SUPPORTED", ErrorCode: "CAPABILITY_UNAVAILABLE", EvidenceReference: "ebay-verifications/" + channelID + "/notifications"},
	)
	run.Status = status
	if status != "VERIFIED" {
		run.SafeErrorCode = firstNonEmpty(failureCode, "REMOTE_VERIFICATION_FAILED")
	}
	return h.Repo.SaveVerification(ctx, run, evidence)
}

func observeResult(obs Observation, err error) (string, string) {
	if err == nil {
		return "VERIFIED", ""
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		if apiErr.Code == "MISSING_SCOPE" {
			return "NOT_GRANTED", apiErr.Code
		}
		return "FAILED", apiErr.Code
	}
	return "FAILED", "REMOTE_TIMEOUT"
}
func capabilityStatus(status string, granted []string, scope string) string {
	if status == "FAILED" || status == "DENIED" {
		return status
	}
	if !scopeGranted(granted, scope) {
		return "NOT_GRANTED"
	}
	return status
}
func oauthFailureCode(err error) string {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.Code
	}
	return "REMOTE_TIMEOUT"
}

func (h Integration) InventoryItems(w http.ResponseWriter, r *http.Request) {
	channelID := chi.URLParam(r, "channelId")
	limit, offset := pageParams(r, 25, 200)
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	token, err := h.Repo.AccessToken(ctx, channelID, h.Client)
	if err != nil {
		h.readError(w, err)
		return
	}
	page, obs, err := h.Client.GetInventoryItems(ctx, token, limit, offset)
	if err != nil {
		_ = obs
		h.readError(w, err)
		return
	}
	h.write(w, http.StatusOK, page)
}
func (h Integration) Offers(w http.ResponseWriter, r *http.Request) {
	channelID := chi.URLParam(r, "channelId")
	sku := strings.TrimSpace(r.URL.Query().Get("sku"))
	if sku == "" || len(sku) > 50 {
		httpjson.WriteError(w, http.StatusBadRequest, "EBAY_SKU_REQUIRED", "A valid eBay inventory SKU is required")
		return
	}
	limit, offset := pageParams(r, 25, 200)
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	token, err := h.Repo.AccessToken(ctx, channelID, h.Client)
	if err != nil {
		h.readError(w, err)
		return
	}
	page, obs, err := h.Client.GetOffers(ctx, token, sku, limit, offset)
	if err != nil {
		_ = obs
		h.readError(w, err)
		return
	}
	h.write(w, http.StatusOK, page)
}

func (h Integration) OfferDetail(w http.ResponseWriter, r *http.Request) {
	offerID := strings.TrimSpace(chi.URLParam(r, "offerId"))
	if offerID == "" || len(offerID) > 128 {
		httpjson.WriteError(w, http.StatusBadRequest, "EBAY_INVALID_OFFER_ID", "A valid eBay offer ID is required")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	token, err := h.Repo.AccessToken(ctx, chi.URLParam(r, "channelId"), h.Client)
	if err != nil {
		h.readError(w, err)
		return
	}
	offer, _, err := h.Client.GetOffer(ctx, token, offerID)
	if err != nil {
		h.readError(w, err)
		return
	}
	h.write(w, http.StatusOK, offer)
}

func (h Integration) InventoryLocations(w http.ResponseWriter, r *http.Request) {
	channelID := chi.URLParam(r, "channelId")
	limit, offset := pageParams(r, 25, 200)
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	token, err := h.Repo.AccessToken(ctx, channelID, h.Client)
	if err != nil {
		h.readError(w, err)
		return
	}
	page, _, err := h.Client.GetInventoryLocations(ctx, token, limit, offset)
	if err != nil {
		h.readError(w, err)
		return
	}
	h.write(w, http.StatusOK, page)
}

type EbayPolicies struct {
	MarketplaceID           string           `json:"marketplace_id"`
	PaymentPolicies         []BusinessPolicy `json:"payment_policies"`
	FulfillmentPolicies     []BusinessPolicy `json:"fulfillment_policies"`
	ReturnPolicies          []BusinessPolicy `json:"return_policies"`
	PolicyManagementEnabled bool             `json:"policy_management_enabled"`
	PaymentErrorCode        string           `json:"payment_error_code,omitempty"`
	FulfillmentErrorCode    string           `json:"fulfillment_error_code,omitempty"`
	ReturnErrorCode         string           `json:"return_error_code,omitempty"`
	ProgramErrorCode        string           `json:"program_error_code,omitempty"`
}

// Policies reads current marketplace policies and program opt-in state. It never creates or
// changes seller policies; a missing policy is shown as an operator action on the account.
func (h Integration) Policies(w http.ResponseWriter, r *http.Request) {
	if !h.Config.Enabled || h.Repo == nil || h.Client == nil {
		h.readUnavailable(w)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	token, err := h.Repo.AccessToken(ctx, chi.URLParam(r, "channelId"), h.Client)
	if err != nil {
		h.readError(w, err)
		return
	}
	result := EbayPolicies{MarketplaceID: h.Config.MarketplaceID, PaymentPolicies: []BusinessPolicy{}, FulfillmentPolicies: []BusinessPolicy{}, ReturnPolicies: []BusinessPolicy{}}
	result.PaymentPolicies, _, err = h.Client.GetPaymentPolicies(ctx, token, h.Config.MarketplaceID)
	result.PaymentErrorCode = ebaySafeErrorCode(err)
	result.FulfillmentPolicies, _, err = h.Client.GetFulfillmentPolicies(ctx, token, h.Config.MarketplaceID)
	result.FulfillmentErrorCode = ebaySafeErrorCode(err)
	result.ReturnPolicies, _, err = h.Client.GetReturnPolicies(ctx, token, h.Config.MarketplaceID)
	result.ReturnErrorCode = ebaySafeErrorCode(err)
	programs, _, err := h.Client.GetOptedInPrograms(ctx, token)
	result.ProgramErrorCode = ebaySafeErrorCode(err)
	if err == nil {
		for _, program := range programs.Programs {
			if program.ProgramType == "SELLING_POLICY_MANAGEMENT" && (program.MarketplaceID == "" || program.MarketplaceID == h.Config.MarketplaceID) {
				result.PolicyManagementEnabled = true
				break
			}
		}
	}
	h.write(w, http.StatusOK, result)
}

func (h Integration) CategoryTree(w http.ResponseWriter, r *http.Request) {
	h.readTaxonomy(w, r, func(ctx context.Context, token string) (json.RawMessage, Observation, error) {
		marketplaceID := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("marketplace_id")))
		if marketplaceID == "" {
			marketplaceID = h.Config.MarketplaceID
		}
		return h.Client.GetDefaultCategoryTree(ctx, token, marketplaceID)
	})
}

func (h Integration) CategorySuggestions(w http.ResponseWriter, r *http.Request) {
	treeID := strings.TrimSpace(r.URL.Query().Get("tree_id"))
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	h.readTaxonomy(w, r, func(ctx context.Context, token string) (json.RawMessage, Observation, error) {
		return h.Client.GetCategorySuggestions(ctx, token, treeID, query)
	})
}

func (h Integration) CategoryAspects(w http.ResponseWriter, r *http.Request) {
	treeID := strings.TrimSpace(r.URL.Query().Get("tree_id"))
	categoryID := strings.TrimSpace(r.URL.Query().Get("category_id"))
	h.readTaxonomy(w, r, func(ctx context.Context, token string) (json.RawMessage, Observation, error) {
		return h.Client.GetCategoryAspects(ctx, token, treeID, categoryID)
	})
}

func (h Integration) readTaxonomy(w http.ResponseWriter, r *http.Request, read func(context.Context, string) (json.RawMessage, Observation, error)) {
	if !h.Config.Enabled || h.Repo == nil || h.Client == nil {
		h.readUnavailable(w)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	token, err := h.Repo.AccessToken(ctx, chi.URLParam(r, "channelId"), h.Client)
	if err != nil {
		h.readError(w, err)
		return
	}
	data, observation, err := read(ctx, token)
	if err != nil {
		h.readError(w, err)
		return
	}
	h.write(w, http.StatusOK, map[string]any{"data": data, "http_status": observation.HTTPStatus, "request_id": observation.RequestID})
}

type inventoryLocationRequest struct {
	MerchantLocationKey string `json:"merchant_location_key"`
	Name                string `json:"name"`
	City                string `json:"city"`
	StateOrProvince     string `json:"state_or_province"`
	PostalCode          string `json:"postal_code"`
	Country             string `json:"country"`
	Confirm             bool   `json:"confirm"`
}

func (h Integration) CreateInventoryLocation(w http.ResponseWriter, r *http.Request) {
	if !h.Config.Enabled || !h.Config.ProductPublishEnabled || h.Repo == nil || h.Client == nil {
		h.write(w, http.StatusConflict, map[string]any{"error_code": "EBAY_PRODUCT_WRITES_DISABLED", "message": "eBay Sandbox product writes are disabled"})
		return
	}
	var input inventoryLocationRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || !input.Confirm || !validLocationRequest(input) {
		h.write(w, http.StatusBadRequest, map[string]any{"error_code": "EBAY_LOCATION_CONFIRMATION_REQUIRED", "message": "Confirm the location and provide a valid merchant key and address"})
		return
	}
	input = normalizeInventoryLocationRequest(input)
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	token, err := h.Repo.AccessToken(ctx, chi.URLParam(r, "channelId"), h.Client)
	if err != nil {
		h.readError(w, err)
		return
	}
	if existing, _, getErr := h.Client.GetInventoryLocation(ctx, token, input.MerchantLocationKey); getErr == nil {
		if !locationMatches(existing, input) {
			h.write(w, http.StatusConflict, map[string]any{"error_code": "EBAY_LOCATION_KEY_CONFLICT", "message": "This merchant location key already belongs to a different address"})
			return
		}
		h.write(w, http.StatusOK, map[string]any{"location": existing, "created": false, "reconciled": true})
		return
	} else if !isNotFound(getErr) {
		h.readError(w, getErr)
		return
	}
	payload, _ := json.Marshal(map[string]any{
		"name": input.Name,
		"location": map[string]any{"address": map[string]string{
			"city": input.City, "stateOrProvince": input.StateOrProvince, "postalCode": input.PostalCode, "country": input.Country,
		}},
		"locationTypes": []string{"WAREHOUSE"},
	})
	_, writeErr := h.Client.CreateInventoryLocation(ctx, token, input.MerchantLocationKey, payload)
	// An uncertain POST is reconciled by reading the exact key. It is never retried blindly,
	// because the key is immutable and a second create cannot safely repair a mismatch.
	created, _, readErr := h.Client.GetInventoryLocation(ctx, token, input.MerchantLocationKey)
	if readErr == nil && locationMatches(created, input) {
		h.write(w, http.StatusOK, map[string]any{"location": created, "created": writeErr == nil, "reconciled": writeErr != nil})
		return
	}
	if writeErr != nil {
		h.readError(w, writeErr)
		return
	}
	if readErr != nil {
		h.readError(w, readErr)
		return
	}
	h.write(w, http.StatusBadGateway, map[string]any{"error_code": "EBAY_LOCATION_READBACK_MISMATCH", "message": "eBay returned a different location than the one confirmed"})
}

func (h Integration) SetInventoryLocationEnabled(w http.ResponseWriter, r *http.Request) {
	if !h.Config.Enabled || !h.Config.ProductPublishEnabled || h.Repo == nil || h.Client == nil {
		h.write(w, http.StatusConflict, map[string]any{"error_code": "EBAY_PRODUCT_WRITES_DISABLED", "message": "eBay Sandbox product writes are disabled"})
		return
	}
	var input struct {
		Enabled bool `json:"enabled"`
		Confirm bool `json:"confirm"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || !input.Confirm {
		h.write(w, http.StatusBadRequest, map[string]any{"error_code": "EBAY_LOCATION_CONFIRMATION_REQUIRED", "message": "Confirm the location state change"})
		return
	}
	key := strings.TrimSpace(chi.URLParam(r, "merchantLocationKey"))
	if !validRemoteKey(key, 50) {
		h.write(w, http.StatusBadRequest, map[string]any{"error_code": "EBAY_LOCATION_KEY_INVALID", "message": "A valid merchant location key is required"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	token, err := h.Repo.AccessToken(ctx, chi.URLParam(r, "channelId"), h.Client)
	if err != nil {
		h.readError(w, err)
		return
	}
	if _, _, err := h.Client.GetInventoryLocation(ctx, token, key); err != nil {
		h.readError(w, err)
		return
	}
	_, writeErr := h.Client.SetInventoryLocationEnabled(ctx, token, key, input.Enabled)
	location, _, readErr := h.Client.GetInventoryLocation(ctx, token, key)
	if readErr != nil {
		h.readError(w, readErr)
		return
	}
	want := "DISABLED"
	if input.Enabled {
		want = "ENABLED"
	}
	if strings.ToUpper(location.MerchantLocationStatus) != want {
		if writeErr != nil {
			h.readError(w, writeErr)
			return
		}
		h.write(w, http.StatusBadGateway, map[string]any{"error_code": "EBAY_LOCATION_READBACK_MISMATCH", "message": "eBay did not confirm the requested location state"})
		return
	}
	h.write(w, http.StatusOK, map[string]any{"location": location, "confirmed": true})
}

func validLocationRequest(input inventoryLocationRequest) bool {
	input = normalizeInventoryLocationRequest(input)
	if !validRemoteKey(input.MerchantLocationKey, 50) || len(input.Name) < 1 || len(input.Name) > 100 || len(input.Country) != 2 {
		return false
	}
	for _, r := range input.Country {
		if r < 'A' || r > 'Z' {
			return false
		}
	}
	if input.City == "" && input.PostalCode == "" {
		return false
	}
	if input.PostalCode == "" && (input.City == "" || input.StateOrProvince == "") {
		return false
	}
	return len(input.City) <= 100 && len(input.StateOrProvince) <= 100 && len(input.PostalCode) <= 20
}

func normalizeInventoryLocationRequest(input inventoryLocationRequest) inventoryLocationRequest {
	input.MerchantLocationKey = strings.TrimSpace(input.MerchantLocationKey)
	input.Name = strings.TrimSpace(input.Name)
	input.City = strings.TrimSpace(input.City)
	input.StateOrProvince = strings.TrimSpace(input.StateOrProvince)
	input.PostalCode = strings.TrimSpace(input.PostalCode)
	input.Country = strings.ToUpper(strings.TrimSpace(input.Country))
	return input
}

func locationMatches(location InventoryLocation, input inventoryLocationRequest) bool {
	address := location.Location.Address
	return location.MerchantLocationKey == strings.TrimSpace(input.MerchantLocationKey) &&
		strings.EqualFold(strings.TrimSpace(location.Name), strings.TrimSpace(input.Name)) &&
		strings.EqualFold(strings.TrimSpace(address.City), strings.TrimSpace(input.City)) &&
		strings.EqualFold(strings.TrimSpace(address.StateOrProvince), strings.TrimSpace(input.StateOrProvince)) &&
		strings.EqualFold(strings.TrimSpace(address.PostalCode), strings.TrimSpace(input.PostalCode)) &&
		strings.EqualFold(strings.TrimSpace(address.Country), strings.TrimSpace(input.Country))
}

func ebaySafeErrorCode(err error) string {
	if err == nil {
		return ""
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.Code
	}
	return "REMOTE_TIMEOUT"
}

func isNotFound(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Status == http.StatusNotFound
}

type mappingRequest struct {
	SKUs []string `json:"skus"`
}

func (h Integration) PreviewMappings(w http.ResponseWriter, r *http.Request) {
	h.mappingOperation(w, r, false)
}

func (h Integration) ImportMappings(w http.ResponseWriter, r *http.Request) {
	h.mappingOperation(w, r, true)
}

func (h Integration) mappingOperation(w http.ResponseWriter, r *http.Request, commit bool) {
	if !h.Config.Enabled || h.Repo == nil || h.Client == nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "EBAY_NOT_CONFIGURED", "eBay Sandbox is not configured")
		return
	}
	var input mappingRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || len(input.SKUs) == 0 || len(input.SKUs) > 25 {
		httpjson.WriteError(w, http.StatusBadRequest, "EBAY_INVALID_MAPPING_REQUEST", "Select between 1 and 25 exact eBay SKUs")
		return
	}
	seen := make(map[string]struct{}, len(input.SKUs))
	for _, sku := range input.SKUs {
		if sku == "" || sku != strings.TrimSpace(sku) || len(sku) > 50 {
			httpjson.WriteError(w, http.StatusBadRequest, "EBAY_INVALID_SKU", "Each eBay SKU must be an exact non-empty value of at most 50 characters")
			return
		}
		if _, ok := seen[sku]; ok {
			httpjson.WriteError(w, http.StatusBadRequest, "EBAY_DUPLICATE_SKU", "The selected eBay SKU list contains a duplicate")
			return
		}
		seen[sku] = struct{}{}
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout()*3)
	defer cancel()
	channelID := chi.URLParam(r, "channelId")
	remote, err := h.resolveMappingCandidates(ctx, channelID, input.SKUs)
	if err != nil {
		h.readError(w, err)
		return
	}
	var plan MappingPlan
	if commit {
		plan, err = h.Repo.ImportMappings(ctx, channelID, remote)
	} else {
		plan, err = h.Repo.PreviewMappings(ctx, channelID, remote)
	}
	if err != nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "EBAY_MAPPING_UNAVAILABLE", "Could not safely evaluate or save the exact SKU mapping")
		return
	}
	h.write(w, http.StatusOK, plan)
}

func (h Integration) resolveMappingCandidates(ctx context.Context, channelID string, skus []string) ([]RemoteMappingCandidate, error) {
	token, err := h.Repo.AccessToken(ctx, channelID, h.Client)
	if err != nil {
		return nil, err
	}
	marketplace, err := h.Repo.Marketplace(ctx, channelID)
	if err != nil {
		return nil, err
	}
	remote := make([]RemoteMappingCandidate, 0, len(skus))
	for _, sku := range skus {
		item, _, itemErr := h.Client.GetInventoryItem(ctx, token, sku)
		candidate := RemoteMappingCandidate{SKU: sku, MarketplaceID: marketplace}
		if itemErr != nil {
			var apiErr *APIError
			if errors.As(itemErr, &apiErr) && apiErr.Status == http.StatusNotFound {
				candidate.IssueReason = "remote_item_missing"
				remote = append(remote, candidate)
				continue
			}
			return nil, itemErr
		}
		if item.SKU != sku {
			candidate.IssueReason = "remote_item_missing"
			remote = append(remote, candidate)
			continue
		}
		candidate.SKU = item.SKU
		candidate.Title = item.Product.Title
		page, _, offersErr := h.Client.GetOffers(ctx, token, sku, 200, 0)
		if offersErr != nil {
			return nil, offersErr
		}
		matching := make([]Offer, 0, 1)
		matchingTotal := page.Total
		matching = append(matching, offersForMarketplace(page.Offers, marketplace)...)
		for offset := 200; offset < matchingTotal && offset < 2000; offset += 200 {
			nextPage, _, pageErr := h.Client.GetOffers(ctx, token, sku, 200, offset)
			if pageErr != nil {
				return nil, pageErr
			}
			matching = append(matching, offersForMarketplace(nextPage.Offers, marketplace)...)
		}
		if matchingTotal > 2000 {
			return nil, &APIError{Code: "REMOTE_VALIDATION_ERROR"}
		}
		if len(matching) == 0 {
			candidate.IssueReason = "offer_missing"
			if matchingTotal > 0 {
				candidate.IssueReason = "marketplace_mismatch"
			}
			remote = append(remote, candidate)
			continue
		}
		if len(matching) > 1 {
			candidate.IssueReason = "mapping_conflict"
			remote = append(remote, candidate)
			continue
		}
		offer, _, detailErr := h.Client.GetOffer(ctx, token, matching[0].OfferID)
		if detailErr != nil {
			return nil, detailErr
		}
		candidate.OfferID = offer.OfferID
		candidate.MarketplaceID = offer.MarketplaceID
		candidate.ListingID = offer.Listing.ListingID
		candidate.OfferStatus = offer.Status
		candidate.MerchantLocationKey = offer.MerchantLocationKey
		if candidate.MerchantLocationKey == "" {
			candidate.IssueReason = "location_missing"
			remote = append(remote, candidate)
			continue
		}
		_, _, locationErr := h.Client.GetInventoryLocation(ctx, token, candidate.MerchantLocationKey)
		if locationErr != nil {
			var apiErr *APIError
			if errors.As(locationErr, &apiErr) && apiErr.Status == http.StatusNotFound {
				candidate.IssueReason = "location_missing"
				remote = append(remote, candidate)
				continue
			}
			return nil, locationErr
		}
		candidate.LocationVerified = true
		remote = append(remote, candidate)
	}
	return remote, nil
}

func offersForMarketplace(offers []Offer, marketplace string) []Offer {
	filtered := make([]Offer, 0, len(offers))
	for _, offer := range offers {
		if offer.MarketplaceID == marketplace {
			filtered = append(filtered, offer)
		}
	}
	return filtered
}

func (h Integration) Orders(w http.ResponseWriter, r *http.Request) {
	channelID := chi.URLParam(r, "channelId")
	limit, offset := pageParams(r, 25, 200)
	to := time.Now().UTC()
	from := to.Add(-30 * 24 * time.Hour)
	if raw := strings.TrimSpace(r.URL.Query().Get("modified_from")); raw != "" {
		v, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			httpjson.WriteError(w, http.StatusBadRequest, "EBAY_INVALID_DATE", "modified_from must use RFC3339")
			return
		}
		from = v
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("modified_to")); raw != "" {
		v, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			httpjson.WriteError(w, http.StatusBadRequest, "EBAY_INVALID_DATE", "modified_to must use RFC3339")
			return
		}
		to = v
	}
	if !from.Before(to) || to.Sub(from) > 90*24*time.Hour {
		httpjson.WriteError(w, http.StatusBadRequest, "EBAY_INVALID_DATE_RANGE", "eBay order reads require a valid interval of at most 90 days")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	token, err := h.Repo.AccessToken(ctx, channelID, h.Client)
	if err != nil {
		h.readError(w, err)
		return
	}
	page, obs, err := h.Client.GetOrders(ctx, token, from, to, limit, offset)
	if err != nil {
		_ = obs
		h.readError(w, err)
		return
	}
	if err := h.Repo.AttachOrderIngestion(ctx, channelID, &page); err != nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "EBAY_ORDER_EVIDENCE_UNAVAILABLE", "Could not read eBay order ingestion evidence")
		return
	}
	h.write(w, http.StatusOK, page)
}

func (h Integration) OrderFailures(w http.ResponseWriter, r *http.Request) {
	if h.Repo == nil {
		h.readUnavailable(w)
		return
	}
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	if status != "" && status != "open" && status != "retrying" && status != "resolved" && status != "blocked" {
		httpjson.WriteError(w, http.StatusBadRequest, "EBAY_INVALID_FAILURE_STATUS", "status must be open, retrying, resolved, or blocked")
		return
	}
	limit, offset := pageParams(r, 50, 200)
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	failures, err := h.Repo.ListOrderFailures(ctx, chi.URLParam(r, "channelId"), status, limit, offset)
	if err != nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "EBAY_ORDER_FAILURES_UNAVAILABLE", "Could not read eBay order failure evidence")
		return
	}
	h.write(w, http.StatusOK, map[string]any{"failures": failures, "limit": limit, "offset": offset})
}

func (h Integration) OperationalStatus(w http.ResponseWriter, r *http.Request) {
	if h.Repo == nil {
		h.readUnavailable(w)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	status, err := h.Repo.OperationalStatus(ctx, chi.URLParam(r, "channelId"))
	if err != nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "EBAY_OPERATIONAL_STATUS_UNAVAILABLE", "Could not read eBay polling and sync evidence")
		return
	}
	h.write(w, http.StatusOK, status)
}

func (h Integration) OrderFailureDetail(w http.ResponseWriter, r *http.Request) {
	if h.Repo == nil {
		h.readUnavailable(w)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	failure, err := h.Repo.GetOrderFailure(ctx, chi.URLParam(r, "channelId"), chi.URLParam(r, "failureId"))
	if errors.Is(err, ErrNotFound) {
		httpjson.WriteError(w, http.StatusNotFound, "EBAY_ORDER_FAILURE_NOT_FOUND", "The eBay order failure was not found")
		return
	}
	if err != nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "EBAY_ORDER_FAILURES_UNAVAILABLE", "Could not read eBay order failure evidence")
		return
	}
	h.write(w, http.StatusOK, failure)
}

func (h Integration) RetryOrderFailure(w http.ResponseWriter, r *http.Request) {
	if h.Repo == nil || h.Client == nil || h.Inbound == nil || h.Pool == nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "EBAY_RECOVERY_UNAVAILABLE", "eBay order recovery is not available")
		return
	}
	principal, ok := auth.PrincipalFromContext(r.Context())
	if !ok || principal.ID == "" {
		httpjson.WriteError(w, http.StatusUnauthorized, "AUTHENTICATION_REQUIRED", "Sign in as an administrator to retry this eBay order")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout()*3)
	defer cancel()
	poller := &OrderPoller{Repo: h.Repo, Client: h.Client, Inbound: h.Inbound, Pool: h.Pool}
	err := poller.RecoverMalformed(ctx, chi.URLParam(r, "channelId"), chi.URLParam(r, "failureId"), principal.ID)
	failure, readErr := h.Repo.GetOrderFailure(ctx, chi.URLParam(r, "channelId"), chi.URLParam(r, "failureId"))
	if readErr != nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "EBAY_RECOVERY_EVIDENCE_UNAVAILABLE", "Could not read eBay recovery result")
		return
	}
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			httpjson.WriteError(w, http.StatusConflict, "EBAY_RECOVERY_BUSY", "This order failure is already being retried or is unavailable")
			return
		}
		h.write(w, http.StatusConflict, map[string]any{"failure": failure, "recovered": false})
		return
	}
	h.write(w, http.StatusOK, map[string]any{"failure": failure, "recovered": true})
}

func (h Integration) readUnavailable(w http.ResponseWriter) {
	httpjson.WriteError(w, http.StatusServiceUnavailable, "EBAY_UNAVAILABLE", "eBay integration is not available")
}

func (h Integration) Capabilities(w http.ResponseWriter, r *http.Request) {
	h.readRepo(w, r, func(ctx context.Context) (any, error) {
		return h.Repo.LatestCapabilities(ctx, chi.URLParam(r, "channelId"))
	})
}
func (h Integration) Verifications(w http.ResponseWriter, r *http.Request) {
	h.readRepo(w, r, func(ctx context.Context) (any, error) {
		items, err := h.Repo.VerificationHistory(ctx, chi.URLParam(r, "channelId"))
		return map[string]any{"verifications": items}, err
	})
}
func (h Integration) readRepo(w http.ResponseWriter, r *http.Request, fn func(context.Context) (any, error)) {
	if h.Repo == nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "EBAY_UNAVAILABLE", "eBay integration is not available")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout())
	defer cancel()
	result, err := fn(ctx)
	if err != nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "EBAY_EVIDENCE_UNAVAILABLE", "Could not read eBay verification evidence")
		return
	}
	h.write(w, http.StatusOK, result)
}
func (h Integration) readError(w http.ResponseWriter, err error) {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		status := http.StatusBadGateway
		if apiErr.Code == "AUTHORIZATION_REQUIRED" || apiErr.Code == "REFRESH_TOKEN_INVALID" {
			status = http.StatusConflict
		} else if apiErr.Code == "MISSING_SCOPE" {
			status = http.StatusForbidden
		}
		httpjson.WriteError(w, status, "EBAY_"+apiErr.Code, apiErr.Error())
		return
	}
	if errors.Is(err, ErrNotConnected) {
		httpjson.WriteError(w, http.StatusNotFound, "EBAY_NOT_CONNECTED", "This channel has no connected eBay seller account")
		return
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		httpjson.WriteError(w, http.StatusGatewayTimeout, "EBAY_REMOTE_TIMEOUT", "The eBay Sandbox request did not complete in time")
		return
	}
	httpjson.WriteError(w, http.StatusServiceUnavailable, "EBAY_UNAVAILABLE", "Could not safely read eBay connection data")
}
func (h Integration) callbackError(w http.ResponseWriter, r *http.Request, reason string) {
	h.redirect(w, r, reason, "")
}
func (h Integration) redirect(w http.ResponseWriter, r *http.Request, status, channelID string) {
	if h.FrontendOrigin == "" {
		httpjson.WriteError(w, http.StatusBadGateway, "EBAY_OAUTH_FAILED", "eBay authorization did not complete. Return to OctoFlow and retry.")
		return
	}
	target, err := url.Parse(h.FrontendOrigin)
	if err != nil {
		httpjson.WriteError(w, http.StatusBadGateway, "EBAY_OAUTH_FAILED", "eBay authorization did not complete")
		return
	}
	target.Path = "/channels"
	query := target.Query()
	query.Set("ebay_oauth", status)
	if channelID != "" {
		query.Set("channel_id", channelID)
	}
	target.RawQuery = query.Encode()
	http.Redirect(w, r, target.String(), http.StatusSeeOther)
}
func (h Integration) write(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = httpjson.Encode(w, value)
}
func (h Integration) timeout() time.Duration {
	if h.Timeout <= 0 {
		return 15 * time.Second
	}
	return h.Timeout
}
func pageParams(r *http.Request, defaultLimit, maxLimit int) (int, int) {
	limit := defaultLimit
	offset := 0
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= maxLimit {
			limit = n
		}
	}
	if raw := r.URL.Query().Get("offset"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 0 && n <= 100000 {
			offset = n
		}
	}
	return limit, offset
}

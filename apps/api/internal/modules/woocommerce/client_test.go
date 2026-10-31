package woocommerce

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
)

type doerFunc func(*http.Request) (*http.Response, error)

func (f doerFunc) Do(r *http.Request) (*http.Response, error) { return f(r) }

func newTestClient(t *testing.T, fn doerFunc) *APIClient {
	t.Helper()
	cfg := config.WooCommerceConfig{Enabled: true, AppEnvironment: "development", BaseURL: "http://wordpress", ConsumerKey: "ck_test_only", ConsumerSecret: "consumer-secret-must-never-leak", DevelopmentHostAllowlist: []string{"wordpress"}}
	client, err := NewAPIClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	client.doer = fn
	client.now = func() time.Time { return time.Unix(1_700_000_000, 0).UTC() }
	client.newNonce = func() (string, error) { return "0123456789abcdef0123456789abcdef", nil }
	return client
}

func jsonResponse(status int, body string, headers http.Header) *http.Response {
	if headers == nil {
		headers = make(http.Header)
	}
	if headers.Get("Content-Type") == "" {
		headers.Set("Content-Type", "application/json; charset=UTF-8")
	}
	return &http.Response{StatusCode: status, Header: headers, Body: io.NopCloser(strings.NewReader(body))}
}

func TestWooCommerceOAuthHeaderDoesNotPutSecretInURLOrAuthorization(t *testing.T) {
	client := newTestClient(t, nil)
	request, err := http.NewRequest(http.MethodGet, "http://wordpress/wp-json/wc/v3/products?page=1&per_page=1", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.setOAuthAuthorization(request); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(request.URL.String(), "consumer-secret") || strings.Contains(request.URL.RawQuery, "oauth_") || strings.Contains(request.Header.Get("Authorization"), "consumer-secret") {
		t.Fatalf("secret/query auth leaked: URL=%s Authorization=%s", request.URL, request.Header.Get("Authorization"))
	}
	for _, fragment := range []string{"OAuth ", "oauth_consumer_key=", "oauth_signature_method=\"HMAC-SHA256\"", "oauth_timestamp=\"1700000000\"", "oauth_nonce="} {
		if !strings.Contains(request.Header.Get("Authorization"), fragment) {
			t.Errorf("Authorization header lacks %q", fragment)
		}
	}
}

func TestWooCommerceOAuthUsesAdvertisedOriginAndRoutesThroughDockerAlias(t *testing.T) {
	cfg := config.WooCommerceConfig{
		Enabled: true, AppEnvironment: "development", BaseURL: "http://localhost:8090",
		DevelopmentInternalURL: "http://wordpress", ConsumerKey: "ck_test_only",
		ConsumerSecret: "secret", DevelopmentHostAllowlist: []string{"wordpress"},
	}
	client, err := NewAPIClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	client.now = func() time.Time { return time.Unix(1_700_000_000, 0).UTC() }
	client.newNonce = func() (string, error) { return "0123456789abcdef0123456789abcdef", nil }
	client.doer = doerFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.Host != "wordpress" || request.Host != "localhost:8090" {
			t.Fatalf("internal target/public Host mismatch: URL host=%q Host=%q", request.URL.Host, request.Host)
		}
		canonical := *request.URL
		canonical.Scheme, canonical.Host = "http", "localhost:8090"
		expected := request.Clone(request.Context())
		expected.URL = &canonical
		if err := client.setOAuthAuthorization(expected); err != nil {
			t.Fatal(err)
		}
		if got := request.Header.Get("Authorization"); got != expected.Header.Get("Authorization") {
			t.Fatalf("OAuth signature was not computed with the advertised store origin")
		}
		return jsonResponse(http.StatusOK, `[]`, nil), nil
	})
	if _, err := client.ListProducts(context.Background(), 1, 1); err != nil {
		t.Fatalf("read request through Docker alias failed: %v", err)
	}
}

func TestWooCommerceProductWritesRequireDevelopmentFeatureGate(t *testing.T) {
	requests := 0
	client := newTestClient(t, func(request *http.Request) (*http.Response, error) {
		requests++
		if request.Method != http.MethodPost || request.URL.Path != "/wp-json/wc/v3/products" {
			t.Fatalf("unexpected product write request: %s %s", request.Method, request.URL.Path)
		}
		var body map[string]any
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body["status"] != "draft" || body["manage_stock"] != false {
			t.Fatalf("create payload must start as an unmanaged draft: %+v", body)
		}
		return jsonResponse(http.StatusCreated, `{"id":91,"type":"simple","status":"draft","sku":"TEE-91","name":"Tee","manage_stock":false}`, nil), nil
	})
	if _, err := client.CreateProduct(context.Background(), map[string]any{"status": "draft", "manage_stock": false}); err == nil {
		t.Fatal("WooCommerce product write bypassed the default-off feature gate")
	}
	if requests != 0 {
		t.Fatal("disabled product write reached WooCommerce")
	}
	client.cfg.ProductWriteEnabled = true
	product, err := client.CreateProduct(context.Background(), map[string]any{"status": "draft", "manage_stock": false})
	if err != nil || product.ID != 91 || product.Status != "draft" {
		t.Fatalf("enabled development draft write failed: product=%+v err=%v", product, err)
	}
	client.cfg.AppEnvironment = "production"
	if _, err := client.CreateProduct(context.Background(), map[string]any{"status": "draft"}); err == nil {
		t.Fatal("production WooCommerce product write was accepted")
	}
	if requests != 1 {
		t.Fatalf("unexpected writes reached WooCommerce: %d", requests)
	}
}

func TestWooCommerceVerifiesLiveIdentityProductsOrdersAndVND(t *testing.T) {
	paths := []string{}
	client := newTestClient(t, func(request *http.Request) (*http.Response, error) {
		paths = append(paths, request.URL.Path)
		if request.URL.RawQuery != "" && !strings.Contains(request.URL.RawQuery, "page=1") {
			t.Errorf("unexpected pagination query %q", request.URL.RawQuery)
		}
		switch request.URL.Path {
		case "/wp-json/wc/v3/system_status":
			return jsonResponse(http.StatusOK, `{"environment":{"home_url":"http://localhost:8090","site_url":"http://localhost:8090","version":"10.1.0","wp_version":"6.8"},"settings":{"currency":"VND"}}`, nil), nil
		case "/wp-json/wc/v3/products":
			headers := make(http.Header)
			headers.Set("X-WP-Total", "4")
			headers.Set("X-WP-TotalPages", "4")
			return jsonResponse(http.StatusOK, `[{"id":11,"type":"variable"}]`, headers), nil
		case "/wp-json/wc/v3/orders":
			return jsonResponse(http.StatusOK, `[{"id":91,"status":"pending"}]`, nil), nil
		default:
			return jsonResponse(http.StatusNotFound, `{}`, nil), nil
		}
	})
	evidence, err := client.VerifyStore(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 3 || paths[0] != "/wp-json/wc/v3/system_status" || paths[1] != "/wp-json/wc/v3/products" || paths[2] != "/wp-json/wc/v3/orders" {
		t.Fatalf("verification requests = %v", paths)
	}
	if evidence.Currency != "VND" || evidence.WCVersion != "10.1.0" || evidence.WPVersion != "6.8" || evidence.StoreOrigin != "http://wordpress" || evidence.Products.TotalItems != 4 || evidence.Products.ItemsRead != 1 || !evidence.Orders.Succeeded {
		t.Fatalf("unexpected read evidence: %+v", evidence)
	}
}

func TestWooCommerceOrderPollFilterUsesGMTAndPagination(t *testing.T) {
	modifiedAfter := time.Date(2026, 10, 30, 12, 34, 56, 0, time.FixedZone("UTC+7", 7*60*60))
	client := newTestClient(t, func(request *http.Request) (*http.Response, error) {
		if got := request.URL.Query().Get("modified_after"); got != "2026-10-30T05:34:56Z" {
			t.Fatalf("modified_after=%q, want UTC timestamp", got)
		}
		if got := request.URL.Query().Get("dates_are_gmt"); got != "true" {
			t.Fatalf("dates_are_gmt=%q, want true", got)
		}
		if request.URL.Query().Get("page") != "2" || request.URL.Query().Get("per_page") != "75" || request.URL.Query().Get("orderby") != "modified" || request.URL.Query().Get("order") != "asc" {
			t.Fatalf("pagination/order query not preserved: %s", request.URL.RawQuery)
		}
		headers := make(http.Header)
		headers.Set("X-WP-TotalPages", "1")
		return jsonResponse(http.StatusOK, `[]`, headers), nil
	})
	if _, err := client.ListOrderRecords(context.Background(), modifiedAfter, 2, 75); err != nil {
		t.Fatalf("ListOrderRecords failed: %v", err)
	}
}

func TestWooCommerceOrderDetailReadsTotalsAddressesTaxDiscountsAndNotes(t *testing.T) {
	client := newTestClient(t, func(request *http.Request) (*http.Response, error) {
		switch request.URL.Path {
		case "/wp-json/wc/v3/orders/501":
			return jsonResponse(http.StatusOK, `{"id":501,"status":"processing","date_created_gmt":"2026-10-31T02:00:00","date_modified_gmt":"2026-10-31T03:00:00","currency":"VND","total":"120000","total_tax":"10000","cart_tax":"9000","discount_tax":"1000","shipping_total":"15000","shipping_tax":"1000","discount_total":"5000","payment_method":"cod","payment_method_title":"Cash on delivery","customer_note":"Call first","billing":{"first_name":"An","address_1":"12 Example Road","email":"buyer@example.test","phone":"0900000000"},"shipping":{"first_name":"An","address_1":"34 Delivery Road","city":"HCMC","country":"VN"},"line_items":[{"id":1,"product_id":77,"variation_id":78,"name":"Tee","sku":"TEE-001","quantity":1,"price":"110000","subtotal":"115000","subtotal_tax":"9000","total":"110000","total_tax":"9000","taxes":[{"id":1,"subtotal":"9000","total":"9000"}]}],"tax_lines":[{"id":1,"rate_code":"VAT","label":"VAT","tax_total":"9000","shipping_tax_total":"1000"}],"shipping_lines":[{"id":1,"method_id":"flat_rate","method_title":"Delivery","total":"15000","total_tax":"1000"}],"coupon_lines":[{"id":1,"code":"SAVE","discount":"5000","discount_tax":"1000"}],"fee_lines":[]}`, nil), nil
		case "/wp-json/wc/v3/orders/501/notes":
			headers := make(http.Header)
			headers.Set("X-WP-TotalPages", "1")
			return jsonResponse(http.StatusOK, `[{"id":91,"note":"Packed with care","customer_note":false,"date_created_gmt":"2026-10-31T03:30:00"}]`, headers), nil
		default:
			t.Fatalf("unexpected WooCommerce order detail path: %s", request.URL.Path)
			return nil, nil
		}
	})
	order, err := client.GetOrder(context.Background(), 501)
	if err != nil {
		t.Fatal(err)
	}
	if order.Billing.Email != "buyer@example.test" || order.Shipping.Address1 != "34 Delivery Road" || order.PaymentMethod != "cod" ||
		order.Total != "120000" || order.DiscountTotal != "5000" || order.LineItems[0].Price != "110000" || order.LineItems[0].Taxes[0].Total != "9000" ||
		order.ShippingLines[0].Total != "15000" || order.CouponLines[0].Amount != "5000" || order.FeeLines == nil {
		t.Fatalf("order detail fields were not retained: %+v", order)
	}
	notes, err := client.ListOrderNotes(context.Background(), 501)
	if err != nil || len(notes) != 1 || notes[0].Note != "Packed with care" || notes[0].Customer || notes[0].CreatedAt.IsZero() {
		t.Fatalf("WooCommerce notes were not read: notes=%+v err=%v", notes, err)
	}
}

func TestWooCommerceHTTPErrorClassificationAndRetryAfter(t *testing.T) {
	cases := []struct {
		status int
		header string
		code   string
		retry  int64
	}{
		{401, "", "UNAUTHORIZED", 0}, {403, "", "FORBIDDEN", 0}, {404, "", "NOT_FOUND", 0},
		{429, "37", "RATE_LIMITED", 37}, {503, "", "UPSTREAM_5XX", 0},
	}
	for _, tc := range cases {
		t.Run(tc.code, func(t *testing.T) {
			headers := make(http.Header)
			if tc.header != "" {
				headers.Set("Retry-After", tc.header)
			}
			client := newTestClient(t, func(*http.Request) (*http.Response, error) {
				return jsonResponse(tc.status, `{"message":"`+"private body"+`"}`, headers), nil
			})
			var out map[string]any
			_, err := client.get(context.Background(), "products", url.Values{}, &out)
			var clientErr *ClientError
			if !errors.As(err, &clientErr) || clientErr.Code != tc.code || clientErr.RetryAfterSeconds != tc.retry {
				t.Fatalf("error=%#v, want %s retry=%d", err, tc.code, tc.retry)
			}
			if strings.Contains(err.Error(), "private body") || strings.Contains(err.Error(), "consumer-secret") || strings.Contains(err.Error(), "ck_test_only") {
				t.Fatalf("error leaked upstream/secret data: %v", err)
			}
		})
	}
}

func TestWooCommerceOfflineTimeoutRedirectAndInvalidJSON(t *testing.T) {
	t.Run("offline", func(t *testing.T) {
		client := newTestClient(t, func(*http.Request) (*http.Response, error) {
			return nil, errors.New("dial tcp 172.18.0.2:80: connection refused")
		})
		_, err := client.ListProducts(context.Background(), 1, 1)
		var clientErr *ClientError
		if !errors.As(err, &clientErr) || clientErr.Code != "OFFLINE" {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("timeout", func(t *testing.T) {
		client := newTestClient(t, func(request *http.Request) (*http.Response, error) {
			<-request.Context().Done()
			return nil, request.Context().Err()
		})
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
		defer cancel()
		_, err := client.ListProducts(ctx, 1, 1)
		var clientErr *ClientError
		if !errors.As(err, &clientErr) || clientErr.Code != "TIMEOUT" {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("redirect is refused", func(t *testing.T) {
		client := newTestClient(t, func(*http.Request) (*http.Response, error) {
			headers := make(http.Header)
			headers.Set("Location", "http://169.254.169.254/latest/meta-data/")
			return jsonResponse(http.StatusFound, `{}`, headers), nil
		})
		_, err := client.ListProducts(context.Background(), 1, 1)
		var clientErr *ClientError
		if !errors.As(err, &clientErr) || clientErr.Code != "REDIRECT_REJECTED" {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("invalid JSON", func(t *testing.T) {
		client := newTestClient(t, func(*http.Request) (*http.Response, error) { return jsonResponse(http.StatusOK, `not-json`, nil), nil })
		_, err := client.ListProducts(context.Background(), 1, 1)
		var clientErr *ClientError
		if !errors.As(err, &clientErr) || clientErr.Code != "INVALID_JSON" {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("oversized response is bounded", func(t *testing.T) {
		client := newTestClient(t, func(*http.Request) (*http.Response, error) {
			return jsonResponse(http.StatusOK, `[`+strings.Repeat(" ", maxResponseBody)+`]`, nil), nil
		})
		_, err := client.ListProducts(context.Background(), 1, 1)
		var clientErr *ClientError
		if !errors.As(err, &clientErr) || clientErr.Code != "RESPONSE_TOO_LARGE" {
			t.Fatalf("error = %v", err)
		}
	})
}

func TestWooCommerceRedirectIsNotFollowedAndHTTPSVerifiesCertificate(t *testing.T) {
	t.Run("redirect is not followed", func(t *testing.T) {
		followed := 0
		target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			followed++
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `[]`)
		}))
		defer target.Close()
		redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, target.URL, http.StatusFound) }))
		defer redirect.Close()
		parsed, _ := url.Parse(redirect.URL)
		cfg := config.WooCommerceConfig{Enabled: true, AppEnvironment: "development", BaseURL: "http://wordpress:" + parsed.Port(), ConsumerKey: "ck_test", ConsumerSecret: "secret", DevelopmentHostAllowlist: []string{"wordpress"}}
		client, err := NewAPIClient(cfg)
		if err != nil {
			t.Fatal(err)
		}
		client.resolve = func(context.Context, *url.URL, []string, string) (net.IP, error) {
			return net.ParseIP("127.0.0.1"), nil
		}
		_, err = client.ListProducts(context.Background(), 1, 1)
		var clientErr *ClientError
		if !errors.As(err, &clientErr) || clientErr.Code != "REDIRECT_REJECTED" {
			t.Fatalf("redirect error=%v", err)
		}
		if followed != 0 {
			t.Fatalf("redirect target received %d request(s)", followed)
		}
	})
	t.Run("self-signed HTTPS certificate is rejected", func(t *testing.T) {
		requests := 0
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requests++
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `[]`)
		}))
		defer server.Close()
		cfg := config.WooCommerceConfig{Enabled: true, AppEnvironment: "development", BaseURL: server.URL, ConsumerKey: "ck_test", ConsumerSecret: "secret"}
		client, err := NewAPIClient(cfg)
		if err != nil {
			t.Fatal(err)
		}
		client.resolve = func(context.Context, *url.URL, []string, string) (net.IP, error) {
			return net.ParseIP("127.0.0.1"), nil
		}
		_, err = client.ListProducts(context.Background(), 1, 1)
		if err == nil || requests != 0 {
			t.Fatalf("self-signed TLS was accepted: err=%v requests=%d", err, requests)
		}
	})
}

func TestWooCommerceEndpointRejectsInvalidOriginsAndSSRFAddresses(t *testing.T) {
	for _, raw := range []string{"ftp://wordpress", "http://user:secret@wordpress", "http://wordpress/private", "http://wordpress?url=x", "https://wordpress#fragment"} {
		if _, err := parseStoreOrigin(raw); err == nil {
			t.Errorf("invalid origin accepted: %q", raw)
		}
	}
	for _, address := range []string{"127.0.0.1", "169.254.169.254", "10.1.2.3", "192.168.1.20", "100.64.1.1", "::1", "fd00::1", "2001:db8::1"} {
		origin, _ := url.Parse("https://" + net.JoinHostPort(address, "443"))
		if _, err := resolveSafeEndpoint(context.Background(), origin, nil, "development"); err == nil {
			t.Errorf("unsafe destination accepted: %s", address)
		}
	}
	if ip, err := resolveSafeEndpoint(context.Background(), mustParseURL("http://172.19.0.2"), []string{"wordpress"}, "development"); err == nil || ip != nil {
		t.Fatal("unlisted private IP must be refused")
	}
	if ip, err := resolveSafeEndpoint(context.Background(), mustParseURL("http://172.19.0.2"), []string{"172.19.0.2"}, "development"); err != nil || ip.String() != "172.19.0.2" {
		t.Fatalf("allowlisted Docker private IP rejected: ip=%v err=%v", ip, err)
	}
}

func mustParseURL(raw string) *url.URL { value, _ := url.Parse(raw); return value }

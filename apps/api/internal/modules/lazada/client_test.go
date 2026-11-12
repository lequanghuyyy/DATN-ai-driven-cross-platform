package lazada

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
)

func TestSignMatchesLazadaExample(t *testing.T) {
	params := url.Values{"app_key": {"123456"}, "access_token": {"test"}, "order_id": {"1234"}, "sign_method": {"sha256"}, "timestamp": {"1517820392000"}}
	const want = "4190D32361CFB9581350222F345CB77F3B19F0E31D162316848A2C1FFD5FAB4A"
	if got := sign("/order/get", params, "helloworld"); got != want {
		t.Fatalf("signature mismatch: %s", got)
	}
}

func TestTokensRequireVNSellerAndRotation(t *testing.T) {
	var tokens Tokens
	if err := json.Unmarshal([]byte(`{"access_token":"access","refresh_token":"refresh","expires_in":3600,"refresh_expires_in":"7200","country":"vn","country_user_info":[{"country":"VN","seller_id":"seller-1"}]}`), &tokens); err != nil {
		t.Fatal(err)
	}
	if err := tokens.Validate("vn"); err != nil {
		t.Fatal(err)
	}
	if err := tokens.Validate("sg"); err == nil {
		t.Fatal("accepted wrong venture")
	}
	tokens.RefreshToken = ""
	if err := tokens.Validate("vn"); err == nil {
		t.Fatal("accepted non-refreshable grant")
	}
	var rotated Tokens
	if err := json.Unmarshal([]byte(`{"access_token":"next","refresh_token":"next-refresh","expires_in":"3600","refresh_expires_in":7200,"country":"cb","country_user_info_list":[{"country":"vn","seller_id":"seller-1"}]}`), &rotated); err != nil {
		t.Fatal(err)
	}
	if err := rotated.Validate("vn"); err != nil {
		t.Fatal(err)
	}
}

func TestTokenCiphertextBoundToSellerAndPurpose(t *testing.T) {
	key := bytes.Repeat([]byte{7}, 32)
	sealed, err := seal(key, "access:seller-1", "private-token")
	if err != nil || bytes.Contains(sealed, []byte("private-token")) {
		t.Fatal("token was not encrypted")
	}
	if value, err := open(key, "access:seller-1", sealed); err != nil || value != "private-token" {
		t.Fatal("could not decrypt token")
	}
	if _, err := open(key, "refresh:seller-1", sealed); err == nil {
		t.Fatal("token purpose was not bound")
	}
	if _, err := open(key, "access:seller-2", sealed); err == nil {
		t.Fatal("seller identity was not bound")
	}
}

func TestClientDoesNotFollowTokenRedirect(t *testing.T) {
	redirected := false
	destination := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { redirected = true }))
	defer destination.Close()
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, destination.URL, http.StatusFound) }))
	defer provider.Close()
	client := NewClient(config.LazadaConfig{AppKey: "key", AppSecret: "secret"})
	client.apiBase = provider.URL
	err := client.Get(context.Background(), "/products/get", "private-token", url.Values{"filter": {"all"}}, nil)
	if err == nil || redirected || strings.Contains(err.Error(), "private-token") {
		t.Fatal("token redirect was not blocked")
	}
}

func TestClientRequiresExplicitSuccessCode(t *testing.T) {
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"products":[]}}`))
	}))
	defer provider.Close()
	client := NewClient(config.LazadaConfig{AppKey: "key", AppSecret: "secret"})
	client.apiBase = provider.URL
	if err := client.Get(context.Background(), "/products/get", "token", url.Values{"filter": {"all"}}, nil); err == nil {
		t.Fatal("missing Lazada success code was accepted")
	}
}

func TestClientBoundsReadRetriesToRetryableFailures(t *testing.T) {
	attempts := 0
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		if attempts < 3 {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte(`{"code":"0","data":{"products":[]}}`))
	}))
	defer provider.Close()
	client := NewClient(config.LazadaConfig{AppKey: "key", AppSecret: "secret"})
	client.apiBase = provider.URL
	if err := client.Get(context.Background(), "/products/get", "token", nil, nil); err != nil || attempts != 3 {
		t.Fatalf("read retry attempts = %d, error = %v", attempts, err)
	}
	attempts = 0
	permanent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		w.WriteHeader(http.StatusForbidden)
	}))
	defer permanent.Close()
	client.apiBase = permanent.URL
	if err := client.Get(context.Background(), "/products/get", "token", nil, nil); err == nil || attempts != 1 {
		t.Fatalf("permanent failure attempts = %d, error = %v", attempts, err)
	}
}

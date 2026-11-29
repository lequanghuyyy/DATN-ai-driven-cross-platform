package tiki

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func response(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}
func fixtureClient(fn roundTripFunc) *Client {
	c := NewClient(config.TikiConfig{Enabled: true, ClientID: "app-id", ClientSecret: "fixture-secret", ExpectedSellerID: "5678"})
	c.http.Transport = fn
	return c
}

func TestClientCredentialsAndSellerIdentity(t *testing.T) {
	calls := 0
	c := fixtureClient(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.Scheme != "https" || req.URL.Host != "api.tiki.vn" {
			t.Fatal("not pinned HTTPS")
		}
		switch req.URL.Path {
		case "/sc/oauth2/token":
			id, secret, ok := req.BasicAuth()
			if !ok || id != "app-id" || secret != "fixture-secret" {
				t.Fatal("wrong Basic auth")
			}
			raw, _ := io.ReadAll(req.Body)
			if string(raw) != "grant_type=client_credentials" || req.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
				t.Fatal("wrong grant body")
			}
			return response(200, `{"access_token":"fixture-token","token_type":"Bearer","expires_in":3600}`), nil
		case "/integration/v2/sellers/me":
			if req.Header.Get("Authorization") != "Bearer fixture-token" {
				t.Fatal("wrong bearer")
			}
			return response(200, `{"id":5678,"sid":"seller-sid","name":"Test seller","active":1,"operation_models":["dropship"]}`), nil
		default:
			t.Fatalf("unexpected endpoint: %s", req.URL.Path)
			return nil, nil
		}
	})
	grant, expires, err := c.grant(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if time.Until(expires) < 59*time.Minute {
		t.Fatal("expiry not based on response")
	}
	if _, err = c.seller(context.Background(), grant.AccessToken); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("unexpected calls: %d", calls)
	}
}
func TestRejectInvalidTokenAndSeller(t *testing.T) {
	for _, body := range []string{`{}`, `{"access_token":"token","token_type":"Bearer","expires_in":0}`, `{"access_token":"token","token_type":"unknown","expires_in":3600}`, `{"access_token":"token","token_type":"Bearer","expires_in":"3600"}`} {
		c := fixtureClient(func(*http.Request) (*http.Response, error) { return response(200, body), nil })
		if _, _, err := c.grant(context.Background()); err == nil {
			t.Fatalf("invalid token accepted: %s", body)
		}
	}
	for _, body := range []string{`{"id":999,"name":"Wrong","active":1}`, `{"id":5678,"name":"Inactive","active":0}`, `{"id":5678,"name":"Missing active"}`} {
		c := fixtureClient(func(*http.Request) (*http.Response, error) { return response(200, body), nil })
		if _, err := c.seller(context.Background(), "token"); !errors.Is(err, ErrIdentity) {
			t.Fatalf("seller accepted: %v", err)
		}
	}
}
func TestBoundedRetriesAndRedaction(t *testing.T) {
	for _, status := range []int{401, 403, 429, 503} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			calls := 0
			c := fixtureClient(func(*http.Request) (*http.Response, error) {
				calls++
				r := response(status, `{"error":"fixture-secret fixture-token"}`)
				r.Header.Set("Retry-After", "0")
				return r, nil
			})
			err := c.get(context.Background(), "/integration/v2/sellers/me", "fixture-token", nil, new(any))
			want := 1
			if status == 429 || status == 503 {
				want = 3
			}
			if err == nil || calls != want || strings.Contains(err.Error(), "fixture") {
				t.Fatalf("retry/redaction failed: %d %v", calls, err)
			}
		})
	}
	calls := 0
	c := fixtureClient(func(*http.Request) (*http.Response, error) { calls++; return response(503, `{}`), nil })
	if _, _, err := c.grant(context.Background()); err == nil || calls != 1 {
		t.Fatal("grant blindly retried")
	}
}
func TestRedirectAndOversizedResponseRefused(t *testing.T) {
	calls := 0
	c := fixtureClient(func(*http.Request) (*http.Response, error) {
		calls++
		r := response(302, `{}`)
		r.Header.Set("Location", "https://untrusted.invalid/")
		return r, nil
	})
	if err := c.get(context.Background(), "/integration/v2/sellers/me", "token", nil, new(any)); err == nil || calls != 1 {
		t.Fatal("redirect followed")
	}
	c = fixtureClient(func(*http.Request) (*http.Response, error) {
		return response(200, strings.Repeat(" ", maxResponseBody+1)), nil
	})
	if err := c.get(context.Background(), "/integration/v2/sellers/me", "token", nil, new(any)); !errors.Is(err, ErrInvalid) {
		t.Fatal("unbounded body")
	}
}
func TestRemoteIDPrecisionAndInvalidIDs(t *testing.T) {
	var id RemoteID
	if err := json.Unmarshal([]byte(`9007199254740993`), &id); err != nil || id != "9007199254740993" {
		t.Fatal("precision lost")
	}
	for _, raw := range []string{`null`, `0`, `-1`, `1.5`, `1e3`, `"abc"`} {
		if json.Unmarshal([]byte(raw), &id) == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
}
func TestCiphertextBoundToTenantAndTamperProof(t *testing.T) {
	key := make([]byte, 32)
	data, err := seal(key, "shop:channel:seller:app", "fixture-token")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "fixture-token") {
		t.Fatal("plaintext persisted")
	}
	plain, err := open(key, "shop:channel:seller:app", data)
	if err != nil || plain != "fixture-token" {
		t.Fatal("roundtrip failed")
	}
	if _, err = open(key, "another-shop:channel:seller:app", data); err == nil {
		t.Fatal("tenant swap accepted")
	}
	data[len(data)-1] ^= 1
	if _, err = open(key, "shop:channel:seller:app", data); err == nil {
		t.Fatal("tampered token accepted")
	}
}

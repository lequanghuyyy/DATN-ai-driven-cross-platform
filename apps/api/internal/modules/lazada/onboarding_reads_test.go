package lazada

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
)

func TestOnboardingReadRoutesAndHTTPClassification(t *testing.T) {
	cfg := config.LazadaConfig{Enabled: true, Country: "vn", AppKey: "authored", AppSecret: "authored"}
	calls := 0
	client := NewOnboardingTransportClient(cfg, gateTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"code":"0"}`)), Header: http.Header{}}, nil
	}))
	for _, tc := range []struct {
		path string
		q    url.Values
	}{{"/product/create", nil}, {"https://other.invalid", nil}, {"/orders/items/get", nil}, {"/products/get", url.Values{"filter": {"draft"}}}} {
		if e := client.OnboardingGet(context.Background(), tc.path, "authored", tc.q, &struct{}{}); e == nil {
			t.Fatal("non-read/unknown batch/draft route accepted")
		}
	}
	if calls != 0 {
		t.Fatal("invalid route reached HTTP")
	}
	if NewOnboardingTransportClient(cfg, nil) != nil {
		t.Fatal("nil fake transport could use real network")
	}
	for _, status := range []int{401, 403, 429, 503} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			resp := &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(`PRIVATE_CANARY`))}
			var api *APIError
			e := client.readResponse(resp, &struct{}{})
			if !errors.As(e, &api) || api.HTTPStatus != status || (status == 429 || status == 503) != api.Retryable || strings.Contains(e.Error(), "PRIVATE_CANARY") {
				t.Fatal("safe HTTP classification failed")
			}
		})
	}
	resp := &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"code":"0"}` + strings.Repeat(" ", 4<<20)))}
	var api *APIError
	if e := client.readResponse(resp, &struct{}{}); !errors.As(e, &api) || api.Code != "RESPONSE_TOO_LARGE" {
		t.Fatal("oversize response accepted")
	}
}

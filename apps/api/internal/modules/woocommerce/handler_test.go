package woocommerce

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
)

func TestWooCommerceHandlerDoesNotReturnServerSecrets(t *testing.T) {
	service := &Service{Config: config.WooCommerceConfig{
		Enabled: true, BaseURL: "http://wordpress", ConsumerKey: "ck_never_return",
		ConsumerSecret: "cs_never_return", WebhookSecret: "wh_never_return",
	}}
	handler := Handler{Service: service}
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/integrations/woocommerce/connect", nil)
	handler.Connect(recorder, request)
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	for _, secret := range []string{"ck_never_return", "cs_never_return", "wh_never_return", "consumer_secret", "consumer_key"} {
		if strings.Contains(recorder.Body.String(), secret) {
			t.Fatalf("response leaked %q: %s", secret, recorder.Body.String())
		}
	}
}

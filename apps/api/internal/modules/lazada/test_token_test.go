package lazada

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
)

func TestImportTestTokenRejectsWrongSellerWithoutPersistingToken(t *testing.T) {
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/seller/get" || r.URL.Query().Get("access_token") != strings.Repeat("a", 64) {
			t.Errorf("unexpected seller verification request")
		}
		_, _ = w.Write([]byte(`{"code":"0","data":{"seller_id":200185074242,"status":"ACTIVE"}}`))
	}))
	defer provider.Close()
	client := NewClient(config.LazadaConfig{AppKey: "key", AppSecret: "secret"})
	client.apiBase = provider.URL
	handler := Handler{Config: config.LazadaConfig{Enabled: true}, Client: client}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/integrations/lazada/test-token", bytes.NewBufferString(`{"access_token":"`+strings.Repeat("a", 64)+`","expected_seller_id":"200185074243"}`))
	response := httptest.NewRecorder()
	handler.ImportTestToken(response, request)
	if response.Code != http.StatusConflict || strings.Contains(response.Body.String(), strings.Repeat("a", 64)) {
		t.Fatalf("seller mismatch was not safely rejected: %d", response.Code)
	}
}

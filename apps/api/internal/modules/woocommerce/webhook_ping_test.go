package woocommerce

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWooWebhookPingIsAcceptedOnlyForWooHandshake(t *testing.T) {
	tests := []struct {
		name      string
		method    string
		userAgent string
		body      string
		topic     string
		delivery  string
		signature string
		want      bool
	}{
		{name: "WooCommerce connectivity ping", method: http.MethodPost, userAgent: "WooCommerce/11.2.1 Hookshot (WordPress/7.1.4)", body: "webhook_id=12", want: true},
		{name: "ordinary POST", method: http.MethodPost, userAgent: "OctoFlow test", body: "webhook_id=12"},
		{name: "wrong HTTP method", method: http.MethodGet, userAgent: "WooCommerce/11.2.1 Hookshot (WordPress/7.1.4)", body: "webhook_id=12"},
		{name: "extra payload field", method: http.MethodPost, userAgent: "WooCommerce/11.2.1 Hookshot (WordPress/7.1.4)", body: "webhook_id=12&order_id=1"},
		{name: "invalid webhook id", method: http.MethodPost, userAgent: "WooCommerce/11.2.1 Hookshot (WordPress/7.1.4)", body: "webhook_id=0"},
		{name: "event headers present", method: http.MethodPost, userAgent: "WooCommerce/11.2.1 Hookshot (WordPress/7.1.4)", body: "webhook_id=12", topic: "order.created"},
		{name: "signature present", method: http.MethodPost, userAgent: "WooCommerce/11.2.1 Hookshot (WordPress/7.1.4)", body: "webhook_id=12", signature: "signed"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			req := httptest.NewRequest(test.method, "/", nil)
			req.Header.Set("User-Agent", test.userAgent)
			req.Header.Set("X-WC-Webhook-Topic", test.topic)
			req.Header.Set("X-WC-Webhook-Delivery-ID", test.delivery)
			req.Header.Set("X-WC-Webhook-Signature", test.signature)
			if got := isWooWebhookPing(req, []byte(test.body)); got != test.want {
				t.Fatalf("isWooWebhookPing()=%t, want %t", got, test.want)
			}
		})
	}
}

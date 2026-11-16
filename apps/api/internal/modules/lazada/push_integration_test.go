//go:build integration

package lazada

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func TestPushPersistsAndCoalescesNotifications(t *testing.T) {
	db := testdb.NewWithMigrationVersions(t, 105)
	h := Handler{Config: config.LazadaConfig{Enabled: true, AppKey: "key", AppSecret: "secret"}, OrderPoller: &OrderPoller{Pool: db.Pool}}
	body := []byte(`{"seller_id":"123","message_type":0,"site":"lazada_vn","data":{"trade_order_id":"456"}}`)
	mac := hmac.New(sha256.New, []byte("secret"))
	mac.Write(append([]byte("key"), body...))
	signature := hex.EncodeToString(mac.Sum(nil))
	send := func(sig string) int {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/lazada", bytes.NewReader(body))
		r.Header.Set("Authorization", sig)
		w := httptest.NewRecorder()
		h.ReceivePush(w, r)
		return w.Code
	}
	if code := send("invalid"); code != http.StatusUnauthorized {
		t.Fatalf("invalid signature: %d", code)
	}
	for i := 0; i < 2; i++ {
		if code := send(signature); code != http.StatusOK {
			t.Fatalf("signed push: %d", code)
		}
	}
	var count, revision int
	if err := db.Pool.QueryRow(context.Background(), `SELECT count(*), max(revision) FROM lazada_push_orders WHERE seller_id='123' AND external_order_id='456'`).Scan(&count, &revision); err != nil {
		t.Fatal(err)
	}
	if count != 1 || revision != 2 {
		t.Fatalf("count=%d revision=%d", count, revision)
	}
}

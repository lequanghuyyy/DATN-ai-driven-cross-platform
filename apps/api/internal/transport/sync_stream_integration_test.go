//go:build integration

package transport

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/health"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/syncing"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/seed"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func TestSyncStreamRequiresAuthAndAcceptsMobileBearer(t *testing.T) {
	database := testdb.New(t)
	if err := seed.Apply(context.Background(), database.Pool, "test"); err != nil {
		t.Fatal(err)
	}
	service := auth.NewService(database.Pool, time.Hour)
	if _, err := service.CreateUser(context.Background(), "stream-staff@example.test", "stream-test-password", auth.RoleStaff); err != nil {
		t.Fatal(err)
	}
	hub := syncing.NewHub()
	deps := Dependencies{Auth: service, Sync: syncing.NewRepository(database.Pool), SyncHub: hub}
	router := NewWithConfig(
		health.Handler{DB: database.Pool, Timeout: time.Second, Version: "sync-stream-test"},
		RouterConfig{WebOrigins: []string{"https://seller.example"}, WebViewOrigins: []string{"capacitor://localhost"}},
		slog.New(slog.NewJSONHandler(io.Discard, nil)), &deps,
	)
	server := httptest.NewServer(router)
	defer server.Close()

	response, err := server.Client().Get(server.URL + "/api/v1/sync/stream")
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anonymous stream status=%d, want 401", response.StatusCode)
	}

	session, err := service.Login(context.Background(), "stream-staff@example.test", "stream-test-password", auth.ClientMobile)
	if err != nil {
		t.Fatal(err)
	}
	request, err := http.NewRequest(http.MethodGet, server.URL+"/api/v1/sync/stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+session.SessionToken)
	request.Header.Set("Origin", "capacitor://localhost")
	response, err = server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK || !strings.HasPrefix(response.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("mobile stream status=%d content-type=%q", response.StatusCode, response.Header.Get("Content-Type"))
	}
	if response.Header.Get("Access-Control-Allow-Origin") != "capacitor://localhost" || response.Header.Get("Access-Control-Allow-Credentials") != "" {
		t.Fatalf("unexpected WebView CORS headers: %v", response.Header)
	}
	reader := bufio.NewReader(response.Body)
	line, err := reader.ReadString('\n')
	if err != nil || strings.TrimSpace(line) != "event: ready" {
		t.Fatalf("first stream frame=%q, err=%v", line, err)
	}
	_ = response.Body.Close()
	deadline := time.Now().Add(time.Second)
	for hub.Subscribers() != 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if got := hub.Subscribers(); got != 0 {
		t.Fatalf("subscriber count after disconnect=%d, want 0", got)
	}
}

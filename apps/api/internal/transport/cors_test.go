package transport

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRealtimePreflight(t *testing.T) {
	for _, origin := range []string{"https://localhost", "capacitor://localhost", "http://localhost:5173"} {
		t.Run(origin, func(t *testing.T) {
			handler := cors([]string{"http://localhost:5173"}, []string{"https://localhost", "capacitor://localhost"})(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				t.Fatal("preflight must not reach the authenticated stream handler")
			}))
			request := httptest.NewRequest(http.MethodOptions, "/api/v1/sync/stream", nil)
			request.Header.Set("Origin", origin)
			request.Header.Set("Access-Control-Request-Method", http.MethodGet)
			request.Header.Set("Access-Control-Request-Headers", "authorization,cache-control")
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != http.StatusNoContent || response.Header().Get("Access-Control-Allow-Origin") != origin {
				t.Fatalf("preflight: status=%d headers=%v", response.Code, response.Header())
			}
			allowed := strings.ToLower(response.Header().Get("Access-Control-Allow-Headers"))
			for _, header := range []string{"authorization", "cache-control"} {
				if !strings.Contains(allowed, header) {
					t.Errorf("realtime request header %s is not allowed", header)
				}
			}
			if origin == "https://localhost" && response.Header().Get("Access-Control-Allow-Credentials") != "" {
				t.Error("native bearer requests must not enable cookie credentials")
			}
		})
	}
}

func TestRealtimePreflightRejectsUnknownOrigin(t *testing.T) {
	handler := cors(nil, []string{"https://localhost"})(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Fatal("untrusted origin reached the stream handler")
	}))
	request := httptest.NewRequest(http.MethodOptions, "/api/v1/sync/stream", nil)
	request.Header.Set("Origin", "https://untrusted.example")
	request.Header.Set("Access-Control-Request-Method", http.MethodGet)
	request.Header.Set("Access-Control-Request-Headers", "authorization,cache-control")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden || response.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("untrusted origin: status=%d headers=%v", response.Code, response.Header())
	}
}

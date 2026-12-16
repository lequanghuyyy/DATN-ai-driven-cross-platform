package transport

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/health"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/onboarding"
)

type discoveryFake struct{ calls int }

func (f *discoveryFake) Inventory(context.Context, string, string, onboarding.DiscoveryQuery) (onboarding.InventoryDirectory, error) {
	f.calls++
	return onboarding.InventoryDirectory{SelectionOnly: true, Items: []onboarding.InventoryVariant{}}, nil
}
func (f *discoveryFake) Checkpoints(context.Context, string, string, onboarding.DiscoveryQuery) (onboarding.CheckpointDirectory, error) {
	f.calls++
	return onboarding.CheckpointDirectory{Items: []onboarding.SessionCheckpoint{}}, nil
}
func TestDiscoveryTransport(t *testing.T) {
	for _, directory := range []string{"inventory", "checkpoints?kind=preview", "checkpoints?kind=backfill"} {
		for _, kind := range []string{"off", "anonymous", "staff", "admin"} {
			t.Run(directory+kind, func(t *testing.T) {
				f := &discoveryFake{}
				role := auth.RoleAdmin
				if kind == "staff" {
					role = auth.RoleStaff
				}
				deps := &Dependencies{Auth: tikiAuthFixture{role: role}}
				if kind != "off" {
					deps.OnboardingDiscovery = f
				}
				router := New(health.Handler{}, []string{"http://localhost:5173"}, slog.New(slog.NewTextHandler(io.Discard, nil)), deps)
				separator := "?"
				if strings.Contains(directory, "?") {
					separator = "&"
				}
				req := httptest.NewRequest("GET", "/api/v1/onboarding/sessions/11111111-1111-4111-8111-111111111111/"+directory+separator+"shop_id=11111111-1111-4111-8111-111111111111", nil)
				if kind != "anonymous" {
					req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: "fixture"})
				}
				w := httptest.NewRecorder()
				router.ServeHTTP(w, req)
				want := 200
				if kind == "off" {
					want = 404
				} else if kind == "anonymous" {
					want = 401
				} else if kind == "staff" && directory != "checkpoints?kind=backfill" {
					want = 403
				}
				if w.Code != want {
					t.Fatal(w.Code, w.Body.String())
				}
				if want != 200 && f.calls != 0 {
					t.Fatal("unauthorized call")
				}
				if want == 200 && w.Header().Get("Cache-Control") != "no-store" {
					t.Fatal(w.Header())
				}
			})
		}
	}
}
func TestDiscoveryOpenAPI(t *testing.T) {
	b, e := os.ReadFile("openapi.json")
	if e != nil {
		t.Fatal(e)
	}
	var spec struct {
		Components struct {
			Schemas map[string]struct {
				Properties map[string]json.RawMessage `json:"properties"`
			} `json:"schemas"`
		} `json:"components"`
	}
	if e = json.Unmarshal(b, &spec); e != nil {
		t.Fatal(e)
	}
	for name, v := range map[string]any{"InventoryDirectory": onboarding.InventoryDirectory{}, "InventoryVariant": onboarding.InventoryVariant{}, "InventoryListing": onboarding.InventoryListing{}, "CheckpointDirectory": onboarding.CheckpointDirectory{}, "SessionCheckpoint": onboarding.SessionCheckpoint{}} {
		data, _ := json.Marshal(v)
		var fields map[string]any
		json.Unmarshal(data, &fields)
		if len(fields) != len(spec.Components.Schemas[name].Properties) {
			t.Fatal(name, len(fields), len(spec.Components.Schemas[name].Properties))
		}
	}
}

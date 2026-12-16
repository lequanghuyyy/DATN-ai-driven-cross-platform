package onboarding

import (
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestOnboardingActiveScopeErrorIsDistinct(t *testing.T) {
	active := sessionDBError(&pgconn.PgError{Code: "23505", ConstraintName: "onboarding_scope_active_channel"})
	if !errors.Is(active, ErrSessionActive) || !errors.Is(active, ErrSessionConflict) {
		t.Fatalf("active scope lost conflict fence: %v", active)
	}
	w := httptest.NewRecorder()
	sessionHTTPError(w, active)
	if w.Code != 409 || !strings.Contains(w.Body.String(), `"ONBOARDING_ACTIVE_SESSION"`) {
		t.Fatalf("active scope response: %d %s", w.Code, w.Body.String())
	}
	for _, err := range []error{ErrSessionStale, ErrConnectionChanged, sessionDBError(&pgconn.PgError{Code: "23505", ConstraintName: "other_unique_key"})} {
		w := httptest.NewRecorder()
		sessionHTTPError(w, err)
		if w.Code != 409 || strings.Contains(w.Body.String(), "ONBOARDING_ACTIVE_SESSION") {
			t.Fatalf("unrelated conflict became active scope: %d %s", w.Code, w.Body.String())
		}
	}
}

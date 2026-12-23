package onboarding

import (
	"errors"
	"net/http/httptest"
	"testing"
)

func TestUnifiedFilterRejectsAmbiguity(t *testing.T) {
	base := "/?shop_id=11111111-1111-4111-8111-111111111111"
	for _, extra := range []string{"&shop_id=22222222-2222-4222-8222-222222222222", "&actor_id=spoof", "&limit=101", "&limit=-1", "&state=unknown-upstream", "&kind=anything", "&from=tomorrow", "&from=2026-02-01T00:00:00Z&to=2026-01-01T00:00:00Z"} {
		t.Run(extra, func(t *testing.T) {
			if _, e := unifiedHTTPFilter(httptest.NewRequest("GET", base+extra, nil)); !errors.Is(e, ErrSessionInvalid) {
				t.Fatal(e)
			}
		})
	}
	f, e := unifiedHTTPFilter(httptest.NewRequest("GET", base+"&from=2026-01-01T07:00:00%2B07:00&to=2026-01-02T00:00:00Z&dataset_revision=17&limit=25", nil))
	if e != nil || f.From.UTC().Hour() != 0 || f.Revision != "17" || f.Limit != 25 {
		t.Fatal(f, e)
	}
}

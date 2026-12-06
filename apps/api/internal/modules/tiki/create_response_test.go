package tiki

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestCreateResponseRetainsSafeEvidenceWithoutRetryingOrSavingBody(t *testing.T) {
	for _, tc := range []struct {
		status   int
		body     string
		code     string
		rejected bool
	}{
		{422, `{"errors":["The selected brand is disabled fixture-secret"]}`, "TIKI_CREATE_BRAND_REJECTED", true},
		{400, `{"errors":["invalid attribute fixture-token"]}`, "TIKI_CREATE_ATTRIBUTE_REJECTED", true},
		{401, `{"error":"fixture-secret"}`, "TIKI_HTTP_401", true},
		{403, `{}`, "TIKI_HTTP_403", true},
		{404, `{}`, "TIKI_HTTP_404", true},
		{429, `{}`, "TIKI_HTTP_429", false},
		{500, `{}`, "TIKI_HTTP_500", false},
	} {
		calls := 0
		c := fixtureClient(func(*http.Request) (*http.Response, error) {
			calls++
			r := response(tc.status, tc.body)
			r.Header.Set("X-Request-ID", "safe-response-123")
			return r, nil
		})
		var info createResponseInfo
		err := c.requestWithResponse(context.Background(), http.MethodPost, "/integration/v2.1/requests", "fixture-token", []byte(`{}`), new(any), &info)
		raw, _ := json.Marshal(info)
		if err == nil || calls != 1 || info.HTTPStatus != tc.status || info.RequestID != "safe-response-123" || info.ErrorCode != tc.code || info.rejected() != tc.rejected || strings.Contains(string(raw), "fixture") {
			t.Fatalf("unsafe/missing response evidence: %s calls=%d error=%v", raw, calls, err)
		}
	}
	for _, body := range []string{`not json`, `{"request_id":null}`} {
		c := fixtureClient(func(*http.Request) (*http.Response, error) { return response(200, body), nil })
		var info createResponseInfo
		var ack struct {
			TrackID string `json:"track_id"`
		}
		_ = c.requestWithResponse(context.Background(), http.MethodPost, "/integration/v2.1/requests", "token", []byte(`{}`), &ack, &info)
		if info.rejected() || ack.TrackID != "" {
			t.Fatal("malformed acknowledgement treated as definite rejection")
		}
	}
	c := fixtureClient(func(*http.Request) (*http.Response, error) { return nil, errors.New("network gone") })
	var info createResponseInfo
	if err := c.requestWithResponse(context.Background(), http.MethodPost, "/integration/v2.1/requests", "token", []byte(`{}`), new(any), &info); err == nil || info.HTTPStatus != 0 || info.rejected() {
		t.Fatal("transport failure treated as rejected")
	}
}

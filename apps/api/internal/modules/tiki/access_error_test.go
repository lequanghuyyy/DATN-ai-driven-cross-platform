package tiki

import (
	"context"
	"errors"
	"net/http"
	"testing"
)

func TestResourceForbiddenPreservesValidSellerConnection(t *testing.T) {
	c := fixtureClient(func(req *http.Request) (*http.Response, error) {
		if req.Method != "GET" || req.URL.Path != "/integration/v2/sellers/me" {
			t.Fatal("unexpected identity check")
		}
		return response(200, `{"id":5678,"name":"Seller","active":1,"operation_models":["dropship"]}`), nil
	})
	err := c.classifyAccessError(context.Background(), "fixture-token", &APIError{Status: 403})
	var apiErr *APIError
	if !errors.Is(err, ErrPermission) || errors.As(err, &apiErr) || errors.Is(err, ErrIdentity) {
		t.Fatalf("resource 403 may clear seller credentials: %v", err)
	}
}

func TestIdentityRejectionStillInvalidatesCredentials(t *testing.T) {
	c := fixtureClient(func(req *http.Request) (*http.Response, error) { return response(401, `{}`), nil })
	err := c.classifyAccessError(context.Background(), "fixture-token", &APIError{Status: 403})
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != 401 {
		t.Fatalf("invalid identity was accepted: %v", err)
	}
}

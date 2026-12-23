package shopify

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/writegate"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testfixtures"
)

func TestGraphQLAuthorityCommentsAndDefinitions(t *testing.T) {
	for _, tc := range []struct {
		name, doc string
		write     bool
	}{
		{"comment_mutation", "# leading\nmutation M { ok }", true},
		{"bom_comma_mutation", "\ufeff, # first\r\n# second\n mutation M { ok }", true},
		{"comment_query", "# header\nquery Q { ok }", false},
		{"anonymous_field_named_mutation", "{ mutation }", false},
		{"query_named_mutation", "query mutation { ok }", false},
		{"string", "query Q { f(text: \"# mutation { }\") }", false},
		{"block_string", "query Q { f(text: \"\"\"mutation { }\n# text\"\"\") }", false},
		{"input_default", "query Q($v: Input = {a:1}) { f(v:$v) }", false},
		{"fragment_then_query", "fragment F on Shop { id } query Q { shop { ...F } }", false},
		{"fragment_then_mutation", "fragment F on Shop { id } mutation M { shop { ...F } }", true},
		{"query_then_mutation", "query Q { ok } mutation M { ok }", true},
		{"subscription", "subscription S { event }", true},
		{"unterminated_string", "query Q { f(text: \"unfinished) }", true},
		{"unknown", "garbage", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := graphqlNeedsWriteAuthority(tc.doc); got != tc.write {
				t.Fatalf("write=%v expected=%v", got, tc.write)
			}
			db := &testfixtures.PermissionDatabase{}
			requests := 0
			client := authorityClient(gateHTTP(func(*http.Request) (*http.Response, error) {
				requests++
				return authorityResponse(200, `{"data":{"ok":true}}`), nil
			}))
			ctx := writegate.Bind(context.Background(), db, writegate.Target{ChannelID: "11111111-1111-4111-8111-111111111111", VariantID: "22222222-2222-4222-8222-222222222222"})
			_, e := client.graphql(ctx, tc.doc, nil, true)
			if tc.write && (!writegate.IsBlocked(e) || requests != 0) || !tc.write && (e != nil || requests != 1) {
				t.Fatalf("requests=%d err=%v", requests, e)
			}
		})
	}
}

func authorityResponse(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}
func authorityClient(doer httpDoer) *APIClient {
	c := newAPIClient(config.ShopifyConfig{ShopDomain: "fixture.myshopify.com", ClientID: "authored-app", ClientSecret: "authored-secret"}, "https://fixture.myshopify.com", doer, time.Now, func(context.Context, time.Duration) error { return nil })
	c.cached = accessToken{value: "authored-token", expiresAt: time.Now().Add(time.Hour), scopes: map[string]struct{}{"write_products": {}}}
	return c
}

type authorityPermit struct {
	owner  *authorityCoordinator
	closed bool
}

func (p *authorityPermit) Close() {
	if !p.closed {
		p.closed = true
		p.owner.live--
		p.owner.closed++
	}
}
func (p *authorityPermit) Complete(context.Context, RateLimitObservation, int, string, time.Duration, string, int) error {
	return p.owner.completeErr
}

type authorityCoordinator struct {
	live, closed, acquired int
	completeErr            error
	afterAcquire           func()
}

func (c *authorityCoordinator) Acquire(context.Context, string, string, string, string) (GraphQLRatePermit, error) {
	if c.live != 0 {
		return nil, errors.New("previous attempt retained admission")
	}
	c.live++
	c.acquired++
	if c.afterAcquire != nil {
		c.afterAcquire()
	}
	return &authorityPermit{owner: c}, nil
}

type authorityBadBody struct{}

func (authorityBadBody) Read([]byte) (int, error) { return 0, errors.New("authored body failure") }
func (authorityBadBody) Close() error             { return nil }

func TestGraphQLPermitReleasedBeforeEveryRetryOrReturn(t *testing.T) {
	for _, mode := range []string{"ok", "transport", "read_body", "401", "429", "500", "403", "json", "null", "complete_error", "revoked_after_acquire"} {
		t.Run(mode, func(t *testing.T) {
			db := &testfixtures.PermissionDatabase{}
			db.Allowed.Store(true)
			coord := &authorityCoordinator{}
			requests := 0
			client := authorityClient(gateHTTP(func(*http.Request) (*http.Response, error) {
				requests++
				switch mode {
				case "transport":
					return nil, errors.New("authored transport failure")
				case "read_body":
					r := authorityResponse(200, "")
					r.Body = authorityBadBody{}
					return r, nil
				case "401":
					return authorityResponse(401, "{}"), nil
				case "429":
					return authorityResponse(429, "{}"), nil
				case "500":
					return authorityResponse(500, "{}"), nil
				case "403":
					return authorityResponse(403, "{}"), nil
				case "json":
					return authorityResponse(200, "{"), nil
				case "null":
					return authorityResponse(200, `{"data":null}`), nil
				}
				return authorityResponse(200, `{"data":{"ok":true}}`), nil
			}))
			client.coordinator = coord
			client.wait = func(context.Context, time.Duration) error {
				if coord.live != 0 {
					t.Fatal("permit held across retry wait")
				}
				return nil
			}
			if mode == "complete_error" {
				coord.completeErr = errors.New("authored metrics failure")
			}
			if mode == "revoked_after_acquire" {
				coord.afterAcquire = func() { db.Allowed.Store(false) }
			}
			// Keep 401 retry within GraphQL: an OAuth fixture handles refresh.
			if mode == "401" {
				client.http = gateHTTP(func(r *http.Request) (*http.Response, error) {
					if strings.Contains(r.URL.Path, "oauth") {
						return authorityResponse(200, `{"access_token":"authored-token","expires_in":3600,"scope":"write_products"}`), nil
					}
					requests++
					return authorityResponse(401, "{}"), nil
				})
			}
			ctx := writegate.Bind(context.Background(), db, writegate.Target{ChannelID: "11111111-1111-4111-8111-111111111111", VariantID: "22222222-2222-4222-8222-222222222222"})
			_, e := client.graphql(ctx, "mutation M { ok }", nil, true)
			if coord.live != 0 || coord.acquired != coord.closed {
				t.Fatalf("leaked admission: %+v err=%v", coord, e)
			}
			if mode == "ok" && (e != nil || requests != 1) || mode != "ok" && e == nil {
				t.Fatalf("wrong attempt outcome: %s requests=%d error=%v", mode, requests, e)
			}
			if (mode == "transport" || mode == "read_body" || mode == "500") && requests != maxHTTPAttempts {
				t.Fatalf("retry path not exercised: %s requests=%d", mode, requests)
			}
			if mode == "revoked_after_acquire" && (!writegate.IsBlocked(e) || requests != 0) {
				t.Fatalf("late revocation sent HTTP: %d %v", requests, e)
			}
			coord.afterAcquire = nil
			coord.completeErr = nil
			client.http = gateHTTP(func(*http.Request) (*http.Response, error) {
				return authorityResponse(200, `{"data":{"ok":true}}`), nil
			})
			if _, e = client.graphql(ctx, "# still read-only\nquery FollowingRead { ok }", nil, true); e != nil || coord.live != 0 {
				t.Fatalf("following read deferred/leaked: %v", e)
			}
		})
	}
}

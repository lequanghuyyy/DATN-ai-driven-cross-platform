package publications

import (
	"context"
	"testing"
)

func TestUnmanagedShopifyVisibility(t *testing.T) {
	for _, tc := range []struct {
		status    string
		published bool
		err       error
		code      string
	}{
		{"DRAFT", false, nil, "SHOPIFY_DRAFT_HIDDEN"},
		{"ACTIVE", false, nil, "SHOPIFY_ALREADY_HIDDEN"},
		{"ACTIVE", true, nil, "SHOPIFY_PUBLICATION_NOT_OWNED"},
		{"", false, context.DeadlineExceeded, "SHOPIFY_VISIBILITY_UNKNOWN"},
	} {
		t.Run(tc.code, func(t *testing.T) {
			p := Preview{Operation: OperationUnpublish}
			p.addIssue("SHOPIFY_PUBLICATION_WRITE_DISABLED", "disabled", "operation")
			p.addVisibilityIssue(tc.status, tc.published, tc.err)
			if len(p.Issues) != 2 || p.Issues[0].Code != "SHOPIFY_PUBLICATION_WRITE_DISABLED" || p.Issues[1].Code != tc.code || p.Ready {
				t.Fatalf("unexpected preview: %+v", p)
			}
		})
	}
}

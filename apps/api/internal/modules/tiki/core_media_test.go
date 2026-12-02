package tiki

import (
	"bytes"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
)

func TestCoreMediaCapabilityBindsProductImageContentAndExpiry(t *testing.T) {
	cfg := config.TikiConfig{ExpectedSellerID: "5678", MediaPublicURL: "https://media.example.org/api/v1/webhooks/shopify", TokenEncryptionKey: make([]byte, 32)}
	product := "11111111-1111-4111-8111-111111111111"
	media := PublicationMedia{ID: "22222222-2222-4222-8222-222222222222", SHA256: strings.Repeat("a", 64), MimeType: "image/png"}
	u, err := signedCoreImageURL(cfg, product, media, time.Now().Add(coreMediaTTL))
	if err != nil {
		t.Fatal(err)
	}
	parsed, _ := url.Parse(u)
	if parsed.RawQuery != "" || !strings.HasSuffix(u, ".png") || !publicPublicationURL(u) {
		t.Fatalf("unsafe Core media URL: %v", err)
	}
	sig := mediaSignature(cfg, product, media.ID, media.SHA256, "123")
	for _, other := range [][]byte{mediaSignature(cfg, "other", media.ID, media.SHA256, "123"), mediaSignature(cfg, product, "other", media.SHA256, "123"), mediaSignature(cfg, product, media.ID, "changed", "123"), mediaSignature(cfg, product, media.ID, media.SHA256, "124")} {
		if bytes.Equal(sig, other) {
			t.Fatal("capability escaped its intended image/version/expiry")
		}
	}
	cfg.MediaPublicURL = "http://localhost:5173"
	if _, err := signedCoreImageURL(cfg, product, media, time.Now()); err == nil {
		t.Fatal("private gateway accepted")
	}
}

func TestCoreMediaSatisfiesImageRequirementWithoutManualURL(t *testing.T) {
	spec := completePublicationSpec()
	spec.ImageURLs = []string{}
	core := PublicationProjection{Media: []PublicationMedia{{ID: "core-image"}}, Name: "Core", Description: "Content", Currency: "VND", Variants: []PublicationVariant{{SKU: "CORE-A", Price: "100"}}}
	for _, issue := range PublicationIssues(spec, core, "draft") {
		if issue.Code == "TIKI_PUBLIC_MEDIA_REQUIRED" {
			t.Fatal("existing Core media demanded another upload")
		}
	}
}

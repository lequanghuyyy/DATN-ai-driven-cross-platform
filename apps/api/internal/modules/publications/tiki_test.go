package publications

import (
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/tiki"
)

func TestTikiFingerprintBindsConfigurationAndRetainsLegacyKeys(t *testing.T) {
	input := ActionInput{ChannelID: "channel", Operation: OperationDraft, ExpectedProductVersion: 1}
	legacy := actionFingerprint("product", input)
	input.TikiSpec = &tiki.PublicationSpec{CategoryID: "9007199254740993"}
	first := actionFingerprint("product", input)
	input.TikiSpec.CategoryID = "9007199254740994"
	if actionFingerprint("product", input) == first || first == legacy {
		t.Fatal("different Tiki configuration reused a request fingerprint")
	}
	input.TikiSpec = nil
	if actionFingerprint("product", input) != legacy {
		t.Fatal("legacy request-key replay changed")
	}
	for value, want := range map[string]string{"100.0000": "100", "90071992547409.0000": "90071992547409",
		"100.0010": "100.0010", "1e3": "1e3", "0": "0", "": ""} {
		if got := normalizeTikiPrice(value); got != want {
			t.Fatalf("%s became %s, want %s", value, got, want)
		}
	}
}

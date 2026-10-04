package inventory

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// Temporary probe: does text() cut mid-rune on a Vietnamese justification?
func TestProbeTextTruncation(t *testing.T) {
	// "Nhập " is 4 runes / 9 bytes. A reason of 200 such phrases crosses the 500-byte
	// limit in the middle of a multi-byte character.
	var b strings.Builder
	for i := 0; i < 200; i++ {
		b.WriteString("Nhập ")
	}
	long := b.String()
	got := text(long, maxReasonLength)
	t.Logf("input: %d runes / %d bytes", utf8.RuneCountInString(long), len(long))
	t.Logf("clip:  %d runes / %d bytes", utf8.RuneCountInString(got), len(got))
	t.Logf("valid utf8 after clip: %v", utf8.ValidString(got))
	if !utf8.ValidString(got) {
		t.Errorf("CLIPPED MID-RUNE — invalid UTF-8 stored in the database")
	}
}
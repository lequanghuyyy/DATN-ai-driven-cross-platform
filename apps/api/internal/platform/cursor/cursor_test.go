package cursor

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"
)

const (
	someUUID = "10000000-0000-4000-8000-000000000001"
	otherID  = "20000000-0000-4000-8000-000000000002"
)

func TestStringCursorRoundTrips(t *testing.T) {
	for _, key := range []string{"SHOE-001-BLK-41", "Running Shoe 001", "a", "s p a c e", "0"} {
		encoded := Encode(key, someUUID)
		gotKey, gotID, err := DecodeString(encoded)
		if err != nil {
			t.Fatalf("key %q: %v", key, err)
		}
		if gotKey != key || gotID != someUUID {
			t.Fatalf("key %q round-tripped to (%q,%q)", key, gotKey, gotID)
		}
	}
}

// TestCursorIsOpaqueButNotSecret pins the documented contract: a client may not read the
// cursor, but nothing here claims it is signed. What matters is that a client CANNOT
// manufacture one that decodes, because a forged id would silently skip rows.
func TestCursorIsOpaqueButNotSecret(t *testing.T) {
	encoded := Encode("SHOE-001-BLK-41", someUUID)
	if strings.Contains(encoded, "SHOE") || strings.Contains(encoded, someUUID) {
		t.Fatalf("cursor leaks its contents: %q", encoded)
	}
	if _, err := base64.RawURLEncoding.DecodeString(encoded); err != nil {
		t.Fatalf("cursor is not decodable base64url: %v", err)
	}
}

func TestTimeCursorRoundTripsWithFullPrecision(t *testing.T) {
	// Nanoseconds must survive: two orders placed in the same millisecond are separated
	// by (placed_at, id), and a truncated timestamp would make page 2 repeat a row.
	stamps := []time.Time{
		time.Date(2026, 10, 4, 12, 0, 0, 0, time.UTC),
		time.Date(2026, 10, 4, 12, 0, 0, 1, time.UTC),
		time.Date(2026, 10, 4, 12, 0, 0, 999999999, time.UTC),
	}
	for _, want := range stamps {
		got, id, err := DecodeTime(Encode(want.Format(time.RFC3339Nano), someUUID))
		if err != nil {
			t.Fatalf("%s: %v", want, err)
		}
		if !got.Equal(want) {
			t.Fatalf("timestamp lost precision: %s -> %s", want, got)
		}
		if id != someUUID {
			t.Fatalf("id changed: %q", id)
		}
	}
	// A non-UTC stamp must come back normalised, otherwise the keyset comparison against
	// a timestamptz column shifts by the offset.
	east := time.FixedZone("UTC+7", 7*3600)
	local := time.Date(2026, 10, 4, 19, 0, 0, 0, east)
	got, _, err := DecodeTime(Encode(local.Format(time.RFC3339Nano), someUUID))
	if err != nil {
		t.Fatal(err)
	}
	if !got.Equal(local) {
		t.Fatalf("offset was not normalised: %s -> %s", local, got)
	}
	if got.Location() != time.UTC {
		t.Fatalf("cursor came back in %v, want UTC", got.Location())
	}
}

// TestForgedCursorsAreRefusedNotReset is the reason decode never falls back to the start
// of the list. A silently-reset cursor makes page 2 look like page 1, and the caller sees
// no error at all — the walk just quietly never ends.
func TestForgedCursorsAreRefusedNotReset(t *testing.T) {
	valid := Encode("SHOE-001-BLK-41", someUUID)
	for _, bad := range []string{
		"",
		" ",
		"not-base64!!",
		"YWJj",         // base64 of "abc": no separator
		"MjAyMDAwMDAw", // base64 of digits only
		base64.RawURLEncoding.EncodeToString([]byte("|" + someUUID)),    // empty key
		base64.RawURLEncoding.EncodeToString([]byte("key|")),            // empty id
		base64.RawURLEncoding.EncodeToString([]byte("key|not-a-uuid")),  // bad id
		base64.RawURLEncoding.EncodeToString([]byte("a|b|" + someUUID)), // extra separator
		"key|" + someUUID, // not encoded
	} {
		if _, _, err := DecodeString(bad); err == nil {
			t.Fatalf("accepted forged cursor %q", bad)
		}
		if _, _, err := DecodeTime(bad); err == nil {
			t.Fatalf("accepted forged cursor %q as a time cursor", bad)
		}
	}
	// A structurally valid cursor with a non-timestamp key must be refused by DecodeTime.
	// Products and inventory legitimately carry text keys, so only the time variant can
	// reject it — but it must, or `placed_at` would be compared against "SHOE-001".
	if _, _, err := DecodeTime(valid); err == nil {
		t.Fatal("a text key was accepted as a timestamp")
	}
}

// TestUppercaseUUIDSurvivesAsADistinctCursor pins the actual contract: the id is validated
// for SHAPE, not case. Handlers that pass one to a query lowercase it themselves
// (products.Get does exactly that), so a cursor carrying an uppercase id is accepted
// here and normalised downstream. What this forbids is a malformed id.
func TestUppercaseUUIDSurvivesAsADistinctCursor(t *testing.T) {
	upper := strings.ToUpper(someUUID)
	gotKey, gotID, err := DecodeString(Encode("SHOE-001-BLK-41", upper))
	if err != nil {
		t.Fatalf("a well-formed uppercase uuid was refused: %v", err)
	}
	// The cursor must carry it through verbatim: lowercasing here would be fine too, but
	// silently rewriting a client-supplied value is not this package's job.
	if gotKey != "SHOE-001-BLK-41" || gotID != upper {
		t.Fatalf("cursor rewrote the id: got %q want %q", gotID, upper)
	}
	if _, _, err := DecodeString(Encode("SHOE-001-BLK-41", otherID)); err != nil {
		t.Fatalf("rejected a valid uuid: %v", err)
	}
	// Shape is still enforced: right length, wrong characters.
	for _, bad := range []string{
		"10000000-0000-4000-8000-00000000000",   // too short
		"10000000-0000-4000-8000-0000000000011", // too long
		"1000000g-0000-4000-8000-000000000001",  // not hex
		"1000000000004000400080000000000001",    // no dashes
	} {
		if _, _, err := DecodeString(Encode("k", bad)); err == nil {
			t.Fatalf("accepted malformed id %q", bad)
		}
	}
}

// TestEmptyKeyIsRefused guards the keyset predicate. An empty key would make the
// comparison `(name, id) > (”, id)` which starts the walk at the beginning of the
// catalogue while the caller believes it is resuming — that is the same silent-reset
// bug as a forged cursor, reached legitimately.
func TestEmptyKeyIsRefused(t *testing.T) {
	if _, _, err := DecodeString(Encode("", someUUID)); err == nil {
		t.Fatal("accepted a cursor with an empty sort key")
	}
}

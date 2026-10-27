// Package cursor implements opaque keyset pagination cursors.
//
// A cursor is base64 of "RFC3339Nano|id". It is opaque to clients but NOT trusted:
// anything that fails to decode is rejected as a 400 by the caller, never treated as
// "start from the beginning". A silently-reset cursor is the quietest possible pagination
// bug — it makes page 2 look like page 1 and hides rows forever.
package cursor

import (
	"encoding/base64"
	"errors"
	"strings"
	"time"
)

var ErrInvalid = errors.New("invalid pagination cursor")

// Encode builds the cursor that resumes a keyset walk immediately after (key, id).
// The key is formatted separately by each caller because the keyset columns differ
// (product name, SKU, placed_at); id is always the tiebreaker.
func Encode(key string, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(key + "|" + id))
}

// EncodeOpaque is for keysets whose stable tie-breaker is an opaque provider ID rather than
// a UUID (for example, a Shopify GID). It has the same untrusted input boundary as Encode.
func EncodeOpaque(key string, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(key + "|" + id))
}

// DecodeOpaque validates the pair shape and bounds before callers use either value as a
// parameterized keyset value. Unlike DecodeString, it does not assume the tie-breaker is a UUID.
func DecodeOpaque(value string) (string, string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil || len(raw) > 1024 {
		return "", "", ErrInvalid
	}
	key, id, ok := strings.Cut(string(raw), "|")
	if !ok || key == "" || id == "" || len(key) > 255 || len(id) > 255 {
		return "", "", ErrInvalid
	}
	return key, id, nil
}

// DecodeTime parses a cursor whose key is a timestamp.
func DecodeTime(value string) (time.Time, string, error) {
	key, id, err := decode(value)
	if err != nil {
		return time.Time{}, "", err
	}
	ts, err := time.Parse(time.RFC3339Nano, key)
	if err != nil {
		return time.Time{}, "", ErrInvalid
	}
	return ts.UTC(), id, nil
}

// DecodeString parses a cursor whose key is a text column.
func DecodeString(value string) (string, string, error) {
	key, id, err := decode(value)
	if err != nil {
		return "", "", err
	}
	return key, id, nil
}

func decode(value string) (string, string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return "", "", ErrInvalid
	}
	key, id, ok := strings.Cut(string(raw), "|")
	if !ok || key == "" || !validUUID(id) {
		return "", "", ErrInvalid
	}
	return key, id, nil
}

func validUUID(s string) bool {
	if len(s) != 36 || s[8] != '-' || s[13] != '-' || s[18] != '-' || s[23] != '-' {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if i == 8 || i == 13 || i == 18 || i == 23 {
			continue
		}
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

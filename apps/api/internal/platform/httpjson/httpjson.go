// Package httpjson holds the one body decoder every write route shares.
//
// It was extracted from reservations.decodeCommand verbatim so that orders and adjust
// get exactly the same behaviour — 415 on the wrong media type, 413 past the ceiling,
// 400 on unknown/duplicate/null fields — rather than three subtly different copies.
// TestCommandBodyValidation in the reservations package is the specification this
// extracted from; it still guards this code through the reserve/sell/release routes.
package httpjson

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
)

// MaxBodyBytes bounds a command body. Every write route in this API accepts a small
// object; a large one is either a mistake or an attempt to exhaust memory.
const MaxBodyBytes = 16 * 1024

// Failer reports a rejection. Handlers pass their own error writer so the response
// shape stays whatever that package already emits.
type Failer func(status int, code, message string)

// WriteError is the shared JSON error envelope: {"error":{code,message,request_id}}.
func WriteError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]string{"code": code, "message": message, "request_id": w.Header().Get("X-Request-ID")},
	})
}

// Encode writes a success body. The status line is written here rather than by the
// caller so every response in this API carries the same headers.
func Encode(w http.ResponseWriter, body any) error {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	return json.NewEncoder(w).Encode(body)
}

// Object decodes exactly one flat JSON object into target.
//
// Flat command objects only. Duplicate keys are rejected rather than silently taking
// the final value, and nulls are rejected rather than decoding to a Go zero: a body
// that says {"quantity": null} is a client bug, not a request for zero.
func Object(w http.ResponseWriter, r *http.Request, target any, allowed map[string]bool, fail Failer) bool {
	return ObjectWithLimit(w, r, target, allowed, fail, MaxBodyBytes)
}

// ObjectWithLimit lets bounded batch commands use the same validation as smaller writes.
func ObjectWithLimit(w http.ResponseWriter, r *http.Request, target any, allowed map[string]bool, fail Failer, limit int64) bool {
	return decodeObject(w, r, target, allowed, nil, fail, limit)
}

// ObjectWithNullable keeps strict validation except for explicitly nullable fields.
func ObjectWithNullable(w http.ResponseWriter, r *http.Request, target any, allowed, nullable map[string]bool, fail Failer) bool {
	return decodeObject(w, r, target, allowed, nullable, fail, MaxBodyBytes)
}

func decodeObject(w http.ResponseWriter, r *http.Request, target any, allowed, nullable map[string]bool, fail Failer, limit int64) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" || (r.Header.Get("Content-Encoding") != "" && r.Header.Get("Content-Encoding") != "identity") {
		fail(415, "UNSUPPORTED_MEDIA_TYPE", "Use application/json without content encoding")
		return false
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		var large *http.MaxBytesError
		if errors.As(err, &large) {
			fail(413, "PAYLOAD_TOO_LARGE", fmt.Sprintf("Command body exceeds %d KiB", limit/1024))
		} else {
			fail(400, "VALIDATION_ERROR", "Cannot read JSON command")
		}
		return false
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	token, err := d.Token()
	if err != nil || token != json.Delim('{') {
		fail(400, "VALIDATION_ERROR", "Expected one JSON object")
		return false
	}
	keys := map[string]bool{}
	for d.More() {
		token, err = d.Token()
		name, ok := token.(string)
		if err != nil || !ok || keys[name] || !allowed[name] {
			fail(400, "VALIDATION_ERROR", "Unknown or duplicate JSON field")
			return false
		}
		keys[name] = true
		var value json.RawMessage
		if d.Decode(&value) != nil || !nullable[name] && bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			fail(400, "VALIDATION_ERROR", "Fields cannot be null")
			return false
		}
	}
	if _, err = d.Token(); err != nil {
		fail(400, "VALIDATION_ERROR", "Invalid JSON object")
		return false
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		fail(400, "VALIDATION_ERROR", "Expected only one JSON object")
		return false
	}
	d = json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(target) != nil {
		fail(400, "VALIDATION_ERROR", "Unknown field or invalid field type")
		return false
	}
	return true
}

package httpjson

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// command mirrors reservations.ReserveRequest field for field. The table below is the
// one from TestCommandBodyValidation in the reservations package, ported here because
// this package is the implementation that table actually guards: it used to protect
// decodeCommand before that moved, and orders and adjust now depend on the same rules.
type command struct {
	SKU           string `json:"sku"`
	OrderID       string `json:"order_id"`
	Quantity      int32  `json:"quantity"`
	TTLSecond     *int32 `json:"ttl_seconds"`
	ReservationID string `json:"reservation_id"`
}

func allowedReserveFields() map[string]bool {
	return map[string]bool{"sku": true, "order_id": true, "quantity": true, "ttl_seconds": true}
}

// refusal is what the Failer was told. The local variable holding one is never named
// refusal, so the type stays usable inside its own scope.
type refusal struct {
	status int
	code   string
}

func decode(t *testing.T, body, ctype, encoding string, allowed map[string]bool) (*command, refusal) {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, "/api/v1/inventory/reserve", strings.NewReader(body))
	r.Header.Set("Content-Type", ctype)
	if encoding != "" {
		r.Header.Set("Content-Encoding", encoding)
	}
	w := httptest.NewRecorder()
	w.Header().Set("X-Request-ID", "trusted")
	var target command
	var got refusal
	// The real handlers hand Object their own error writer; do the same, so the envelope
	// assertions below exercise the bytes a client would actually receive.
	ok := Object(w, r, &target, allowed, func(status int, code, message string) {
		got = refusal{status, code}
		WriteError(w, status, code, message)
	})
	if ok {
		return &target, refusal{}
	}
	if got.status == 0 {
		t.Fatalf("Object reported failure without writing an error: %d %s", w.Code, w.Body.String())
	}
	// Every rejection must be a well-formed error envelope carrying the trusted request
	// id. Echoing a client-supplied request id instead would be a log-injection vector.
	if w.Code != got.status {
		t.Fatalf("Failer said %d but the recorder says %d", got.status, w.Code)
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("rejection is not JSON: %q", ct)
	}
	if cc := w.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("rejection is cacheable: %q", cc)
	}
	if sent := w.Body.String(); !strings.Contains(sent, `"request_id":"trusted"`) {
		t.Fatalf("rejection lost the trusted request id: %s", sent)
	}
	return nil, got
}

func TestObjectAcceptsExactlyOneFlatObject(t *testing.T) {
	valid := `{"sku":"A","order_id":"30000000-0000-4000-8000-000000000001","quantity":1}`
	full := command{SKU: "A", OrderID: "30000000-0000-4000-8000-000000000001", Quantity: 1}
	cases := []struct {
		name, body, ctype, encoding string
		want                        command
	}{
		{"minimal", `{"quantity":1}`, "application/json", "", command{Quantity: 1}},
		{"all fields", valid, "application/json", "", full},
		{"charset", valid, "application/json; charset=utf-8", "", full},
		{"identity encoding", valid, "application/json", "identity", full},
		{"empty object", `{}`, "application/json", "", command{}},
		{"field order irrelevant", `{"quantity":2,"sku":"B"}`, "application/json", "", command{SKU: "B", Quantity: 2}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, refused := decode(t, c.body, c.ctype, c.encoding, allowedReserveFields())
			if refused.status != 0 {
				t.Fatalf("rejected a valid body: %+v", refused)
			}
			if *got != c.want {
				t.Fatalf("decoded %+v, want %+v", *got, c.want)
			}
		})
	}
}

func TestObjectRejectsMalformedBodies(t *testing.T) {
	bad400 := refusal{400, "VALIDATION_ERROR"}
	bad415 := refusal{415, "UNSUPPORTED_MEDIA_TYPE"}
	cases := []struct {
		name, body, ctype, encoding string
		want                        refusal
	}{
		{"bad media", `{"quantity":1}`, "text/plain", "", bad415},
		{"no media", `{"quantity":1}`, "", "", bad415},
		{"vendor json", `{"quantity":1}`, "application/vnd.api+json", "", bad415},
		{"gzip encoding", `{"quantity":1}`, "application/json", "gzip", bad415},
		{"deflate encoding", `{"quantity":1}`, "application/json", "deflate", bad415},
		{"empty", "", "application/json", "", bad400},
		{"null document", `null`, "application/json", "", bad400},
		{"array", `[]`, "application/json", "", bad400},
		{"scalar", `7`, "application/json", "", bad400},
		{"string", `"x"`, "application/json", "", bad400},
		{"truncated", `{`, "application/json", "", bad400},
		{"two objects", `{"quantity":1}{"quantity":2}`, "application/json", "", bad400},
		{"trailing garbage", `{"quantity":1} oops`, "application/json", "", bad400},
		{"duplicate key", `{"quantity":1,"quantity":2}`, "application/json", "", bad400},
		{"duplicate same value", `{"sku":"A","sku":"A"}`, "application/json", "", bad400},
		{"null field", `{"quantity":null}`, "application/json", "", bad400},
		{"unknown field", `{"unexpected":true}`, "application/json", "", bad400},
		{"fraction", `{"quantity":1.5}`, "application/json", "", bad400},
		{"string for int", `{"quantity":"2"}`, "application/json", "", bad400},
		{"int overflow", `{"quantity":99999999999999}`, "application/json", "", bad400},
		{"nested object", `{"sku":{"a":1}}`, "application/json", "", bad400},
		{"nested array", `{"sku":[1]}`, "application/json", "", bad400},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, refused := decode(t, c.body, c.ctype, c.encoding, allowedReserveFields())
			if got != nil {
				t.Fatalf("accepted a malformed body as %+v", *got)
			}
			if refused != c.want {
				t.Fatalf("got %+v, want %+v", refused, c.want)
			}
		})
	}
}

// TestOversizedBodyIsRefusedRatherThanTruncated matters because a body cut off mid-JSON is
// a syntax error, and reporting it as one would tell the client "your JSON is broken"
// when the real answer is "your JSON is too big".
func TestOversizedBodyIsRefusedRatherThanTruncated(t *testing.T) {
	huge := `{"sku":"` + strings.Repeat("A", MaxBodyBytes+1024) + `"}`
	if got, refused := decode(t, huge, "application/json", "", allowedReserveFields()); got != nil ||
		refused != (refusal{413, "PAYLOAD_TOO_LARGE"}) {
		t.Fatalf("oversized body: decoded=%v refused=%+v", got != nil, refused)
	}
	// A body just under the ceiling still decodes, so the limit is not accidental.
	under := `{"sku":"` + strings.Repeat("A", MaxBodyBytes-64) + `"}`
	if _, refused := decode(t, under, "application/json", "", allowedReserveFields()); refused.status != 0 {
		t.Fatalf("a body under the ceiling was rejected: %+v", refused)
	}
}

// TestAllowedSetIsWhatIsChecked pins that the guard is the caller's key set, not a
// hardcoded list. orders and adjust allow different fields from reserve, and a decoder
// that ignored its argument would reject valid order bodies.
func TestAllowedSetIsWhatIsChecked(t *testing.T) {
	sellOnly := map[string]bool{"reservation_id": true}
	if _, refused := decode(t, `{"reservation_id":"x"}`, "application/json", "", sellOnly); refused.status != 0 {
		t.Fatalf("an allowed field was rejected: %+v", refused)
	}
	// The same body against the reserve field set must be refused.
	if _, refused := decode(t, `{"reservation_id":"x"}`, "application/json", "", allowedReserveFields()); refused.status != 400 {
		t.Fatalf("a field outside the allowed set was accepted: %+v", refused)
	}
	// An empty allow-list accepts only {}.
	if _, refused := decode(t, `{}`, "application/json", "", map[string]bool{}); refused.status != 0 {
		t.Fatalf("an empty object was rejected by an empty allow-list: %+v", refused)
	}
}

func TestEncodeWritesTheSharedResponseHeaders(t *testing.T) {
	w := httptest.NewRecorder()
	if err := Encode(w, map[string]any{"ok": true}); err != nil {
		t.Fatal(err)
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Fatalf("content type %q", ct)
	}
	if cc := w.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("cache control %q", cc)
	}
	if body := strings.TrimSpace(w.Body.String()); body != `{"ok":true}` {
		t.Fatalf("body %q", body)
	}
}

func TestWriteErrorCarriesTheTrustedRequestID(t *testing.T) {
	w := httptest.NewRecorder()
	w.Header().Set("X-Request-ID", "req-7")
	WriteError(w, http.StatusConflict, "INSUFFICIENT_STOCK", "Not enough sellable stock")
	body := w.Body.String()
	if !strings.Contains(body, `"code":"INSUFFICIENT_STOCK"`) || !strings.Contains(body, `"request_id":"req-7"`) {
		t.Fatalf("error envelope wrong: %s", body)
	}
	// The message is the only free text, and it never carries SQL or driver detail.
	if strings.Contains(body, "SELECT") || strings.Contains(body, "pgx") {
		t.Fatalf("error envelope leaked internals: %s", body)
	}
}

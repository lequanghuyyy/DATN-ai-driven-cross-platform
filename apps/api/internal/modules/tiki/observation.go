package tiki

import (
	"bytes"
	"encoding/json"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/channels"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/orders"
)

const maxProductPayload = 64 << 10

var integerText = regexp.MustCompile(`^-?(?:0|[1-9][0-9]{0,31})$`)
var signedDecimal = regexp.MustCompile(`^-?(?:0|[1-9][0-9]{0,15})(?:\.[0-9]{1,4})?$`)

// Timestamp strings in the Order API are UTC+07:00, not the server's local timezone.
func tikiTime(value string) (time.Time, error) {
	t, err := time.ParseInLocation("2006-01-02 15:04:05", value, time.FixedZone("Tiki", 7*60*60))
	if err != nil || len(value) != 19 {
		return time.Time{}, ErrInvalid
	}
	return t.UTC(), nil
}

type evidence struct {
	channels.RemoteObservation
	err error
}

func newEvidence(source string, at time.Time) *evidence {
	return &evidence{RemoteObservation: channels.RemoteObservation{
		Source: source, ObservedAt: at.UTC(), Verification: "contract_only", Fields: map[string]channels.RemoteField{},
	}}
}

func object(raw []byte) (map[string]json.RawMessage, error) {
	var m map[string]json.RawMessage
	if len(bytes.TrimSpace(raw)) == 0 || bytes.TrimSpace(raw)[0] != '{' || json.Unmarshal(raw, &m) != nil || m == nil {
		return nil, ErrInvalid
	}
	return m, nil
}

func (e *evidence) field(m map[string]json.RawMessage, key, path, kind, unit, semantics string) *string {
	f := channels.RemoteField{State: "missing", Kind: kind, Unit: unit, Semantics: semantics, Verification: "documented"}
	raw, ok := m[key]
	if ok {
		f.State = "null"
		if !bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			f.State = "value"
			var value string
			valid := true
			switch kind {
			case "string", "url", "enum", "timestamp":
				valid = json.Unmarshal(raw, &value) == nil
			case "identifier":
				var id RemoteID
				valid = json.Unmarshal(raw, &id) == nil
				value = string(id)
			case "decimal", "integer", "boolean":
				value = string(raw)
				if kind == "decimal" {
					// Numeric strings are accepted without ever decoding into float64.
					if len(raw) > 0 && raw[0] == '"' {
						valid = json.Unmarshal(raw, &value) == nil
					}
					valid = valid && signedDecimal.MatchString(value)
				} else if kind == "integer" {
					valid = integerText.MatchString(value)
				} else {
					valid = value == "true" || value == "false"
				}
			case "object":
				_, err := object(raw)
				valid = err == nil
				value = "present"
			case "collection":
				var rows []json.RawMessage
				valid = json.Unmarshal(raw, &rows) == nil && rows != nil && len(rows) <= 100
				value = strconv.Itoa(len(rows))
			default:
				valid = false
			}
			if kind == "url" && value != "" {
				u, err := url.Parse(value)
				valid = valid && err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" && u.User == nil && u.RawQuery == "" && u.Fragment == ""
			}
			if kind == "timestamp" {
				t, err := tikiTime(value)
				valid = valid && err == nil
				value = t.Format(time.RFC3339)
			}
			if len(value) > 2048 || !valid {
				e.err = ErrInvalid
				return nil
			}
			f.Value = &value
		}
	}
	e.Fields[path] = f
	return f.Value
}

func (e *evidence) unverified(path string) {
	f := e.Fields[path]
	f.Verification = "unverified"
	e.Fields[path] = f
}

func (e *evidence) finish() error {
	if e.err != nil || channels.ValidateRemoteObservation(e.RemoteObservation) != nil {
		return ErrInvalid
	}
	return nil
}

func (e *evidence) child(m map[string]json.RawMessage, key, path string) map[string]json.RawMessage {
	e.field(m, key, path, "object", "", "source object presence")
	raw := m[key]
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	child, err := object(raw)
	if err != nil {
		e.err = ErrInvalid
	}
	return child
}

func (e *evidence) rows(m map[string]json.RawMessage, key, path string) []map[string]json.RawMessage {
	e.field(m, key, path, "collection", "entries", "source collection presence and count")
	raw := m[key]
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var rows []json.RawMessage
	if json.Unmarshal(raw, &rows) != nil || len(rows) > 100 {
		e.err = ErrInvalid
		return nil
	}
	result := make([]map[string]json.RawMessage, 0, len(rows))
	for _, raw := range rows {
		row, err := object(raw)
		if err != nil {
			e.err = ErrInvalid
			return nil
		}
		result = append(result, row)
	}
	return result
}

func normalizeProduct(p *Product, source string, at time.Time) error {
	m := p.fields
	if p.ID != "" && p.ProductID != "" && p.ID != p.ProductID {
		return ErrIdentity
	}
	e := newEvidence(source, at)
	for _, key := range []string{"product_id", "id"} {
		e.field(m, key, key, "identifier", "", "Tiki seller product identity; not seller SKU")
	}
	for _, key := range []string{"master_id", "super_id"} {
		// Tiki uses 0 as a no-parent sentinel; it is not a usable product identity.
		v := e.field(m, key, key, "integer", "", "Tiki grouping reference; zero means no parent")
		if v != nil && strings.HasPrefix(*v, "-") {
			e.err = ErrInvalid
		}
	}
	for _, key := range []string{"sku", "original_sku", "name", "master_sku", "super_sku", "type", "entity_type"} {
		e.field(m, key, key, "string", "", "remote catalogue metadata; never overwrites Core")
	}
	e.field(m, "active", "active", "integer", "", "remote 0 inactive / 1 active; missing is unknown")
	if p.Active != nil && *p.Active != 0 && *p.Active != 1 {
		e.unverified("active")
	}
	v := e.field(m, "price", "price", "decimal", "currency_unverified", "remote listing price; currency absent from documented payload")
	if v != nil && !orders.ValidateExternalAmount(*v) {
		e.err = ErrInvalid
	}
	e.unverified("price")
	e.field(m, "currency", "currency", "string", "", "source currency, if supplied; never inferred from locale")
	e.field(m, "version", "version", "integer", "revision", "remote catalog revision; not a Core inventory version")
	for _, key := range []string{"created_at", "updated_at"} {
		e.field(m, key, key, "string", "", "catalogue timestamp; timezone not independently specified")
		e.unverified(key)
	}
	e.field(m, "thumbnail", "thumbnail", "url", "", "remote image reference; not fetched or Core media")
	for i, row := range e.rows(m, "images", "images") {
		path := "images." + strconv.Itoa(i) + "."
		e.field(row, "id", path+"id", "identifier", "", "remote image identity")
		e.field(row, "url", path+"url", "url", "", "remote image reference; not fetched")
		e.field(row, "position", path+"position", "integer", "index", "source image position")
	}
	inventory := e.child(m, "inventory", "inventory")
	for _, key := range []string{"inventory_type", "fulfillment_type"} {
		e.field(inventory, key, "inventory."+key, "enum", "", "raw remote operation model; no inferred Core policy")
		e.unverified("inventory." + key)
	}
	seen := map[string]bool{}
	for i, row := range e.rows(inventory, "warehouse_stocks", "inventory.warehouse_stocks") {
		path := "inventory.warehouse_stocks." + strconv.Itoa(i) + "."
		id := e.field(row, "warehouse_id", path+"warehouse_id", "identifier", "", "remote warehouse; no Core warehouse mapping")
		if id == nil || seen[*id] {
			e.err = ErrInvalid
		} else {
			seen[*id] = true
		}
		for _, key := range []string{"quantity", "quantity_available", "quantity_reserved", "quantity_sellable"} {
			e.field(row, key, path+key, "integer", "units", "remote "+key+" observation; neither Core on_hand nor ATS")
			e.unverified(path + key)
		}
	}
	if err := e.finish(); err != nil {
		return err
	}
	p.Observation = &e.RemoteObservation
	p.fields = nil
	// Keep only the documented inventory projection in persisted mapping metadata.
	if len(p.Inventory) > 0 && string(p.Inventory) != "null" {
		var safe inventoryObservation
		if json.Unmarshal(p.Inventory, &safe) != nil {
			return ErrInvalid
		}
		var err error
		p.Inventory, err = json.Marshal(safe)
		return err
	}
	return nil
}

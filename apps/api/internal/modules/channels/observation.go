package channels

import (
	"errors"
	"regexp"
	"time"
)

var observationInteger = regexp.MustCompile(`^-?(?:0|[1-9][0-9]{0,31})$`)
var observationDecimal = regexp.MustCompile(`^-?(?:0|[1-9][0-9]{0,15})(?:\.[0-9]{1,4})?$`)

// RemoteObservation is evidence, not a command or a Core catalogue/stock snapshot.
// Paths name allowlisted source fields (including array indices); raw payloads are not retained.
type RemoteObservation struct {
	Source       string                 `json:"source"`
	ObservedAt   time.Time              `json:"observed_at"`
	Verification string                 `json:"verification"`
	Fields       map[string]RemoteField `json:"fields"`
}

type RemoteField struct {
	State        string  `json:"state"` // missing, null, or value; empty/false/zero are values.
	Kind         string  `json:"kind"`
	Value        *string `json:"value,omitempty"` // Exact text, never a floating-point intermediary.
	Unit         string  `json:"unit,omitempty"`
	Semantics    string  `json:"semantics"`
	Verification string  `json:"verification"`
}

func ValidateRemoteObservation(o RemoteObservation) error {
	invalid := errors.New("invalid remote observation")
	if o.Source == "" || len(o.Source) > 128 || o.ObservedAt.IsZero() ||
		o.ObservedAt.After(time.Now().Add(24*time.Hour)) || o.Verification != "contract_only" ||
		len(o.Fields) == 0 || len(o.Fields) > 4096 {
		return invalid
	}
	for path, f := range o.Fields {
		if path == "" || len(path) > 200 || f.Semantics == "" || len(f.Semantics) > 200 ||
			(f.Verification != "documented" && f.Verification != "unverified") ||
			(f.State != "missing" && f.State != "null" && f.State != "value") ||
			(f.State == "value") != (f.Value != nil) || f.Value != nil && len(*f.Value) > 2048 {
			return invalid
		}
		switch f.Kind {
		case "string", "identifier", "decimal", "integer", "boolean", "timestamp", "url", "enum", "collection", "object":
		default:
			return invalid
		}
		if f.Value == nil {
			continue
		}
		value := *f.Value
		switch f.Kind {
		case "integer", "collection":
			if !observationInteger.MatchString(value) || f.Kind == "collection" && value[0] == '-' {
				return invalid
			}
		case "decimal":
			if !observationDecimal.MatchString(value) {
				return invalid
			}
		case "boolean":
			if value != "true" && value != "false" {
				return invalid
			}
		case "timestamp":
			if _, err := time.Parse(time.RFC3339, value); err != nil {
				return invalid
			}
		case "object":
			if value != "present" {
				return invalid
			}
		case "identifier":
			if value == "" || len(value) > 128 {
				return invalid
			}
		}
	}
	return nil
}

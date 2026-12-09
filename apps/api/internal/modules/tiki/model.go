// Package tiki implements the Tiki in-house app boundary. Core remains the only inventory ledger.
package tiki

import (
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/channels"
)

var (
	ErrNotConnected = errors.New("TIKI_NOT_CONNECTED")
	ErrPermission   = errors.New("TIKI_PERMISSION_DENIED")
	ErrIdentity     = errors.New("TIKI_SELLER_IDENTITY_MISMATCH")
	ErrTenant       = errors.New("TIKI_SINGLE_SHOP_REQUIRED")
	ErrInvalid      = errors.New("TIKI_INVALID_RESPONSE")
	ErrConflict     = errors.New("TIKI_MAPPING_CONFLICT")
	uuidPattern     = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	numericID       = regexp.MustCompile(`^[1-9][0-9]{0,31}$`)
)

// IDs stay strings internally to avoid float precision loss in browsers.
type RemoteID string

func (id *RemoteID) UnmarshalJSON(raw []byte) error {
	var s string
	if len(raw) > 0 && raw[0] == '"' {
		if json.Unmarshal(raw, &s) != nil {
			return ErrInvalid
		}
	} else {
		s = string(raw)
	}
	if !numericID.MatchString(s) {
		return ErrInvalid
	}
	*id = RemoteID(s)
	return nil
}

type Seller struct {
	ID              RemoteID                    `json:"id"`
	SID             string                      `json:"sid"`
	Name            string                      `json:"name"`
	Active          *int                        `json:"active"`
	OperationModels []string                    `json:"operation_models"`
	Observation     *channels.RemoteObservation `json:"observation,omitempty"`
}

func (s *Seller) UnmarshalJSON(raw []byte) error {
	if len(raw) > maxProductPayload {
		return ErrInvalid
	}
	type seller Seller
	var value seller
	m, err := object(raw)
	if err != nil || json.Unmarshal(raw, &value) != nil {
		return ErrInvalid
	}
	e := newEvidence("tiki:seller:v2", time.Now())
	e.field(m, "id", "id", "identifier", "", "connected remote seller identity")
	for _, key := range []string{"sid", "name"} {
		e.field(m, key, key, "string", "", "remote seller metadata")
	}
	e.field(m, "active", "active", "integer", "", "remote 0 inactive / 1 active; identity validation requires 1")
	e.field(m, "operation_models", "operation_models", "collection", "entries", "remote operation models; not capability grants")
	for i, model := range value.OperationModels {
		if len(model) > 64 {
			return ErrInvalid
		}
		// Unknown models are retained, not promoted to a write capability.
		rawModel, _ := json.Marshal(model)
		path := "operation_models." + strconv.Itoa(i)
		e.field(map[string]json.RawMessage{"model": rawModel}, "model", path, "enum", "", "remote operation model; not a capability grant")
		e.unverified(path)
	}
	if e.finish() != nil {
		return ErrInvalid
	}
	*s = Seller(value)
	s.Observation = &e.RemoteObservation
	return nil
}

func (s Seller) validate(expected string) error {
	if string(s.ID) != expected || s.Active == nil || *s.Active != 1 || s.Name == "" {
		return ErrIdentity
	}
	return nil
}

type Connection struct {
	ChannelID              string     `json:"channel_id"`
	SellerID               string     `json:"seller_id"`
	SID                    string     `json:"sid"`
	SellerName             string     `json:"seller_name"`
	OperationModels        []string   `json:"operation_models"`
	Status                 string     `json:"status"`
	LastVerifiedAt         *time.Time `json:"last_verified_at,omitempty"`
	ProductsReadVerifiedAt *time.Time `json:"products_read_verified_at,omitempty"`
	LastErrorCode          *string    `json:"last_error_code,omitempty"`
}

type Capability struct {
	State  string `json:"state"`
	Reason string `json:"reason,omitempty"`
}

func capabilities(c *Connection) map[string]Capability {
	read := "not_verified"
	identity := "not_verified"
	if c != nil && c.Status == "connected" {
		identity = "verified"
		if c.ProductsReadVerifiedAt != nil {
			read = "verified"
		}
	}
	return map[string]Capability{
		"seller_read":           {State: identity},
		"catalog_read":          {State: read},
		"sku_mapping":           {State: read},
		"inventory_read":        {State: "unsupported", Reason: inventoryReadBlockReason},
		"inventory_write":       {State: "unsupported", Reason: inventoryWriteBlockReason},
		"order_import":          {State: "not_verified", Reason: "ORDER_IMPORT_REQUIRES_EXPLICIT_CONFIGURATION"},
		"publication_preflight": {State: "supported", Reason: "LOCAL_CONFIGURATION_ONLY"},
		"product_write":         {State: "unsupported", Reason: channels.TikiProductWriteBlocked},
		"price_write":           {State: "unsupported", Reason: channels.TikiPriceWriteBlocked},
		"active_write":          {State: "unsupported", Reason: channels.TikiActiveWriteBlocked},
		"order_write":           {State: "unsupported", Reason: "OPERATION_MODEL_TRANSITIONS_NOT_IMPLEMENTED"},
	}
}

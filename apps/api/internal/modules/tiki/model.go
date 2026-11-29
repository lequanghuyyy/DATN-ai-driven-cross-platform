// Package tiki implements the Tiki in-house app boundary. Core remains the only inventory ledger.
package tiki

import (
	"encoding/json"
	"errors"
	"regexp"
	"time"
)

var (
	ErrNotConnected = errors.New("TIKI_NOT_CONNECTED")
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
	ID              RemoteID `json:"id"`
	SID             string   `json:"sid"`
	Name            string   `json:"name"`
	Active          *int     `json:"active"`
	OperationModels []string `json:"operation_models"`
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
		"seller_read":     {State: identity},
		"catalog_read":    {State: read},
		"sku_mapping":     {State: read},
		"inventory_read":  {State: "unsupported", Reason: "WAREHOUSE_MAPPING_NOT_IMPLEMENTED"},
		"inventory_write": {State: "unsupported", Reason: "UPDATE_SKU_VERSION_CONFLICT_AND_WAREHOUSE_SEMANTICS"},
		"order_import":    {State: "unsupported", Reason: "EVENT_QUEUE_INGESTION_NOT_IMPLEMENTED"},
		"product_write":   {State: "unsupported", Reason: "PUBLICATION_WORKFLOW_NOT_IMPLEMENTED"},
		"order_write":     {State: "unsupported", Reason: "OPERATION_MODEL_TRANSITIONS_NOT_IMPLEMENTED"},
	}
}

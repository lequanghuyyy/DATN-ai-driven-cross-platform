package tiki

import (
	"encoding/json"
	"net"
	"testing"
)

func TestTikiWarehouseQuantityBasisRefusesHoldsAndIncompleteScopes(t *testing.T) {
	for _, raw := range []string{
		`{"inventory_type":"instock","warehouse_stocks":[{"warehouse_id":42,"quantity_available":0,"quantity_sellable":0,"quantity_reserved":0}]}`,
		`{"inventory_type":"backorder","warehouse_stocks":[{"warehouse_id":42,"quantity_available":10,"quantity_sellable":9,"quantity_reserved":1}]}`,
		`{"inventory_type":"backorder","warehouse_stocks":[{"warehouse_id":42,"quantity_available":0,"quantity_sellable":0}]}`,
		`{"inventory_type":"backorder","warehouse_stocks":[{"warehouse_id":42,"quantity_available":0,"quantity_sellable":0,"quantity_reserved":0},{"warehouse_id":43,"quantity_available":0,"quantity_sellable":0,"quantity_reserved":0}]}`,
		`{"inventory_type":"backorder","warehouse_stocks":[{"warehouse_id":43,"quantity_available":0,"quantity_sellable":0,"quantity_reserved":0}]}`,
		`{"inventory_type":"backorder","warehouse_stocks":[{"warehouse_id":42,"quantity_available":-1,"quantity_sellable":-1,"quantity_reserved":0}]}`,
	} {
		if _, _, err := sellerStock(Product{Inventory: json.RawMessage(raw)}, "42"); err == nil {
			t.Fatalf("ambiguous stock accepted %s", raw)
		}
	}
}

func TestPublicationMediaNeverDialsPrivateAddresses(t *testing.T) {
	for _, raw := range []string{"127.0.0.1", "10.0.0.1", "192.168.1.1", "169.254.169.254", "::1", "fc00::1", "fe80::1", "0.0.0.0", "::ffff:127.0.0.1"} {
		if publicMediaIP(net.ParseIP(raw)) {
			t.Fatalf("private address accepted %s", raw)
		}
	}
	for _, raw := range []string{"https://user:secret@media.example.org/a.png", "https://media.example.org/a.png?token=secret", "https://localhost/a.png", "https://media.example.org:8443/a.png"} {
		if publicPublicationURL(raw) {
			t.Fatal("unsafe media URL accepted")
		}
	}
}

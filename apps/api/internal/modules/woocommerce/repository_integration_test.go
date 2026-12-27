//go:build integration

package woocommerce

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func TestRegisterWooCommerceConnectionIsIdempotentAndScoped(t *testing.T) {
	db := testdb.NewWithMigrationVersions(t, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 50)
	ctx := context.Background()
	shopID := "10000000-0000-4000-8000-0000000000f1"
	if _, err := db.Pool.Exec(ctx, `INSERT INTO shops(id,name,currency) VALUES($1::uuid,'Woo Test Shop','VND')`, shopID); err != nil {
		t.Fatal(err)
	}
	repo := NewRepository(db.Pool)
	evidence := testEvidence("http://wordpress")
	first, err := repo.Register(ctx, evidence)
	if err != nil {
		t.Fatal(err)
	}
	if first.ChannelID == "" || first.ChannelStatus != "connected" || first.ConnectionStatus != "connected" || first.Environment != "development" || !first.Capabilities.ProductsRead || !first.Capabilities.OrdersRead {
		t.Fatalf("registration did not persist live capability evidence: %+v", first)
	}
	evidence.StoreName = "Woo Dev Store Updated"
	evidence.VerifiedAt = time.Now().UTC().Add(time.Second)
	second, err := repo.Register(ctx, evidence)
	if err != nil {
		t.Fatal(err)
	}
	if second.ChannelID != first.ChannelID || second.StoreName != evidence.StoreName || second.LastVerifiedAt == nil {
		t.Fatalf("reconnect did not update the same connection: first=%+v second=%+v", first, second)
	}
	var channels, connections int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM channels WHERE shop_id=$1::uuid AND code='woocommerce'`, shopID).Scan(&channels); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM woocommerce_connections WHERE shop_id=$1::uuid`, shopID).Scan(&connections); err != nil {
		t.Fatal(err)
	}
	if channels != 1 || connections != 1 {
		t.Fatalf("duplicate registration created channels=%d connections=%d", channels, connections)
	}
	if err := repo.Disconnect(ctx); err != nil {
		t.Fatal(err)
	}
	disconnected, err := repo.Status(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if disconnected.Connected || disconnected.ChannelStatus != "disconnected" || disconnected.ConnectionStatus != "disconnected" {
		t.Fatalf("disconnect did not update channel state: %+v", disconnected)
	}
	if _, err := repo.Register(ctx, testEvidence("http://different-store")); !errors.Is(err, ErrStoreConflict) {
		t.Fatalf("second store origin error=%v, want ErrStoreConflict", err)
	}
}

func TestRegisterRequiresExactlyOneVNDCoreShop(t *testing.T) {
	db := testdb.NewWithMigrationVersions(t, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 50)
	ctx := context.Background()
	repo := NewRepository(db.Pool)
	if _, err := repo.Register(ctx, testEvidence("http://wordpress")); !errors.Is(err, ErrCoreShop) {
		t.Fatalf("empty shop set error=%v, want ErrCoreShop", err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO shops(name,currency) VALUES('First','VND'),('Second','VND')`); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Register(ctx, testEvidence("http://wordpress")); !errors.Is(err, ErrCoreShop) {
		t.Fatalf("multi-shop error=%v, want ErrCoreShop", err)
	}
}

func testEvidence(origin string) StoreEvidence {
	return StoreEvidence{
		StoreOrigin: origin, StoreName: "Woo Dev Store", HomeURL: "http://localhost:8090", SiteURL: "http://localhost:8090",
		Currency: "VND", WPVersion: "6.8", WCVersion: "10.1.0", VerifiedAt: time.Now().UTC(),
		Products: ReadEvidence{Succeeded: true, ItemsRead: 1, TotalItems: 4, TotalPages: 4},
		Orders:   ReadEvidence{Succeeded: true, ItemsRead: 1, TotalItems: 1, TotalPages: 1},
	}
}

//go:build integration

package tiki

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/png"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/testdb"
)

func TestCoreMediaSelectsValidExistingImagesWithoutChangingProduct(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	var actor, product string
	if err := db.Pool.QueryRow(ctx, `INSERT INTO users(email,password_hash,role) VALUES('media@example.invalid',repeat('x',32),'ADMIN') RETURNING id::text`).Scan(&actor); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `INSERT INTO products(name) VALUES('Core media fixture') RETURNING id::text`).Scan(&product); err != nil {
		t.Fatal(err)
	}
	payload := DeliveryPayload{Spec: &PublicationSpec{ImageURLs: []string{}}}
	for _, side := range []int{387, 500} {
		var body bytes.Buffer
		if err := png.Encode(&body, image.NewRGBA(image.Rect(0, 0, side, side))); err != nil {
			t.Fatal(err)
		}
		digest := sha256.Sum256(body.Bytes())
		media := PublicationMedia{SHA256: hex.EncodeToString(digest[:]), MimeType: "image/png"}
		if err := db.Pool.QueryRow(ctx, `INSERT INTO product_media(product_id,position,mime_type,byte_size,sha256,image_data,created_by) VALUES($1::uuid,$2,'image/png',$3,$4,$5,$6::uuid) RETURNING id::text`, product, side, body.Len(), media.SHA256, body.Bytes(), actor).Scan(&media.ID); err != nil {
			t.Fatal(err)
		}
		payload.Core.Media = append(payload.Core.Media, media)
	}
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	repo := NewRepository(db.Pool, config.TikiConfig{ExpectedSellerID: "5678", MediaPublicURL: "https://media.example.org", TokenEncryptionKey: make([]byte, 32)})
	prepared, err := repo.prepareCoreImages(ctx, tx, product, payload)
	if err != nil || len(prepared.Spec.ImageURLs) != 1 || len(payload.Spec.ImageURLs) != 0 {
		t.Fatalf("invalid existing image selection: %+v %v", prepared.Spec, err)
	}
	var count int
	if err = tx.QueryRow(ctx, `SELECT count(*) FROM product_media WHERE product_id=$1::uuid`, product).Scan(&count); err != nil || count != 2 {
		t.Fatal("Core images were changed", err)
	}
	payload.Core.Media = payload.Core.Media[:1]
	if _, err = repo.prepareCoreImages(ctx, tx, product, payload); err == nil {
		t.Fatal("all-invalid images accepted")
	}
}

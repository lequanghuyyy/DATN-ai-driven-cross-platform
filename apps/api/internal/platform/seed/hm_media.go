package seed

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"image/jpeg"
	"os"
	"path/filepath"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// A colour scope can serve all future sizes. Never copy a sibling colour's image.
func ImportHMMedia(ctx context.Context, pool *pgxpool.Pool, dir, admin string) (added, missing int, err error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback(context.Background())
	rows, err := tx.Query(ctx, `SELECT h.article_id,h.product_id::text,v.color,h.image_expected
        FROM hm_catalog_items h JOIN product_variants v ON v.id=h.variant_id ORDER BY h.article_id FOR UPDATE OF h`)
	if err != nil {
		return 0, 0, err
	}
	type imageRef struct {
		Article, Product, Color string
		Expected                bool
	}
	refs, err := pgx.CollectRows(rows, pgx.RowToStructByPos[imageRef])
	if err != nil {
		return 0, 0, err
	}
	for _, ref := range refs {
		data, err := os.ReadFile(filepath.Join(dir, ref.Article+".jpg"))
		if !ref.Expected || errors.Is(err, os.ErrNotExist) {
			missing++
			continue
		}
		if err != nil {
			return 0, 0, err
		}
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
		if err != nil || len(data) > 5<<20 || int64(cfg.Width)*int64(cfg.Height) > 20_000_000 {
			return 0, 0, fmt.Errorf("invalid JPEG for article %s", ref.Article)
		}
		if _, err = jpeg.Decode(bytes.NewReader(data)); err != nil {
			return 0, 0, err
		}
		tag, err := tx.Exec(ctx, `INSERT INTO product_media(product_id,color_code,position,is_primary,mime_type,byte_size,sha256,image_data,created_by)
          SELECT $1::uuid,$2::varchar,0,true,'image/jpeg',$3,$4,$5,$6::uuid
          WHERE NOT EXISTS(SELECT FROM product_media WHERE product_id=$1::uuid AND color_code=$2::varchar)`,
			ref.Product, ref.Color, len(data), fmt.Sprintf("%x", sha256.Sum256(data)), data, admin)
		if err != nil {
			return 0, 0, err
		}
		added += int(tag.RowsAffected())
	}
	if _, err = tx.Exec(ctx, `UPDATE product_variants v SET awaiting_image=true FROM hm_catalog_items h WHERE h.variant_id=v.id
       AND NOT EXISTS(SELECT FROM product_media m WHERE m.product_id=h.product_id AND (m.color_code=v.color OR m.variant_id=v.id))
       AND NOT v.awaiting_image`); err != nil {
		return 0, 0, err
	}
	return added, missing, tx.Commit(ctx)
}

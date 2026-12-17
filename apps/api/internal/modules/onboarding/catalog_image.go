package onboarding

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/modules/auth"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/safeimage"
)

// Use only the approved metadata source, never an address supplied by a client.
func productImageURLs(receipt CatalogReceipt, product string) []string {
	var urls []string
	seen := map[string]bool{}
	if !receipt.CatalogOnly {
		return nil
	}
	for _, change := range receipt.Changes {
		if change.ProductID != product || change.Blocked || change.Create == nil {
			continue
		}
		for _, url := range change.SourceImageURLs {
			if url != "" && !seen[url] {
				seen[url] = true
				urls = append(urls, url)
			}
		}
	}
	return urls
}

func (s *CatalogService) CatalogImage(ctx context.Context, actor, session, shop, preview, product string, index int) (safeimage.Result, int, error) {
	var empty safeimage.Result
	if !sessionUUID.MatchString(preview) || !sessionUUID.MatchString(product) || index < 0 {
		return empty, 0, ErrSessionInvalid
	}
	if !sessionUUID.MatchString(session) {
		return empty, 0, ErrSessionInvalid
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return empty, 0, err
	}
	defer rollbackSession(tx)
	if err = authorizeSession(ctx, tx, actor, shop, true); err != nil {
		return empty, 0, err
	}
	var data []byte
	err = tx.QueryRow(ctx, `SELECT p.result FROM onboarding_catalog_previews p JOIN onboarding_sessions s ON s.id=p.session_id
		WHERE p.id=$1::uuid AND p.session_id=$2::uuid AND s.shop_id=$3::uuid AND p.committed_at IS NOT NULL AND p.result IS NOT NULL`, preview, session, shop).Scan(&data)
	if errors.Is(err, pgx.ErrNoRows) {
		return empty, 0, ErrSessionNotFound
	}
	if err != nil {
		return empty, 0, err
	}
	var receipt CatalogReceipt
	if json.Unmarshal(data, &receipt) != nil || receipt.PreviewID != preview {
		return empty, 0, ErrReviewEvidence
	}
	urls := productImageURLs(receipt, product)
	if index >= len(urls) {
		return empty, 0, ErrSessionNotFound
	}
	if err = tx.Commit(ctx); err != nil {
		return empty, 0, err
	}
	image, err := s.Images.Fetch(ctx, urls[index])
	if err != nil {
		return empty, 0, ErrSessionUnavailable
	}
	return image, len(urls), nil
}

func (h CatalogHandler) Image(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	p, ok := auth.PrincipalFromContext(r.Context())
	if !ok || p.Role != "ADMIN" {
		sessionHTTPError(w, ErrSessionForbidden)
		return
	}
	reader, ok := h.Service.(interface {
		CatalogImage(context.Context, string, string, string, string, string, int) (safeimage.Result, int, error)
	})
	if !ok {
		sessionHTTPError(w, ErrSessionUnavailable)
		return
	}
	q := r.URL.Query()
	index, err := strconv.Atoi(q.Get("index"))
	if err != nil || index < 0 {
		sessionHTTPError(w, ErrSessionInvalid)
		return
	}
	image, total, err := reader.CatalogImage(r.Context(), p.ID, chi.URLParam(r, "sessionID"), q.Get("shop_id"), q.Get("preview_id"), q.Get("product_id"), index)
	if err != nil {
		catalogHTTPError(w, err)
		return
	}
	w.Header().Set("Content-Type", image.MIME)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Image-Count", strconv.Itoa(total))
	_, _ = w.Write(image.Data)
}

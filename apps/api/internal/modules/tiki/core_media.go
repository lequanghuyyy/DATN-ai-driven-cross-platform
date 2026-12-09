package tiki

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
)

const coreMediaTTL = 48 * time.Hour

func UsableCoreImage(mime string, body []byte) bool {
	_, _, err := coreImageSize(mime, body)
	return err == nil
}

func CheckCoreMediaGateway(ctx context.Context, raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u == nil {
		return ErrInvalid
	}
	u.Path = ""
	u.RawPath = ""
	if !publicPublicationURL(u.String()) {
		return ErrInvalid
	}
	lookup, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupIPAddr(lookup, u.Hostname())
	if err != nil || len(ips) == 0 {
		return ErrInvalid
	}
	for _, ip := range ips {
		if !publicMediaIP(ip.IP) {
			return ErrInvalid
		}
	}
	return nil
}

func mediaSignature(cfg config.TikiConfig, product, media, digest, expires string) []byte {
	mac := hmac.New(sha256.New, cfg.TokenEncryptionKey)
	mac.Write([]byte("tiki-product-media:v1:" + cfg.ExpectedSellerID + ":" + product + ":" + media + ":" + digest + ":" + expires))
	return mac.Sum(nil)
}

func signedCoreImageURL(cfg config.TikiConfig, product string, media PublicationMedia, expires time.Time) (string, error) {
	u, err := url.Parse(cfg.MediaPublicURL)
	if err != nil || u == nil || len(cfg.TokenEncryptionKey) != 32 || !uuidPattern.MatchString(product) || !uuidPattern.MatchString(media.ID) || len(media.SHA256) != 64 {
		return "", fmt.Errorf("TIKI_CORE_MEDIA_GATEWAY_REQUIRED")
	}
	u.Path = ""
	u.RawPath = ""
	if !publicPublicationURL(u.String()) {
		return "", fmt.Errorf("TIKI_CORE_MEDIA_GATEWAY_REQUIRED")
	}
	ext := ".jpg"
	if media.MimeType == "image/png" {
		ext = ".png"
	} else if media.MimeType != "image/jpeg" {
		return "", ErrInvalid
	}
	exp := strconv.FormatInt(expires.Unix(), 10)
	u.Path = "/api/v1/integrations/tiki/product-media/" + product + "/" + media.ID + "/" + exp + "/" + hex.EncodeToString(mediaSignature(cfg, product, media.ID, media.SHA256, exp)) + ext
	return u.String(), nil
}

// Core bytes remain private. Only reviewed image identities receive short-lived read capabilities at send time.
func (r *Repository) prepareCoreImages(ctx context.Context, tx pgx.Tx, product string, payload DeliveryPayload) (DeliveryPayload, error) {
	if payload.Spec == nil || len(payload.Spec.ImageURLs) > 0 || len(payload.Core.Media) == 0 {
		return payload, nil
	}
	if len(payload.Core.Media) > 12 {
		return payload, ErrInvalid
	}
	spec := *payload.Spec
	spec.ImageURLs = []string{}
	byColor := map[string][]string{}
	common := []string{}
	for _, media := range payload.Core.Media {
		var digest, mime string
		var body []byte
		if err := tx.QueryRow(ctx, `SELECT sha256,mime_type,image_data FROM product_media WHERE product_id=$1::uuid AND id=$2::uuid`, product, media.ID).Scan(&digest, &mime, &body); err != nil {
			return payload, err
		}
		if digest != media.SHA256 || mime != media.MimeType {
			return payload, fmt.Errorf("TIKI_CORE_MEDIA_CHANGED")
		}
		// The capability route resizes small images before Tiki or worker validation downloads them.
		if !UsableCoreImage(mime, body) {
			continue
		}
		u, err := signedCoreImageURL(r.cfg, product, media, time.Now().UTC().Add(coreMediaTTL))
		if err != nil {
			return payload, err
		}
		spec.ImageURLs = append(spec.ImageURLs, u)
		if media.ColorCode != "" {
			byColor[media.ColorCode] = append(byColor[media.ColorCode], u)
		} else if media.VariantID == "" {
			common = append(common, u)
		}
	}
	if len(spec.ImageURLs) == 0 {
		return payload, fmt.Errorf("TIKI_MEDIA_IMAGE_INVALID")
	}
	for index, variant := range payload.Core.Variants {
		urls := byColor[variant.Color]
		if len(urls) == 0 {
			urls = common
		}
		if len(urls) == 0 && len(byColor) == 0 {
			urls = spec.ImageURLs
		}
		if len(urls) == 0 {
			return payload, fmt.Errorf("TIKI_VARIANT_MEDIA_REQUIRED")
		}
		payload.Core.Variants[index].ImageURLs = urls
	}
	payload.Spec = &spec
	return payload, nil
}

func (h Handler) CoreProductMedia(w http.ResponseWriter, req *http.Request) {
	notFound := func() { http.NotFound(w, req) }
	if h.Repo == nil || h.Repo.pool == nil || !h.Config.Enabled || len(h.Config.TokenEncryptionKey) != 32 {
		notFound()
		return
	}
	product, media, exp, signed := chi.URLParam(req, "productId"), chi.URLParam(req, "mediaId"), chi.URLParam(req, "expires"), chi.URLParam(req, "signature")
	ext := ".jpg"
	if strings.HasSuffix(signed, ".png") {
		ext = ".png"
	}
	signature, err := hex.DecodeString(strings.TrimSuffix(signed, ext))
	expires, parseErr := strconv.ParseInt(exp, 10, 64)
	now := time.Now().UTC()
	if err != nil || parseErr != nil || len(signature) != 32 || !uuidPattern.MatchString(product) || !uuidPattern.MatchString(media) || expires < now.Unix() || expires > now.Add(coreMediaTTL+time.Minute).Unix() {
		notFound()
		return
	}
	ctx, cancel := context.WithTimeout(req.Context(), 5*time.Second)
	defer cancel()
	var digest, mime string
	if err = h.Repo.pool.QueryRow(ctx, `SELECT sha256,mime_type FROM product_media WHERE product_id=$1::uuid AND id=$2::uuid`, product, media).Scan(&digest, &mime); err != nil {
		notFound()
		return
	}
	if !hmac.Equal(signature, mediaSignature(h.Config, product, media, digest, exp)) || mime != "image/jpeg" && mime != "image/png" || mime == "image/png" && ext != ".png" || mime == "image/jpeg" && ext != ".jpg" {
		notFound()
		return
	}
	var data []byte
	if err = h.Repo.pool.QueryRow(ctx, `SELECT image_data FROM product_media WHERE product_id=$1::uuid AND id=$2::uuid AND sha256=$3`, product, media, digest).Scan(&data); err != nil || len(data) == 0 || len(data) > 5<<20 {
		notFound()
		return
	}
	data, err = resizeCoreImage(mime, data)
	if err != nil {
		notFound()
		return
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Write(data)
}

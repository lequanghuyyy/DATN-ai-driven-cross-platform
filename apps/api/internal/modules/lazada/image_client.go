package lazada

import (
	"context"
	"encoding/xml"
	"net"
	"net/url"
	"strings"
	"time"
)

type LazadaImage struct {
	URL      string `json:"url"`
	HashCode string `json:"hash_code,omitempty"`
}

type ImageMigrationError struct {
	Field       string `json:"field,omitempty"`
	Message     string `json:"msg,omitempty"`
	OriginalURL string `json:"original_url,omitempty"`
}

type ImageBatch struct {
	Images []LazadaImage
	Errors []ImageMigrationError
}

type lazadaImageEnvelope struct {
	Data *struct {
		Image   *LazadaImage          `json:"image"`
		Images  []LazadaImage         `json:"images"`
		Errors  []ImageMigrationError `json:"errors"`
		BatchID string                `json:"batch_id"`
	} `json:"data"`
	BatchID string `json:"batch_id"`
}

func (e lazadaImageEnvelope) batchID() string {
	if value := strings.TrimSpace(e.BatchID); value != "" {
		return value
	}
	if e.Data != nil {
		return strings.TrimSpace(e.Data.BatchID)
	}
	return ""
}

type migrateImagePayload struct {
	XMLName xml.Name `xml:"Request"`
	Image   struct {
		URL string `xml:"Url"`
	} `xml:"Image"`
}

type migrateImagesPayload struct {
	XMLName xml.Name `xml:"Request"`
	Images  struct {
		URLs []string `xml:"Url"`
	} `xml:"Images"`
}

// UploadImage sends private OctoFlow bytes as a multipart file. The file is not part of the
// Lazada signature; only the ordinary request parameters are signed.
func (c *Client) UploadImage(ctx context.Context, token string, data []byte, filename, contentType string) (LazadaImage, error) {
	if len(data) == 0 || len(data) > maxLazadaImageBytes {
		return LazadaImage{}, &APIError{Code: "IMAGE_TOO_LARGE"}
	}
	if contentType != "image/jpeg" && contentType != "image/png" {
		contentType = "image/jpeg"
	}
	var envelope lazadaImageEnvelope
	if err := c.postMultipart(ctx, "/image/upload", token, nil, "image", safeImageFilename(filename), contentType, data, &envelope); err != nil {
		return LazadaImage{}, err
	}
	return uploadedImage(envelope)
}

// MigrateImage is only for images that are already public. Core media is private and must
// use UploadImage instead.
func (c *Client) MigrateImage(ctx context.Context, token, sourceURL string) (LazadaImage, error) {
	if !validPublicImageURL(sourceURL) {
		return LazadaImage{}, &APIError{Code: "IMAGE_URL_UNSUPPORTED"}
	}
	payload := migrateImagePayload{}
	payload.Image.URL = sourceURL
	encoded, err := xml.Marshal(payload)
	if err != nil {
		return LazadaImage{}, &APIError{Code: "IMAGE_PAYLOAD_INVALID"}
	}
	var envelope lazadaImageEnvelope
	if err := c.Post(ctx, "/image/migrate", token, url.Values{"payload": {xml.Header + string(encoded)}}, &envelope); err != nil {
		return LazadaImage{}, err
	}
	return uploadedImage(envelope)
}

// MigrateImages submits at most eight public URLs and waits briefly for the asynchronous
// conversion result. The caller must never pass private or authenticated URLs here.
func (c *Client) MigrateImages(ctx context.Context, token string, sourceURLs []string) (ImageBatch, error) {
	if len(sourceURLs) == 0 || len(sourceURLs) > maxLazadaImagesPerScope {
		return ImageBatch{}, &APIError{Code: "IMAGE_BATCH_INVALID"}
	}
	for _, sourceURL := range sourceURLs {
		if !validPublicImageURL(sourceURL) {
			return ImageBatch{}, &APIError{Code: "IMAGE_URL_UNSUPPORTED"}
		}
	}
	payload := migrateImagesPayload{}
	payload.Images.URLs = sourceURLs
	encoded, err := xml.Marshal(payload)
	if err != nil {
		return ImageBatch{}, &APIError{Code: "IMAGE_PAYLOAD_INVALID"}
	}
	var envelope lazadaImageEnvelope
	if err := c.Post(ctx, "/images/migrate", token, url.Values{"payload": {xml.Header + string(encoded)}}, &envelope); err != nil {
		return ImageBatch{}, err
	}
	batchID := envelope.batchID()
	if !validImageBatchID(batchID) {
		return ImageBatch{}, &APIError{Code: "INVALID_RESPONSE"}
	}
	for attempt := 0; attempt < 6; attempt++ {
		if err := waitImagePoll(ctx, c.pollDelay); err != nil {
			return ImageBatch{}, err
		}
		batch, err := c.GetResponse(ctx, token, batchID)
		if err != nil {
			return ImageBatch{}, err
		}
		if len(batch.Images) > 0 || len(batch.Errors) > 0 {
			return batch, nil
		}
	}
	return ImageBatch{}, &APIError{Code: "IMAGE_MIGRATION_PENDING", Retryable: true}
}

func (c *Client) GetResponse(ctx context.Context, token, batchID string) (ImageBatch, error) {
	if !validImageBatchID(batchID) {
		return ImageBatch{}, &APIError{Code: "IMAGE_BATCH_INVALID"}
	}
	var envelope lazadaImageEnvelope
	if err := c.Get(ctx, "/image/response/get", token, url.Values{"batch_id": {batchID}}, &envelope); err != nil {
		return ImageBatch{}, err
	}
	if envelope.Data == nil {
		return ImageBatch{}, &APIError{Code: "INVALID_RESPONSE"}
	}
	batch := ImageBatch{Images: []LazadaImage{}, Errors: envelope.Data.Errors}
	for _, image := range envelope.Data.Images {
		normalized, err := normalizeLazadaImageURL(image.URL)
		if err != nil {
			return ImageBatch{}, &APIError{Code: "IMAGE_URL_UNTRUSTED"}
		}
		batch.Images = append(batch.Images, LazadaImage{URL: normalized, HashCode: image.HashCode})
	}
	return batch, nil
}

func uploadedImage(envelope lazadaImageEnvelope) (LazadaImage, error) {
	if envelope.Data == nil || envelope.Data.Image == nil {
		return LazadaImage{}, &APIError{Code: "INVALID_RESPONSE"}
	}
	normalized, err := normalizeLazadaImageURL(envelope.Data.Image.URL)
	if err != nil {
		return LazadaImage{}, &APIError{Code: "IMAGE_URL_UNTRUSTED"}
	}
	return LazadaImage{URL: normalized, HashCode: envelope.Data.Image.HashCode}, nil
}

func safeImageFilename(name string) string {
	if name == "" || len(name) > 100 || strings.ContainsAny(name, "\r\n\"\\/") {
		return "lazada-image.jpg"
	}
	return name
}

func validImageBatchID(batchID string) bool {
	if batchID == "" || len(batchID) > 128 {
		return false
	}
	return strings.IndexFunc(batchID, func(r rune) bool {
		return !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '-')
	}) < 0
}

func waitImagePoll(ctx context.Context, delay time.Duration) error {
	if delay <= 0 {
		return nil
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// normalizeLazadaImageURL accepts only public HTTPS URLs served by Lazada's image CDN.
// Query strings and fragments are rejected so signed or tracking URLs never enter mappings.
func normalizeLazadaImageURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return "", &APIError{Code: "IMAGE_URL_UNTRUSTED"}
	}
	if port := u.Port(); port != "" && port != "443" {
		return "", &APIError{Code: "IMAGE_URL_UNTRUSTED"}
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "slatic.net" || strings.HasSuffix(host, ".slatic.net") || host == "laz-img-cdn.alicdn.com" {
		return u.String(), nil
	}
	return "", &APIError{Code: "IMAGE_URL_UNTRUSTED"}
}

// validPublicImageURL is used only by the migration adapter. It blocks local, private and
// metadata endpoints so a private Core or internal URL can never be handed to Lazada.
func validPublicImageURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Fragment != "" || u.Opaque != "" || u.Path == "" {
		return false
	}
	if port := u.Port(); port != "" && port != "443" {
		return false
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") ||
		host == "metadata.google.internal" || host == "metadata.azure.internal" ||
		strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") || strings.HasSuffix(host, ".localdomain") {
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsGlobalUnicast() && !ip.IsPrivate() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() && !ip.IsLinkLocalMulticast() && !ip.IsUnspecified()
	}
	return true
}

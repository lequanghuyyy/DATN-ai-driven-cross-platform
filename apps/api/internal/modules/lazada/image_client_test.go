package lazada

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
)

func testImageClient(server *httptest.Server) *Client {
	client := NewClient(config.LazadaConfig{AppKey: "key", AppSecret: "secret"})
	client.http = server.Client()
	client.apiBase = server.URL
	client.pollDelay = 0
	return client
}

func TestUploadImageSendsPrivateBytesAsMultipart(t *testing.T) {
	data := []byte("private-image-bytes")
	var received []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/image/upload" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("multipart parse failed: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if r.FormValue("app_key") != "key" || r.FormValue("access_token") != "token" || r.FormValue("sign") == "" || r.FormValue("sign_method") != "sha256" {
			t.Errorf("signed fields missing: %+v", r.Form)
		}
		file, header, err := r.FormFile("image")
		if err != nil {
			t.Errorf("image part missing: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		defer file.Close()
		received, _ = io.ReadAll(file)
		if header.Filename != "media.jpg" || header.Header.Get("Content-Type") != "image/jpeg" {
			t.Errorf("unexpected file metadata: %s %s", header.Filename, header.Header.Get("Content-Type"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":"0","data":{"image":{"url":"https://my.slatic.net/p/uploaded.jpg","hash_code":"hash-1"}}}`))
	}))
	defer server.Close()
	client := testImageClient(server)
	image, err := client.UploadImage(context.Background(), "token", data, "media.jpg", "image/jpeg")
	if err != nil {
		t.Fatal(err)
	}
	if image.URL != "https://my.slatic.net/p/uploaded.jpg" || image.HashCode != "hash-1" {
		t.Fatalf("unexpected upload result: %+v", image)
	}
	if !bytes.Equal(received, data) {
		t.Fatalf("uploaded bytes differ: %q", received)
	}
}

func TestUploadImageRejectsOversizedBytesBeforeNetwork(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("network must not be called for oversized image")
	}))
	defer server.Close()
	client := testImageClient(server)
	_, err := client.UploadImage(context.Background(), "token", make([]byte, maxLazadaImageBytes+1), "large.jpg", "image/jpeg")
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Code != "IMAGE_TOO_LARGE" {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestMigrateImageSignsXMLPayload(t *testing.T) {
	var payload string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/image/migrate" || r.Method != http.MethodPost {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		payload = r.FormValue("payload")
		if r.FormValue("sign") == "" {
			t.Error("payload request must be signed")
		}
		_, _ = w.Write([]byte(`{"code":"0","data":{"image":{"url":"https://my.slatic.net/p/migrated.jpg","hash_code":"hash-2"}}}`))
	}))
	defer server.Close()
	client := testImageClient(server)
	image, err := client.MigrateImage(context.Background(), "token", "https://cdn.example.com/public.jpg")
	if err != nil {
		t.Fatal(err)
	}
	if image.HashCode != "hash-2" {
		t.Fatalf("unexpected migration result: %+v", image)
	}
	if !strings.Contains(payload, "<Request>") || !strings.Contains(payload, "<Url>https://cdn.example.com/public.jpg</Url>") {
		t.Fatalf("unexpected XML payload: %s", payload)
	}
}

func TestMigrateImageRejectsPrivateOrLocalURLs(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("network must not be called for a private image URL")
	}))
	defer server.Close()
	client := testImageClient(server)
	for _, source := range []string{
		"http://cdn.example.com/a.jpg",
		"https://localhost/a.jpg",
		"https://127.0.0.1/a.jpg",
		"https://10.0.0.8/a.jpg",
		"https://169.254.169.254/latest/meta-data",
		"https://metadata.google.internal/a.jpg",
		"https://api.octoflow.local/api/v1/products/a/media/b/content",
	} {
		if _, err := client.MigrateImage(context.Background(), "token", source); err == nil {
			t.Errorf("private URL was accepted: %s", source)
		}
	}
}

func TestMigrateImagesPollsBatchResponse(t *testing.T) {
	polls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/images/migrate":
			_ = r.ParseForm()
			if !strings.Contains(r.FormValue("payload"), "<Images>") {
				t.Errorf("unexpected batch payload: %s", r.FormValue("payload"))
			}
			_, _ = w.Write([]byte(`{"code":"0","batch_id":"batch-1"}`))
		case "/image/response/get":
			if r.URL.Query().Get("batch_id") != "batch-1" {
				t.Errorf("unexpected batch id: %s", r.URL.Query().Get("batch_id"))
			}
			polls++
			_, _ = w.Write([]byte(`{"code":"0","data":{"images":[{"url":"https://my.slatic.net/p/batch.jpg","hash_code":"hash-3"}],"errors":[]}}`))
		default:
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
	}))
	defer server.Close()
	client := testImageClient(server)
	batch, err := client.MigrateImages(context.Background(), "token", []string{"https://cdn.example.com/a.jpg", "https://cdn.example.com/b.jpg"})
	if err != nil {
		t.Fatal(err)
	}
	if polls != 1 || len(batch.Images) != 1 || batch.Images[0].HashCode != "hash-3" {
		t.Fatalf("unexpected batch: %+v polls=%d", batch, polls)
	}
}

func TestMigrateImagesRejectsInvalidBatch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("network must not be called for an invalid batch")
	}))
	defer server.Close()
	client := testImageClient(server)
	if _, err := client.MigrateImages(context.Background(), "token", nil); err == nil {
		t.Fatal("empty batch was accepted")
	}
	urls := make([]string, maxLazadaImagesPerScope+1)
	for i := range urls {
		urls[i] = "https://cdn.example.com/a.jpg"
	}
	if _, err := client.MigrateImages(context.Background(), "token", urls); err == nil {
		t.Fatal("oversized batch was accepted")
	}
	if _, err := client.MigrateImages(context.Background(), "token", []string{"https://127.0.0.1/a.jpg"}); err == nil {
		t.Fatal("private batch URL was accepted")
	}
}

func TestGetResponseRejectsUntrustedImageURL(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/image/response/get" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"code":"0","data":{"images":[{"url":"https://evil.example/p/a.jpg"}],"errors":[]}}`))
	}))
	defer server.Close()
	client := testImageClient(server)
	if _, err := client.GetResponse(context.Background(), "token", "batch-1"); err == nil {
		t.Fatal("untrusted image URL was accepted")
	}
}

func TestImageURLValidation(t *testing.T) {
	valid := []string{"https://my.slatic.net/p/a.jpg", "https://laz-img-cdn.alicdn.com/images/a.jpg", "https://slatic.net/a.jpg"}
	for _, value := range valid {
		if got, err := normalizeLazadaImageURL(value); err != nil || got != value {
			t.Errorf("valid URL %q rejected: %v", value, err)
		}
	}
	invalid := []string{
		"http://my.slatic.net/p/a.jpg",
		"https://user@my.slatic.net/p/a.jpg",
		"https://my.slatic.net/p/a.jpg?token=secret",
		"https://my.slatic.net/p/a.jpg#fragment",
		"https://slatic.net.evil.example/p/a.jpg",
		"https://my.slatic.net:8443/p/a.jpg",
	}
	for _, value := range invalid {
		if _, err := normalizeLazadaImageURL(value); err == nil {
			t.Errorf("unsafe URL %q accepted", value)
		}
	}
}

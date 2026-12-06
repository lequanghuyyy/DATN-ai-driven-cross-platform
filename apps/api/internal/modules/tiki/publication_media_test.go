package tiki

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"io"
	"net/http"
	"testing"
)

func TestPublicationProductMediaRequires500PixelsOnBothSides(t *testing.T) {
	for _, tt := range []struct {
		name          string
		width, height int
		document      bool
		valid         bool
	}{
		{"rejected_live_image", 387, 516, false, false},
		{"narrow", 499, 500, false, false},
		{"short", 500, 499, false, false},
		{"minimum", 500, 500, false, true},
		{"document_unchanged", 300, 300, true, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var body bytes.Buffer
			if err := png.Encode(&body, image.NewRGBA(image.Rect(0, 0, tt.width, tt.height))); err != nil {
				t.Fatal(err)
			}
			c := fixtureClient(func(*http.Request) (*http.Response, error) {
				t.Fatal("media must not use the authenticated API transport")
				return nil, nil
			})
			c.mediaHTTP = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				if req.Method != http.MethodGet || req.Header.Get("Authorization") != "" {
					t.Fatal("media request must be an unauthenticated GET")
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(body.Bytes()))}, nil
			})}
			err := c.validateMedia(context.Background(), "https://media.example.org/image.png", tt.document)
			if (err == nil) != tt.valid {
				t.Fatalf("%dx%d: got %v, valid=%v", tt.width, tt.height, err, tt.valid)
			}
		})
	}
}

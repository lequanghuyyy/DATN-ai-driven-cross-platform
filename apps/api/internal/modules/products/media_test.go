package products

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

func sampleProductPNG(t *testing.T, c color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	for y := 0; y < 2; y++ {
		for x := 0; x < 2; x++ {
			img.SetNRGBA(x, y, c)
		}
	}
	var data bytes.Buffer
	if err := png.Encode(&data, img); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

func TestValidateProductImageAcceptsJPEGAndPNG(t *testing.T) {
	pngBytes := sampleProductPNG(t, color.NRGBA{R: 200, A: 255})
	if mimeType, digest, err := ValidateProductImage("image/png", pngBytes); err != nil || mimeType != "image/png" || len(digest) != 64 {
		t.Fatalf("PNG validation = (%q,%q,%v)", mimeType, digest, err)
	}
	var jpegBytes bytes.Buffer
	if err := jpeg.Encode(&jpegBytes, image.NewRGBA(image.Rect(0, 0, 2, 2)), nil); err != nil {
		t.Fatal(err)
	}
	if mimeType, _, err := ValidateProductImage("image/jpeg", jpegBytes.Bytes()); err != nil || mimeType != "image/jpeg" {
		t.Fatalf("JPEG validation = (%q,%v)", mimeType, err)
	}
}

func TestValidateProductImageRejectsMIMEConfusionMalformedAndOversizedData(t *testing.T) {
	valid := sampleProductPNG(t, color.NRGBA{G: 180, A: 255})
	for name, declared := range map[string]struct {
		declared string
		body     []byte
	}{
		"mismatched type":  {"image/jpeg", valid},
		"malformed bytes":  {"image/png", []byte("<svg><script>alert(1)</script></svg>")},
		"unsupported type": {"image/svg+xml", valid},
		"too large":        {"image/png", make([]byte, MaxProductImageBytes+1)},
	} {
		t.Run(name, func(t *testing.T) {
			if _, _, err := ValidateProductImage(declared.declared, declared.body); err != ErrMediaInvalid {
				t.Fatalf("validation error = %v, want ErrMediaInvalid", err)
			}
		})
	}
}

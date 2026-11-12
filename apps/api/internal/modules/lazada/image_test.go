package lazada

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math/rand"
	"testing"
	"time"
)

func solidImage(t *testing.T, width, height int) image.Image {
	t.Helper()
	source := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			source.SetRGBA(x, y, color.RGBA{R: 30, G: 120, B: 200, A: 255})
		}
	}
	return source
}

func noisyPNG(t *testing.T, width, height int) []byte {
	t.Helper()
	source := image.NewRGBA(image.Rect(0, 0, width, height))
	random := rand.New(rand.NewSource(42))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			source.SetRGBA(x, y, color.RGBA{R: uint8(random.Intn(256)), G: uint8(random.Intn(256)), B: uint8(random.Intn(256)), A: 255})
		}
	}
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, source); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func encodedJPEG(t *testing.T, width, height int) []byte {
	t.Helper()
	var buffer bytes.Buffer
	if err := jpeg.Encode(&buffer, solidImage(t, width, height), &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func TestNormalizeLazadaImage(t *testing.T) {
	original := encodedJPEG(t, 400, 400)
	normalized, err := normalizeLazadaImage(original)
	if err != nil {
		t.Fatal(err)
	}
	if normalized.MimeType != "image/jpeg" || normalized.Width != 400 || normalized.Height != 400 || !bytes.Equal(normalized.Data, original) {
		t.Fatalf("valid image should be reused unchanged: %+v", normalized)
	}

	if _, err := normalizeLazadaImage(encodedJPEG(t, 100, 100)); err == nil || imageErrorCode(err) != "IMAGE_TOO_SMALL" {
		t.Fatalf("small image should be rejected, got %v", err)
	}

	var unsupported bytes.Buffer
	if err := gif.Encode(&unsupported, solidImage(t, 400, 400), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := normalizeLazadaImage(unsupported.Bytes()); err == nil || imageErrorCode(err) != "IMAGE_FORMAT_UNSUPPORTED" {
		t.Fatalf("GIF should be rejected, got %v", err)
	}
}

func TestNormalizeLazadaImageCompressesOversizedBytes(t *testing.T) {
	source := noisyPNG(t, 1100, 1100)
	if len(source) > maxCoreImageDecodeSource {
		t.Fatalf("test fixture unexpectedly exceeds Core limit: %d", len(source))
	}
	normalized, err := normalizeLazadaImage(source)
	if err != nil {
		t.Fatal(err)
	}
	if len(normalized.Data) > maxLazadaImageBytes {
		t.Fatalf("normalized image is too large: %d", len(normalized.Data))
	}
	if normalized.Width < minLazadaImageSide || normalized.Height < minLazadaImageSide {
		t.Fatalf("normalized image is too small: %dx%d", normalized.Width, normalized.Height)
	}
	if normalized.MimeType != "image/jpeg" {
		t.Fatalf("oversized byte image should be compressed to JPEG, got %s", normalized.MimeType)
	}
}

func TestNormalizeLazadaImageDownscalesLongSide(t *testing.T) {
	var source bytes.Buffer
	if err := png.Encode(&source, solidImage(t, 6000, 600)); err != nil {
		t.Fatal(err)
	}
	normalized, err := normalizeLazadaImage(source.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if normalized.Width != maxLazadaImageSide || normalized.Height != 500 {
		t.Fatalf("unexpected downscale: %dx%d", normalized.Width, normalized.Height)
	}
	if len(normalized.Data) > maxLazadaImageBytes {
		t.Fatalf("downscaled image is too large: %d", len(normalized.Data))
	}
}

func TestPlanImagePreparationReusesMatchingChecksumOnly(t *testing.T) {
	now := time.Now()
	images := []ProductImage{
		{MediaID: "media-ready", Checksum: "checksum-1", MimeType: "image/jpeg"},
		{MediaID: "media-stale", Checksum: "checksum-2", MimeType: "image/jpeg"},
		{MediaID: "media-missing", Checksum: "checksum-3", MimeType: "image/jpeg"},
		{MediaID: "media-invalid", Checksum: "checksum-4", MimeType: "image/jpeg"},
		{MediaID: "media-retry", Checksum: "checksum-5", MimeType: "image/jpeg"},
		{MediaID: "media-blocked", Checksum: "checksum-6", MimeType: "image/jpeg"},
		{MediaID: "media-untrusted", Checksum: "checksum-7", MimeType: "image/jpeg"},
	}
	lastAttempt := now.Add(-2 * time.Minute)
	mappings := map[string]imageMapping{
		"media-ready":     {CoreChecksum: "checksum-1", Status: "ready", LazadaURL: "https://my.slatic.net/p/a.jpg"},
		"media-stale":     {CoreChecksum: "old-checksum", Status: "ready", LazadaURL: "https://my.slatic.net/p/a.jpg"},
		"media-invalid":   {CoreChecksum: "checksum-4", Status: "invalid", ErrorCode: "IMAGE_TOO_SMALL"},
		"media-retry":     {CoreChecksum: "checksum-5", Status: "failed", ErrorCode: "UPLOAD_THROTTLED_OR_UNAVAILABLE", AttemptCount: 1, LastAttemptAt: &lastAttempt},
		"media-blocked":   {CoreChecksum: "checksum-6", Status: "failed", ErrorCode: "UPLOAD_THROTTLED_OR_UNAVAILABLE", AttemptCount: maxImageAttempts, LastAttemptAt: &lastAttempt},
		"media-untrusted": {CoreChecksum: "checksum-7", Status: "ready", LazadaURL: "https://evil.example/p/a.jpg"},
	}
	plans := planImagePreparation(images, mappings, now)
	want := map[string]string{
		"media-ready":     imagePlanReuse,
		"media-stale":     imagePlanUpload,
		"media-missing":   imagePlanUpload,
		"media-invalid":   imagePlanBlocked,
		"media-retry":     imagePlanUpload,
		"media-blocked":   imagePlanBlocked,
		"media-untrusted": imagePlanUpload,
	}
	if len(plans) != len(want) {
		t.Fatalf("unexpected plan count: %d", len(plans))
	}
	for _, plan := range plans {
		if plan.Action != want[plan.Image.MediaID] {
			t.Errorf("%s: got %s, want %s", plan.Image.MediaID, plan.Action, want[plan.Image.MediaID])
		}
	}
}

func TestPlanImagePreparationHonoursRetryCooldown(t *testing.T) {
	now := time.Now()
	recent := now.Add(-10 * time.Second)
	images := []ProductImage{{MediaID: "media-retry", Checksum: "checksum"}}
	mappings := map[string]imageMapping{
		"media-retry": {CoreChecksum: "checksum", Status: "failed", ErrorCode: "UPLOAD_THROTTLED_OR_UNAVAILABLE", AttemptCount: 1, LastAttemptAt: &recent},
	}
	plans := planImagePreparation(images, mappings, now)
	if len(plans) != 1 || plans[0].Action != imagePlanBlocked {
		t.Fatalf("retry cooldown was ignored: %+v", plans)
	}
}

func TestAssembleImageStateMarksStaleAndMissing(t *testing.T) {
	images := []ProductImage{
		{MediaID: "product-ready", Checksum: "checksum-1", Position: 0, IsPrimary: true, MimeType: "image/jpeg", ByteSize: 1000},
		{MediaID: "variant-stale", VariantID: "variant-1", Checksum: "checksum-2", Position: 0, MimeType: "image/png", ByteSize: 1000},
		{MediaID: "product-missing", Checksum: "checksum-3", Position: 1, MimeType: "image/jpeg", ByteSize: 1000},
	}
	mappings := map[string]imageMapping{
		"product-ready": {CoreChecksum: "checksum-1", Status: "ready", LazadaURL: "https://my.slatic.net/p/a.jpg"},
		"variant-stale": {CoreChecksum: "old-checksum", Status: "ready", LazadaURL: "https://my.slatic.net/p/b.jpg"},
	}
	state := assembleImageState(preflightProductID, 3, images, mappings)
	status := map[string]string{}
	for _, item := range state.Items {
		status[item.CoreMediaID] = item.Status
	}
	if status["product-ready"] != "ready" || status["variant-stale"] != "stale" || status["product-missing"] != "missing" {
		t.Fatalf("unexpected image statuses: %+v", status)
	}
	if state.Ready || state.PrimaryReady != true {
		t.Fatalf("pending images must keep the state not ready: %+v", state)
	}
	if !hasIssue(state.Issues, "LAZADA_IMAGE_NOT_PREPARED", "images", "") || !hasIssue(state.Issues, "LAZADA_SKU_IMAGE_STALE", "images", "variant-1") {
		t.Fatalf("missing image issues: %+v", state.Issues)
	}
}

func TestEvaluateImageAssetsRequiresProductImageAndScopes(t *testing.T) {
	onlyVariant := []ImageAsset{{CoreMediaID: "variant", VariantID: "variant-1", Scope: "variant", Status: "ready"}}
	ready, accepted, _, issues := evaluateImageAssets(onlyVariant)
	if ready || accepted != 1 || !hasIssue(issues, "CORE_IMAGE_REQUIRED", "images", "") {
		t.Fatalf("variant image must not become the main image: ready=%v accepted=%d issues=%+v", ready, accepted, issues)
	}

	product := []ImageAsset{{CoreMediaID: "product", Scope: "product", IsPrimary: true, Status: "ready"}}
	ready, accepted, pending, issues := evaluateImageAssets(product)
	if !ready || accepted != 1 || pending != 0 || len(issues) != 0 {
		t.Fatalf("valid product image rejected: ready=%v accepted=%d pending=%d issues=%+v", ready, accepted, pending, issues)
	}

	tooMany := []ImageAsset{}
	for i := 0; i < maxLazadaImagesPerScope+1; i++ {
		tooMany = append(tooMany, ImageAsset{CoreMediaID: "product", Scope: "product", IsPrimary: i == 0, Status: "ready"})
	}
	ready, _, _, issues = evaluateImageAssets(tooMany)
	if ready || !hasIssue(issues, "LAZADA_IMAGE_LIMIT", "images", "") {
		t.Fatalf("image limit was not enforced: %+v", issues)
	}

	tooManyVariants := []ImageAsset{{CoreMediaID: "product", Scope: "product", IsPrimary: true, Status: "ready"}}
	for i := 0; i < maxLazadaImagesPerScope+1; i++ {
		tooManyVariants = append(tooManyVariants, ImageAsset{CoreMediaID: "variant", VariantID: "variant-1", Scope: "variant", Status: "ready"})
	}
	ready, _, _, issues = evaluateImageAssets(tooManyVariants)
	if ready || !hasIssue(issues, "LAZADA_SKU_IMAGE_LIMIT", "images", "variant-1") {
		t.Fatalf("SKU image limit was not enforced: %+v", issues)
	}

	notPrimary := []ImageAsset{{CoreMediaID: "product", Scope: "product", IsPrimary: true, Status: "missing"}, {CoreMediaID: "product-2", Scope: "product", IsPrimary: false, Status: "ready"}}
	ready, _, _, issues = evaluateImageAssets(notPrimary)
	if ready || !hasIssue(issues, "LAZADA_PRIMARY_IMAGE_NOT_READY", "images", "") {
		t.Fatalf("primary image readiness was not enforced: %+v", issues)
	}
}

type fakeImageUploader struct {
	calls  int
	result LazadaImage
	err    error
}

func (f *fakeImageUploader) UploadImage(context.Context, string, []byte, string, string) (LazadaImage, error) {
	f.calls++
	return f.result, f.err
}

func TestPrepareOneImageHandlesValidationUploadAndReuse(t *testing.T) {
	invalid := imagePreparationPlan{Image: ProductImage{MediaID: "media", Checksum: "sum", Data: []byte("not-an-image")}, Action: imagePlanUpload}
	uploader := &fakeImageUploader{}
	result := prepareOneImage(context.Background(), uploader, "token", invalid)
	if result.Status != "invalid" || result.ErrorCode != "IMAGE_FORMAT_UNSUPPORTED" || uploader.calls != 0 {
		t.Fatalf("invalid image was uploaded: %+v calls=%d", result, uploader.calls)
	}

	valid := imagePreparationPlan{Image: ProductImage{MediaID: "media", Checksum: "sum", Data: encodedJPEG(t, 400, 400)}, Action: imagePlanUpload}
	uploader = &fakeImageUploader{result: LazadaImage{URL: "https://my.slatic.net/p/a.jpg", HashCode: "hash"}}
	result = prepareOneImage(context.Background(), uploader, "token", valid)
	if result.Status != "ready" || result.URL != "https://my.slatic.net/p/a.jpg" || result.HashCode != "hash" || uploader.calls != 1 {
		t.Fatalf("upload result was not recorded: %+v calls=%d", result, uploader.calls)
	}

	uploader = &fakeImageUploader{result: LazadaImage{URL: "https://evil.example/a.jpg"}}
	result = prepareOneImage(context.Background(), uploader, "token", valid)
	if result.Status != "failed" || result.ErrorCode != "IMAGE_URL_UNTRUSTED" {
		t.Fatalf("untrusted upload URL was accepted: %+v", result)
	}

	uploader = &fakeImageUploader{err: &APIError{Code: "ApiCallLimit"}}
	result = prepareOneImage(context.Background(), uploader, "token", valid)
	if result.Status != "failed" || result.ErrorCode != "UPLOAD_ApiCallLimit" || !result.Uploaded {
		t.Fatalf("upload error was not recorded safely: %+v", result)
	}

	uploader = &fakeImageUploader{}
	reuse := imagePreparationPlan{Image: ProductImage{MediaID: "media", Checksum: "sum"}, Action: imagePlanReuse,
		Mapping: &imageMapping{LazadaURL: "https://my.slatic.net/p/a.jpg", HashCode: "hash"}}
	result = prepareOneImage(context.Background(), uploader, "token", reuse)
	if result.Status != "ready" || !result.Reused || uploader.calls != 0 {
		t.Fatalf("matching checksum was re-uploaded: %+v calls=%d", result, uploader.calls)
	}

}

func hasIssue(issues []PreflightIssue, code, field, variantID string) bool {
	for _, issue := range issues {
		if issue.Code == code && issue.Field == field && issue.VariantID == variantID {
			return true
		}
	}
	return false
}

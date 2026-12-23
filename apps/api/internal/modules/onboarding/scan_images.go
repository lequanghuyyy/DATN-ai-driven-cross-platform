package onboarding

import (
	"context"
	"errors"
	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/platform/safeimage"
)

type ControlledImages struct{ Fetcher *safeimage.Fetcher }

func (c ControlledImages) Observe(ctx context.Context, url string) ImageObservation {
	out := ImageObservation{URLHash: sessionHash(url), Status: "FALLBACK", Reason: "IMAGE_FETCH_FAILED"}
	image, e := c.Fetcher.Fetch(ctx, url)
	if e != nil {
		var f *safeimage.Error
		if errors.As(e, &f) {
			out.Reason = f.Code
		}
		return out
	}
	out.Status = "OK"
	out.Reason = ""
	out.ContentHash = image.Hash
	out.Width = image.Width
	out.Height = image.Height
	out.Bytes = len(image.Data)
	out.MIME = image.MIME
	return out
}

package tiki

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
)

func coreImageSize(mime string, data []byte) (int, int, error) {
	if len(data) == 0 || len(data) > 5<<20 {
		return 0, 0, ErrInvalid
	}
	size, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || !(mime == "image/jpeg" && format == "jpeg" || mime == "image/png" && format == "png") ||
		size.Width < 1 || size.Height < 1 || size.Width > 10000 || size.Height > 10000 {
		return 0, 0, ErrInvalid
	}
	width, height := size.Width, size.Height
	if width < 500 || height < 500 {
		if width <= height {
			width, height = 500, (height*500+width-1)/width
		} else {
			width, height = (width*500+height-1)/height, 500
		}
	}
	if width > 10000 || height > 10000 {
		return 0, 0, ErrInvalid
	}
	return width, height, nil
}

// Only the Tiki capability response changes; Core bytes and their signed digest stay intact.
func resizeCoreImage(mime string, data []byte) ([]byte, error) {
	width, height, err := coreImageSize(mime, data)
	if err != nil {
		return nil, err
	}
	size, _, _ := image.DecodeConfig(bytes.NewReader(data))
	if size.Width == width && size.Height == height {
		return data, nil
	}
	source, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, ErrInvalid
	}
	target := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		sy := math.Max(0, math.Min(float64(size.Height-1), (float64(y)+0.5)*float64(size.Height)/float64(height)-0.5))
		y0, fy := int(sy), sy-math.Floor(sy)
		y1 := min(y0+1, size.Height-1)
		for x := 0; x < width; x++ {
			sx := math.Max(0, math.Min(float64(size.Width-1), (float64(x)+0.5)*float64(size.Width)/float64(width)-0.5))
			x0, fx := int(sx), sx-math.Floor(sx)
			x1 := min(x0+1, size.Width-1)
			r0, g0, b0, a0 := source.At(x0, y0).RGBA()
			r1, g1, b1, a1 := source.At(x1, y0).RGBA()
			r2, g2, b2, a2 := source.At(x0, y1).RGBA()
			r3, g3, b3, a3 := source.At(x1, y1).RGBA()
			blend := func(a, b, c, d uint32) uint16 {
				return uint16((1-fy)*((1-fx)*float64(a)+fx*float64(b)) + fy*((1-fx)*float64(c)+fx*float64(d)))
			}
			target.Set(x, y, color.RGBA64{R: blend(r0, r1, r2, r3), G: blend(g0, g1, g2, g3), B: blend(b0, b1, b2, b3), A: blend(a0, a1, a2, a3)})
		}
	}
	var output bytes.Buffer
	if mime == "image/png" {
		err = png.Encode(&output, target)
	} else {
		err = jpeg.Encode(&output, target, &jpeg.Options{Quality: 90})
	}
	if err != nil || output.Len() > 8<<20 {
		return nil, ErrInvalid
	}
	return output.Bytes(), nil
}

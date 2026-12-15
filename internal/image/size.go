package image

import (
	"bytes"
	"errors"
	"image"
	"math"

	_ "golang.org/x/image/webp"
)

// Limit decoded work independently of the compressed upload limit. A 50 MP
// canvas needs about 200 MB for a single 8-bit RGBA buffer.
const maxPixels = 50_000_000

var ErrImageTooLarge = errors.New("image or rotated canvas exceeds 50 megapixels")

func checkSize(w, h int) error {
	if w <= 0 || h <= 0 {
		return errors.New("image has 0px dimension")
	}
	if w > maxPixels/h {
		return ErrImageTooLarge
	}
	return nil
}

// RasterSize checks the header before either backend allocates a pixel buffer.
func RasterSize(data []byte) (image.Point, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "jpeg" && format != "png" && format != "webp") {
		return image.Point{}, ErrCropUnsupportedFormat
	}
	if err := checkSize(cfg.Width, cfg.Height); err != nil {
		return image.Point{}, err
	}
	return DisplaySize(data, format, image.Pt(cfg.Width, cfg.Height)), nil
}

func rotatedSize(size image.Point, degrees float64) image.Point {
	sin, cos := math.Sincos(degrees * math.Pi / 180)
	w, h := float64(size.X), float64(size.Y)
	return image.Pt(
		int(math.Round(w*math.Abs(cos)+h*math.Abs(sin))),
		int(math.Round(w*math.Abs(sin)+h*math.Abs(cos))),
	)
}

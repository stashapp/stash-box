package image

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"math"

	"github.com/KarpelesLab/gowebp"
	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/math/f64"

	"github.com/stashapp/stash-box/internal/models"
)

var white = color.NRGBA{R: 255, G: 255, B: 255, A: 255}

// cropFallback applies the same display orientation and crop order as the libvips backend.
func cropFallback(data []byte, c models.ImageCropInput) ([]byte, error) {
	src, format, err := decodeOriented(data)
	if err != nil {
		return nil, ErrCropUnsupportedFormat
	}

	if c.Angle != 0 {
		src = rotate(src, c.Angle)
	}

	bounds := src.Bounds()
	left, top, width, height := cropPixels(c, bounds.Dx(), bounds.Dy())

	frame := image.Rect(0, 0, width, height)
	out := image.NewNRGBA(frame)
	draw.Draw(out, frame, src, bounds.Min.Add(image.Pt(left, top)), draw.Src)

	buf := new(bytes.Buffer)
	switch format {
	case "png":
		err = png.Encode(buf, out)
	case "webp":
		err = gowebp.Encode(buf, out, &gowebp.Options{Lossy: true, Quality: croppedQuality})
	case "jpeg":
		err = jpeg.Encode(buf, out, &jpeg.Options{Quality: croppedQuality})
	default:
		return nil, ErrCropUnsupportedFormat
	}
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// decodeOriented maps the eight EXIF orientations to exact pixel transforms.
func decodeOriented(data []byte) (image.Image, string, error) {
	src, format, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, format, err
	}
	n := exifOrientation(data, format)
	if n == 1 {
		return src, format, nil
	}
	size := src.Bounds().Size()
	w, h := float64(size.X), float64(size.Y)
	transforms := [...]f64.Aff3{
		2: {-1, 0, w, 0, 1, 0},  // mirror horizontally
		3: {-1, 0, w, 0, -1, h}, // rotate 180
		4: {1, 0, 0, 0, -1, h},  // mirror vertically
		5: {0, 1, 0, 1, 0, 0},   // transpose
		6: {0, -1, h, 1, 0, 0},  // rotate 90 clockwise
		7: {0, -1, h, -1, 0, w}, // transverse
		8: {0, 1, 0, -1, 0, w},  // rotate 90 counterclockwise
	}
	if n >= 5 {
		size = image.Pt(size.Y, size.X)
	}
	out := image.NewNRGBA(image.Rectangle{Max: size})
	xdraw.NearestNeighbor.Transform(out, transforms[n], src, src.Bounds(), draw.Src, nil)
	return out, format, nil
}

// rotate turns an image clockwise about its centre onto a white canvas grown to fit, as libvips does
func rotate(src image.Image, degrees float64) image.Image {
	bounds := src.Bounds()
	w, h := float64(bounds.Dx()), float64(bounds.Dy())
	sin, cos := math.Sincos(degrees * math.Pi / 180)
	size := rotatedSize(bounds.Size(), degrees)
	outW, outH := float64(size.X), float64(size.Y)
	out := image.NewNRGBA(image.Rectangle{Max: size})
	draw.Draw(out, out.Bounds(), image.NewUniform(white), image.Point{}, draw.Src)

	srcCx, srcCy := float64(bounds.Min.X)+w/2, float64(bounds.Min.Y)+h/2
	xdraw.BiLinear.Transform(out, f64.Aff3{
		cos, -sin, outW/2 - cos*srcCx + sin*srcCy,
		sin, cos, outH/2 - sin*srcCx - cos*srcCy,
	}, src, bounds, xdraw.Over, nil)
	return out
}

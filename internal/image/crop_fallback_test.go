package image

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/KarpelesLab/gowebp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/stashapp/stash-box/internal/models"
)

// gradientPNG encodes each pixel's coordinates in its colour, so a crop's region is provable
func gradientPNG(t *testing.T, width, height int) []byte {
	t.Helper()

	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			img.Set(x, y, color.NRGBA{
				R: uint8(x * 255 / width),
				G: uint8(y * 255 / height),
				B: 0,
				A: 255,
			})
		}
	}
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}

func decodePNG(t *testing.T, data []byte) image.Image {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(data))
	require.NoError(t, err)
	return img
}

func TestCropFallbackCutsTheRequestedRegion(t *testing.T) {
	source := gradientPNG(t, 200, 100)

	out, err := cropFallback(source, models.ImageCropInput{X: 0.5, Y: 0.5, Width: 0.5, Height: 0.5})
	require.NoError(t, err)

	img := decodePNG(t, out)
	assert.Equal(t, 100, img.Bounds().Dx())
	assert.Equal(t, 50, img.Bounds().Dy())

	r, g, _, _ := img.At(0, 0).RGBA()
	assert.InDelta(t, 127, int(r>>8), 3, "left edge should come from the source's horizontal midpoint")
	assert.InDelta(t, 127, int(g>>8), 3, "top edge should come from the source's vertical midpoint")
}

// PNG eXIf stores the TIFF header directly. Pixel colours let us check mirrored orientations too.
func TestFallbackEXIFOrientation(t *testing.T) {
	pngData := gradientPNG(t, 5, 3)
	raw := decodePNG(t, pngData)
	corners := []image.Point{{0, 0}, {4, 0}, {4, 2}, {0, 2}, {0, 0}, {0, 2}, {4, 2}, {4, 0}}
	for i, corner := range corners {
		orientation := byte(i + 1)
		exif := []byte{'I', 'I', 42, 0, 8, 0, 0, 0, 1, 0, 0x12, 1, 3, 0, 1, 0, 0, 0, orientation, 0, 0, 0, 0, 0, 0, 0}
		chunk := append([]byte("eXIf"), exif...)
		var file bytes.Buffer
		file.Write(pngData[:33]) // after IHDR
		require.NoError(t, binary.Write(&file, binary.BigEndian, uint32(len(exif))))
		file.Write(chunk)
		require.NoError(t, binary.Write(&file, binary.BigEndian, crc32.ChecksumIEEE(chunk)))
		file.Write(pngData[33:])

		decoded, format, err := decodeOriented(file.Bytes())
		require.NoError(t, err)
		size := image.Pt(5, 3)
		if orientation >= 5 {
			size = image.Pt(3, 5)
		}
		assert.Equal(t, size, DisplaySize(file.Bytes(), format, raw.Bounds().Size()), "orientation %d", orientation)
		assert.Equal(t, size, decoded.Bounds().Size(), "orientation %d", orientation)
		assert.Equal(t, color.NRGBAModel.Convert(raw.At(corner.X, corner.Y)), color.NRGBAModel.Convert(decoded.At(0, 0)), "orientation %d", orientation)
	}
}

func TestFallbackWebPCrop(t *testing.T) {
	src := decodePNG(t, gradientPNG(t, 120, 80))
	var buf bytes.Buffer
	require.NoError(t, gowebp.Encode(&buf, src, nil))
	out, err := cropFallback(buf.Bytes(), models.ImageCropInput{X: .5, Width: .5, Height: 1})
	require.NoError(t, err)
	img, format, err := image.Decode(bytes.NewReader(out))
	require.NoError(t, err)
	assert.Equal(t, "webp", format)
	assert.Equal(t, image.Pt(60, 80), img.Bounds().Size())
	r, g, _, _ := img.At(30, 40).RGBA()
	assert.InDelta(t, 192, int(r>>8), 12)
	assert.InDelta(t, 129, int(g>>8), 12)
}

func TestCropToleratesRoundingAtEdge(t *testing.T) {
	src := gradientPNG(t, 1132, 1080)
	out, err := Crop(src, models.ImageCropInput{X: .1819787985865724, Y: -2.22e-16, Width: .6360424028268552, Height: 1.0000000000000002})
	require.NoError(t, err)
	assert.Equal(t, image.Pt(720, 1080), decodePNG(t, out).Bounds().Size())
}

func TestCropPixelBudget(t *testing.T) {
	// DecodeConfig only needs the PNG header. No large pixel buffers are allocated.
	header := gradientPNG(t, 1, 1)[:33]
	for _, size := range []image.Point{{10000, 10000}, {20000, 1000}} {
		binary.BigEndian.PutUint32(header[16:], uint32(size.X))
		binary.BigEndian.PutUint32(header[20:], uint32(size.Y))
		binary.BigEndian.PutUint32(header[29:], crc32.ChecksumIEEE(header[12:29]))
		_, err := Crop(header, models.ImageCropInput{Width: .5, Height: .5, Angle: 45})
		require.ErrorIs(t, err, ErrImageTooLarge)
	}
}

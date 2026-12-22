package image

import (
	"bytes"
	"image"

	"github.com/bep/imagemeta"
)

// The display orientation belongs to the main image. A thumbnail can carry a different one.
func exifOrientation(data []byte, format string) uint16 {
	formats := map[string]imagemeta.ImageFormat{"jpeg": imagemeta.JPEG, "png": imagemeta.PNG, "webp": imagemeta.WebP}
	imageFormat, ok := formats[format]
	if !ok {
		return 1
	}
	var orientation uint16 = 1
	_, _ = imagemeta.Decode(imagemeta.Options{
		R: bytes.NewReader(data), ImageFormat: imageFormat, Sources: imagemeta.EXIF,
		ShouldHandleTag: func(tag imagemeta.TagInfo) bool {
			return tag.Namespace == "IFD0" && tag.Tag == "Orientation"
		},
		HandleTag: func(tag imagemeta.TagInfo) error {
			if n, ok := tag.Value.(uint16); ok && n >= 1 && n <= 8 {
				orientation = n
			}
			return imagemeta.ErrStopWalking
		},
	})
	return orientation
}

// DisplaySize applies the EXIF axis swap to a decoded raster's dimensions.
func DisplaySize(data []byte, format string, size image.Point) image.Point {
	if exifOrientation(data, format) >= 5 {
		return image.Pt(size.Y, size.X)
	}
	return size
}

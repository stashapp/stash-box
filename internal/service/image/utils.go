package image

import (
	"bytes"
	"errors"
	"image"

	issvg "github.com/h2non/go-is-svg"

	imagepkg "github.com/stashapp/stash-box/internal/image"
)

func imageDimensions(file []byte, validateUpload bool) (int, int, error) {
	size, err := imagepkg.RasterSize(file)
	if err != nil {
		if errors.Is(err, imagepkg.ErrCropUnsupportedFormat) {
			if issvg.IsSVG(file) {
				return -1, -1, nil
			}
			return 0, 0, errors.New("unsupported image format")
		}
		return 0, 0, err
	}
	// A header alone cannot establish that an untouched upload is decodable.
	// The cropper has already read the pixels and encoded its own output.
	if validateUpload {
		if _, _, err := image.Decode(bytes.NewReader(file)); err != nil {
			return 0, 0, err
		}
	}
	return size.X, size.Y, nil
}

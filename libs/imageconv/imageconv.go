// Package imageconv turns an image of any decodable format into a JPEG: JPEG
// input passes through untouched, anything else is decoded, flattened onto
// white and re-encoded.
//
// The package has no aether dependencies. It registers the PNG, GIF, JPEG and
// BMP decoders itself. It registers no WebP decoder: WebP decodes only when the
// program has registered one with the image package (for example by importing
// github.com/gen2brain/webp), so a binary never ends up with two competing
// "webp" decoders.
package imageconv

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"io"

	// Decoders for the formats ToJPEG accepts besides JPEG.
	_ "image/gif"
	_ "image/png"

	_ "golang.org/x/image/bmp"
)

// Quality is the JPEG quality every encode uses.
const Quality = 85

// MaxPixels is the largest image, in pixels, ToJPEG accepts. A small
// compressed file can declare an image that takes gigabytes once decoded.
const MaxPixels = 64_000_000

var (
	// ErrUndecodable means the input is not an image in a registered format.
	ErrUndecodable = errors.New("imageconv: undecodable image")
	// ErrTooLarge means the image is above MaxPixels.
	ErrTooLarge = errors.New("imageconv: image too large")
)

// IsJPEG reports whether data starts with the JPEG magic bytes.
func IsJPEG(data []byte) bool {
	return len(data) >= 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF
}

// CheckSize reads only the image header of data, so it costs no decode: it
// fails with ErrUndecodable when data is not an image in a registered format
// and with ErrTooLarge when the image declares more than MaxPixels. Call it
// before image.Decode on bytes from outside.
func CheckSize(data []byte) error {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUndecodable, err)
	}
	if int64(cfg.Width)*int64(cfg.Height) > MaxPixels {
		return fmt.Errorf("%w: %dx%d is above %d pixels", ErrTooLarge, cfg.Width, cfg.Height, MaxPixels)
	}
	return nil
}

// ToJPEG returns data as a JPEG. The image header is checked first: input that
// is not a decodable image fails with ErrUndecodable, one above MaxPixels with
// ErrTooLarge. JPEG input is then returned as-is; any other format is decoded
// (an animated GIF keeps its first frame) and encoded with EncodeJPEG.
func ToJPEG(data []byte) ([]byte, error) {
	if err := CheckSize(data); err != nil {
		return nil, err
	}
	if IsJPEG(data) {
		return data, nil
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUndecodable, err)
	}
	var buf bytes.Buffer
	if err := EncodeJPEG(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// EncodeJPEG writes img to w as a JPEG at Quality. Transparent areas are
// flattened onto white first; jpeg.Encode would otherwise turn them black.
func EncodeJPEG(w io.Writer, img image.Image) error {
	if err := jpeg.Encode(w, flatten(img), &jpeg.Options{Quality: Quality}); err != nil {
		return fmt.Errorf("imageconv: encode jpeg: %w", err)
	}
	return nil
}

// flatten composites img over an opaque white background. An image that
// reports itself opaque is returned as it is.
func flatten(img image.Image) image.Image {
	if o, ok := img.(interface{ Opaque() bool }); ok && o.Opaque() {
		return img
	}
	b := img.Bounds()
	dst := image.NewRGBA(b)
	draw.Draw(dst, b, &image.Uniform{C: color.White}, image.Point{}, draw.Src)
	draw.Draw(dst, b, img, b.Min, draw.Over)
	return dst
}

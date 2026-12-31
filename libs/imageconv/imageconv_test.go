package imageconv_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"testing"

	"github.com/gen2brain/webp"
	"golang.org/x/image/bmp"

	"github.com/aether-music-player/aether-server/libs/imageconv"
)

// opaque returns a w×h image filled with one opaque colour.
func opaque(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{R: 200, G: 40, B: 40, A: 255})
		}
	}
	return img
}

func encodeWith(t *testing.T, enc func(*bytes.Buffer, image.Image) error, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := enc(&buf, img); err != nil {
		t.Fatalf("encode fixture: %v", err)
	}
	return buf.Bytes()
}

func TestToJPEG_ConvertsDecodableFormats(t *testing.T) {
	src := opaque(7, 5)
	tests := []struct {
		name string
		enc  func(*bytes.Buffer, image.Image) error
	}{
		{"png", func(b *bytes.Buffer, i image.Image) error { return png.Encode(b, i) }},
		{"gif", func(b *bytes.Buffer, i image.Image) error { return gif.Encode(b, i, nil) }},
		{"bmp", func(b *bytes.Buffer, i image.Image) error { return bmp.Encode(b, i) }},
		{"webp", func(b *bytes.Buffer, i image.Image) error { return webp.Encode(b, i, webp.Options{Quality: 90}) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := imageconv.ToJPEG(encodeWith(t, tt.enc, src))
			if err != nil {
				t.Fatalf("ToJPEG: %v", err)
			}
			if !imageconv.IsJPEG(out) {
				t.Fatalf("output is not JPEG: % x", out[:min(4, len(out))])
			}
			cfg, err := jpeg.DecodeConfig(bytes.NewReader(out))
			if err != nil {
				t.Fatalf("decode output: %v", err)
			}
			if cfg.Width != 7 || cfg.Height != 5 {
				t.Errorf("dimensions = %dx%d, want 7x5", cfg.Width, cfg.Height)
			}
		})
	}
}

func TestToJPEG_JPEGPassesThroughByteIdentical(t *testing.T) {
	in := encodeWith(t, func(b *bytes.Buffer, i image.Image) error {
		return jpeg.Encode(b, i, &jpeg.Options{Quality: 30})
	}, opaque(4, 4))
	out, err := imageconv.ToJPEG(in)
	if err != nil {
		t.Fatalf("ToJPEG: %v", err)
	}
	if !bytes.Equal(in, out) {
		t.Error("JPEG input was re-encoded; want the same bytes")
	}
}

func TestToJPEG_Undecodable(t *testing.T) {
	tests := []struct {
		name string
		in   []byte
	}{
		{"empty", nil},
		{"garbage", []byte("this is not an image at all")},
		{"jpeg magic, broken body", []byte{0xFF, 0xD8, 0xFF, 0x00, 0x01, 0x02}},
		{"png magic, broken body", []byte("\x89PNG\r\n\x1a\n-broken")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := imageconv.ToJPEG(tt.in)
			if !errors.Is(err, imageconv.ErrUndecodable) {
				t.Errorf("err = %v, want ErrUndecodable", err)
			}
		})
	}
}

// bigHeaderPNG is a PNG whose header declares w×h but carries no pixel data:
// DecodeConfig reads only the header, so the size check must fire before any
// full decode is attempted.
func bigHeaderPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	full := encodeWith(t, func(b *bytes.Buffer, i image.Image) error { return png.Encode(b, i) }, opaque(1, 1))
	// The IHDR chunk follows the 8-byte signature: length(4) "IHDR"(4) width(4)
	// height(4) ... and the chunk's CRC over type+data at offset 29.
	out := bytes.Clone(full)
	binary.BigEndian.PutUint32(out[16:], uint32(w))
	binary.BigEndian.PutUint32(out[20:], uint32(h))
	binary.BigEndian.PutUint32(out[29:], crc32.ChecksumIEEE(out[12:29]))
	return out
}

func TestToJPEG_TooLarge(t *testing.T) {
	_, err := imageconv.ToJPEG(bigHeaderPNG(t, 10000, 6401))
	if !errors.Is(err, imageconv.ErrTooLarge) {
		t.Fatalf("err = %v, want ErrTooLarge", err)
	}
}

func TestCheckSize(t *testing.T) {
	small := encodeWith(t, func(b *bytes.Buffer, i image.Image) error { return png.Encode(b, i) }, opaque(4, 4))
	tests := []struct {
		name string
		data []byte
		want error
	}{
		{"small image", small, nil},
		{"at the cap", bigHeaderPNG(t, 8000, 8000), nil},
		{"one row over the cap", bigHeaderPNG(t, 10000, 6401), imageconv.ErrTooLarge},
		{"65535 square", bigHeaderPNG(t, 65535, 65535), imageconv.ErrTooLarge},
		{"not an image", []byte("hello"), imageconv.ErrUndecodable},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := imageconv.CheckSize(tc.data)
			if tc.want == nil && err != nil {
				t.Fatalf("err = %v, want nil", err)
			}
			if tc.want != nil && !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestToJPEG_JPEGTooLarge(t *testing.T) {
	in := encodeWith(t, func(b *bytes.Buffer, i image.Image) error {
		return jpeg.Encode(b, i, nil)
	}, opaque(1, 1))
	// The SOF0 frame header holds height then width as big-endian uint16s at
	// offsets 5 and 7 past its marker. 65535×65535 is far above the limit.
	i := bytes.Index(in, []byte{0xFF, 0xC0})
	if i < 0 {
		t.Fatal("fixture has no SOF0 marker")
	}
	in[i+5], in[i+6], in[i+7], in[i+8] = 0xFF, 0xFF, 0xFF, 0xFF
	_, err := imageconv.ToJPEG(in)
	if !errors.Is(err, imageconv.ErrTooLarge) {
		t.Fatalf("err = %v, want ErrTooLarge", err)
	}
}

func TestToJPEG_FlattensTransparencyOntoWhite(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 8, 8)) // fully transparent
	out, err := imageconv.ToJPEG(encodeWith(t, func(b *bytes.Buffer, i image.Image) error { return png.Encode(b, i) }, img))
	if err != nil {
		t.Fatalf("ToJPEG: %v", err)
	}
	assertWhite(t, out)
}

func TestEncodeJPEG_FlattensTransparencyOntoWhite(t *testing.T) {
	var buf bytes.Buffer
	if err := imageconv.EncodeJPEG(&buf, image.NewRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatalf("EncodeJPEG: %v", err)
	}
	assertWhite(t, buf.Bytes())
}

func assertWhite(t *testing.T, jpg []byte) {
	t.Helper()
	got, err := jpeg.Decode(bytes.NewReader(jpg))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	r, g, b, _ := got.At(0, 0).RGBA()
	if r>>8 < 250 || g>>8 < 250 || b>>8 < 250 {
		t.Errorf("corner pixel = (%d,%d,%d), want white", r>>8, g>>8, b>>8)
	}
}

func TestToJPEG_AnimatedGIFKeepsFirstFrame(t *testing.T) {
	pal := color.Palette{color.White, color.Black}
	frame := func(c uint8) *image.Paletted {
		p := image.NewPaletted(image.Rect(0, 0, 4, 4), pal)
		for i := range p.Pix {
			p.Pix[i] = c
		}
		return p
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, &gif.GIF{Image: []*image.Paletted{frame(1), frame(0)}, Delay: []int{10, 10}}); err != nil {
		t.Fatalf("encode gif: %v", err)
	}
	out, err := imageconv.ToJPEG(buf.Bytes())
	if err != nil {
		t.Fatalf("ToJPEG: %v", err)
	}
	got, err := jpeg.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if r, _, _, _ := got.At(0, 0).RGBA(); r>>8 > 10 {
		t.Errorf("pixel red = %d, want the first (black) frame", r>>8)
	}
}

func TestIsJPEG(t *testing.T) {
	tests := []struct {
		name string
		in   []byte
		want bool
	}{
		{"jpeg magic", []byte{0xFF, 0xD8, 0xFF, 0xE0}, true},
		{"png", []byte("\x89PNG\r\n\x1a\n"), false},
		{"short", []byte{0xFF, 0xD8}, false},
		{"empty", nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := imageconv.IsJPEG(tt.in); got != tt.want {
				t.Errorf("IsJPEG = %v, want %v", got, tt.want)
			}
		})
	}
}

package imaging

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

func solid(w, h int, c color.Color) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	return img
}

func encodePNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func size(t *testing.T, data []byte) (int, int) {
	t.Helper()
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if format != "jpeg" {
		t.Fatalf("thumbnail format = %s, want jpeg", format)
	}
	return cfg.Width, cfg.Height
}

func TestThumbnailKeepsAspectRatio(t *testing.T) {
	for _, tc := range []struct{ w, h, ww, wh int }{
		{1600, 1200, 400, 300}, // landscape
		{900, 1800, 200, 400},  // portrait
		{120, 80, 120, 80},     // already small: not enlarged
	} {
		out, err := Thumbnail(encodePNG(t, solid(tc.w, tc.h, color.RGBA{200, 30, 30, 255})), ThumbSize)
		if err != nil {
			t.Fatal(err)
		}
		if w, h := size(t, out); w != tc.ww || h != tc.wh {
			t.Errorf("%dx%d → %dx%d, want %dx%d", tc.w, tc.h, w, h, tc.ww, tc.wh)
		}
	}
}

func TestTransparentBecomesWhite(t *testing.T) {
	out, err := Thumbnail(encodePNG(t, solid(50, 50, color.RGBA{})), ThumbSize)
	if err != nil {
		t.Fatal(err)
	}
	img, _ := jpeg.Decode(bytes.NewReader(out))
	r, g, b, _ := img.At(25, 25).RGBA()
	if r>>8 < 250 || g>>8 < 250 || b>>8 < 250 {
		t.Fatalf("transparent pixel became %d,%d,%d, want white", r>>8, g>>8, b>>8)
	}
}

// withOrientation adds an EXIF block with the given Orientation to a JPEG,
// the way a phone camera does.
func withOrientation(t *testing.T, jpg []byte, o uint16) []byte {
	t.Helper()
	tiff := []byte("MM\x00\x2a\x00\x00\x00\x08") // big-endian header, first directory at 8
	entry := make([]byte, 2+12+4)
	binary.BigEndian.PutUint16(entry[0:], 1)      // one entry
	binary.BigEndian.PutUint16(entry[2:], 0x0112) // Orientation
	binary.BigEndian.PutUint16(entry[4:], 3)      // type SHORT
	binary.BigEndian.PutUint32(entry[6:], 1)      // count
	binary.BigEndian.PutUint16(entry[10:], o)     // value
	payload := append([]byte("Exif\x00\x00"), append(tiff, entry...)...)

	seg := []byte{0xFF, 0xE1, 0, 0}
	binary.BigEndian.PutUint16(seg[2:], uint16(len(payload)+2))
	out := append([]byte{}, jpg[:2]...) // SOI
	out = append(out, append(seg, payload...)...)
	return append(out, jpg[2:]...)
}

func TestPhonePhotoIsTurnedUpright(t *testing.T) {
	// Stored as 800×400 with "turn clockwise" (6): the photo is really portrait.
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, solid(800, 400, color.RGBA{30, 120, 200, 255}), nil); err != nil {
		t.Fatal(err)
	}
	photo := withOrientation(t, buf.Bytes(), 6)
	if o := orientation(photo); o != 6 {
		t.Fatalf("orientation = %d, want 6", o)
	}
	out, err := Thumbnail(photo, ThumbSize)
	if err != nil {
		t.Fatal(err)
	}
	if w, h := size(t, out); w != 200 || h != 400 {
		t.Fatalf("thumbnail is %dx%d, want 200x400 (upright)", w, h)
	}
}

func TestOrientTurnsPixels(t *testing.T) {
	// A 2×1 image: red on the left, blue on the right. Turned clockwise, red is on top.
	src := image.NewRGBA(image.Rect(0, 0, 2, 1))
	src.Set(0, 0, color.RGBA{255, 0, 0, 255})
	src.Set(1, 0, color.RGBA{0, 0, 255, 255})
	out := orient(src, 6)
	if out.Bounds().Dx() != 1 || out.Bounds().Dy() != 2 {
		t.Fatalf("size = %v", out.Bounds())
	}
	if r, _, _, _ := out.At(0, 0).RGBA(); r>>8 != 255 {
		t.Fatal("top pixel should be red after turning clockwise")
	}
}

func TestRejectsDecompressionBomb(t *testing.T) {
	// A PNG header claiming 20000×20000 (400 megapixels) with no real pixel data.
	var buf bytes.Buffer
	_ = png.Encode(&buf, solid(1, 1, color.White))
	data := buf.Bytes()
	binary.BigEndian.PutUint32(data[16:], 20000)
	binary.BigEndian.PutUint32(data[20:], 20000)
	binary.BigEndian.PutUint32(data[29:], crc32.ChecksumIEEE(data[12:29])) // IHDR checksum
	if _, err := Thumbnail(data, ThumbSize); err != ErrTooLarge {
		t.Fatalf("err = %v, want ErrTooLarge", err)
	}
}

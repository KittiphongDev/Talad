// Package imaging makes the small JPEG previews shown in listing grids.
//
// A phone photo can be 4 MB; a grid of 20 of them is 80 MB for a page that shows
// each one at about 200 px. A 400 px thumbnail is usually under 30 KB.
package imaging

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif" // register decoders
	"image/jpeg"
	_ "image/png"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// ThumbSize is the longest side of a thumbnail, in pixels. Cards show photos at
// about 200 CSS px, so 400 stays sharp on 2x screens.
const ThumbSize = 400

// MaxPixels caps the decoded size. A small, highly compressed file can claim to be
// 50000×50000 and would take gigabytes to decode (a "decompression bomb"), so the
// header is checked before any pixels are read.
const MaxPixels = 40_000_000

var ErrTooLarge = errors.New("image dimensions too large")

// Thumbnail returns a JPEG no larger than size×size, upright and on a white
// background (JPEG has no transparency).
func Thumbnail(data []byte, size int) ([]byte, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > MaxPixels {
		return nil, ErrTooLarge
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}

	w, h := fit(cfg.Width, cfg.Height, size)
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	// CatmullRom is slower than bilinear but keeps edges and text crisp when shrinking.
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Over, nil)

	out := orient(dst, orientation(data))

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, out, &jpeg.Options{Quality: 80}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// fit scales w×h down to fit in size×size, keeping the aspect ratio. Small images
// are left as they are.
func fit(w, h, size int) (int, int) {
	if w <= size && h <= size {
		return w, h
	}
	if w >= h {
		return size, max(1, h*size/w)
	}
	return max(1, w*size/h), size
}

// orientation reads the EXIF Orientation tag of a JPEG (1 to 8; 1 means upright).
// Phones save every photo the same way up and record how it was held in this tag,
// so ignoring it gives sideways thumbnails.
func orientation(data []byte) int {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return 1 // not a JPEG
	}
	for i := 2; i+4 <= len(data); {
		if data[i] != 0xFF {
			return 1
		}
		marker := data[i+1]
		if marker == 0xDA || marker == 0xD9 { // image data or end: no EXIF before it
			return 1
		}
		size := int(binary.BigEndian.Uint16(data[i+2:]))
		segment := data[i+4 : min(len(data), i+2+size)]
		if marker == 0xE1 && bytes.HasPrefix(segment, []byte("Exif\x00\x00")) {
			return exifOrientation(segment[6:])
		}
		i += 2 + size
	}
	return 1
}

// exifOrientation finds tag 0x0112 in the first directory of a TIFF block.
func exifOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 1
	}
	var order binary.ByteOrder
	switch string(tiff[:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return 1
	}
	dir := int(order.Uint32(tiff[4:]))
	if dir+2 > len(tiff) {
		return 1
	}
	count := int(order.Uint16(tiff[dir:]))
	for e := 0; e < count; e++ {
		at := dir + 2 + e*12
		if at+12 > len(tiff) {
			return 1
		}
		if order.Uint16(tiff[at:]) == 0x0112 {
			if v := int(order.Uint16(tiff[at+8:])); v >= 1 && v <= 8 {
				return v
			}
			return 1
		}
	}
	return 1
}

// orient turns the pixels the way the EXIF tag says, so the result is upright.
func orient(src *image.RGBA, o int) image.Image {
	if o <= 1 || o > 8 {
		return src
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	swap := o >= 5 // orientations 5–8 turn by 90°, so width and height trade places
	dw, dh := w, h
	if swap {
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var nx, ny int
			switch o {
			case 2: // mirrored
				nx, ny = w-1-x, y
			case 3: // upside down
				nx, ny = w-1-x, h-1-y
			case 4: // upside down, mirrored
				nx, ny = x, h-1-y
			case 5: // mirrored, turned
				nx, ny = y, x
			case 6: // phone held upright: turn clockwise
				nx, ny = h-1-y, x
			case 7:
				nx, ny = h-1-y, w-1-x
			case 8: // turn counter-clockwise
				nx, ny = y, w-1-x
			}
			dst.SetRGBA(nx, ny, src.RGBAAt(x+b.Min.X, y+b.Min.Y))
		}
	}
	return dst
}

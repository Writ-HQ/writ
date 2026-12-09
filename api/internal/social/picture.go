package social

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
)

// This file reads an uploaded picture and makes the JPEG Writ keeps of it
// (decision 0034). Only JPEG and PNG are accepted, told apart by their
// first bytes, never by a name or a Content-Type. The picture is decoded
// whole and encoded again, so nothing but its pixels is kept: no EXIF
// (camera, time, GPS location), no XMP or IPTC, no comments, no colour
// profile, and nothing hidden after the image data. EXIF's orientation is
// applied to the pixels first, so a phone's photo stays upright.

// Picture limits.
const (
	// MaxPictureBytes is the largest upload, and the largest JPEG kept:
	// Instagram's limit (8 MB). Facebook allows 10.
	MaxPictureBytes = 8 << 20
	// MaxPicturePixels bounds the memory decoding takes: 25 megapixels
	// (a 24-megapixel phone photo fits).
	MaxPicturePixels = 25_000_000
	// MaxPictures is the most pictures on a post: an Instagram carousel
	// allows 20 and Facebook more, but ten keeps a post readable and the
	// publishing job short.
	MaxPictures = 10
	// MaxAltTextRunes is the longest alternative text: Instagram's limit.
	MaxAltTextRunes = 1000
	// pictureQuality is the JPEG quality Writ encodes at. Meta encodes
	// what it is given again.
	pictureQuality = 90
)

// picture is a picture ready to keep.
type picture struct {
	data          []byte
	width, height int
}

var (
	jpegMagic = []byte{0xFF, 0xD8, 0xFF}
	pngMagic  = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n'}
)

// pictureKind is "jpeg", "png" or "" for anything else, by the first
// bytes.
func pictureKind(data []byte) string {
	switch {
	case bytes.HasPrefix(data, jpegMagic):
		return "jpeg"
	case bytes.HasPrefix(data, pngMagic):
		return "png"
	}
	return ""
}

// preparePicture checks an upload and returns the JPEG to keep, upright
// and without metadata. Errors are InvalidError for the field "file".
func preparePicture(data []byte) (picture, error) {
	if len(data) == 0 {
		return picture{}, &InvalidError{Field: "file", Required: true, Message: "file is required: send the picture as the body."}
	}
	if len(data) > MaxPictureBytes {
		return picture{}, invalid("file", "file must be at most 8 MB.")
	}
	kind := pictureKind(data)
	if kind == "" {
		return picture{}, invalid("file", "file must be a JPEG or PNG picture.")
	}
	// The header first: the size is checked before any pixels are
	// decoded, so a small file that claims a huge picture costs nothing.
	var cfg image.Config
	var err error
	if kind == "jpeg" {
		cfg, err = jpeg.DecodeConfig(bytes.NewReader(data))
	} else {
		cfg, err = png.DecodeConfig(bytes.NewReader(data))
	}
	if err != nil || cfg.Width < 1 || cfg.Height < 1 {
		return picture{}, invalid("file", "file is not a picture that can be read.")
	}
	if int64(cfg.Width)*int64(cfg.Height) > MaxPicturePixels {
		return picture{}, invalid("file", "file must be at most 25 megapixels.")
	}
	var img image.Image
	orientation := 1
	if kind == "jpeg" {
		orientation = exifOrientation(data)
		img, err = jpeg.Decode(bytes.NewReader(data))
	} else {
		img, err = png.Decode(bytes.NewReader(data))
	}
	if err != nil {
		return picture{}, invalid("file", "file is not a picture that can be read.")
	}
	if kind == "png" || orientation != 1 {
		img = orient(flatten(img), orientation)
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: pictureQuality}); err != nil {
		return picture{}, invalid("file", "file is not a picture that can be read.")
	}
	if out.Len() > MaxPictureBytes {
		return picture{}, invalid("file", "file must be at most 8 MB.")
	}
	b := img.Bounds()
	return picture{data: out.Bytes(), width: b.Dx(), height: b.Dy()}, nil
}

// flatten draws img over white into a new RGBA picture whose corner is
// (0, 0): a PNG's transparency becomes white, as JPEG has none.
func flatten(img image.Image) *image.RGBA {
	b := img.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(out, out.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(out, out.Bounds(), img, b.Min, draw.Over)
	return out
}

// orient turns src the way EXIF orientation o (1 to 8) says the camera
// held it, so that it shows upright without the tag.
func orient(src *image.RGBA, o int) *image.RGBA {
	if o < 2 || o > 8 {
		return src
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	dw, dh := w, h
	if o >= 5 {
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for dy := range dh {
		for dx := range dw {
			var sx, sy int
			switch o {
			case 2: // mirrored
				sx, sy = w-1-dx, dy
			case 3: // upside down
				sx, sy = w-1-dx, h-1-dy
			case 4: // mirrored upside down
				sx, sy = dx, h-1-dy
			case 5: // mirrored, turned
				sx, sy = dy, dx
			case 6: // turned a quarter clockwise to show
				sx, sy = dy, h-1-dx
			case 7: // mirrored, turned the other way
				sx, sy = w-1-dy, h-1-dx
			case 8: // turned a quarter anticlockwise to show
				sx, sy = w-1-dy, dx
			}
			si, di := src.PixOffset(sx, sy), dst.PixOffset(dx, dy)
			copy(dst.Pix[di:di+4], src.Pix[si:si+4])
		}
	}
	return dst
}

// exifOrientation reads the orientation tag (0x0112) from a JPEG's EXIF
// segment, or 1 (upright) if there is none or it cannot be read. It reads
// nothing else: the rest of the EXIF is thrown away.
func exifOrientation(data []byte) int {
	i := 2
	for i+4 <= len(data) {
		if data[i] != 0xFF {
			return 1
		}
		marker := data[i+1]
		switch {
		case marker == 0xFF: // fill byte
			i++
			continue
		case marker == 0x01 || (marker >= 0xD0 && marker <= 0xD8): // no length
			i += 2
			continue
		case marker == 0xDA || marker == 0xD9: // image data, or the end
			return 1
		}
		n := int(binary.BigEndian.Uint16(data[i+2:]))
		if n < 2 || i+2+n > len(data) {
			return 1
		}
		seg := data[i+4 : i+2+n]
		if marker == 0xE1 && len(seg) >= 6 && string(seg[:6]) == "Exif\x00\x00" {
			return tiffOrientation(seg[6:])
		}
		i += 2 + n
	}
	return 1
}

// tiffOrientation reads the orientation from the first directory of EXIF's
// TIFF structure.
func tiffOrientation(t []byte) int {
	if len(t) < 8 {
		return 1
	}
	var bo binary.ByteOrder
	switch string(t[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 1
	}
	if bo.Uint16(t[2:]) != 42 {
		return 1
	}
	off := int(bo.Uint32(t[4:]))
	if off < 8 || off+2 > len(t) {
		return 1
	}
	n := int(bo.Uint16(t[off:]))
	for k := range n {
		e := off + 2 + 12*k
		if e+12 > len(t) {
			return 1
		}
		if bo.Uint16(t[e:]) != 0x0112 {
			continue
		}
		// SHORT, one value, held in the entry itself.
		if bo.Uint16(t[e+2:]) != 3 {
			return 1
		}
		if v := int(bo.Uint16(t[e+8:])); v >= 1 && v <= 8 {
			return v
		}
		return 1
	}
	return 1
}

// CleanPicture is preparePicture for other modules: a signup form's
// picture (decision 0045). It returns the JPEG to keep, upright and
// without metadata, and its size; errors are *InvalidError for "file".
func CleanPicture(data []byte) (jpeg []byte, width, height int, err error) {
	p, err := preparePicture(data)
	if err != nil {
		return nil, 0, 0, err
	}
	return p.data, p.width, p.height, nil
}

package social

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

// The pictures here are made up in the test: blocks of colour, and EXIF
// with a fictional location.

// testJPEG is a w×h JPEG, its left half red and its right half blue.
func testJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.RGBA{R: 255, A: 255}
			if x >= w/2 {
				c = color.RGBA{B: 255, A: 255}
			}
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// fictionalPlace is in the EXIF of withEXIF's pictures, as a camera would
// put a location there.
const fictionalPlace = "FICTIONAL-GPS-45.4215N-75.6972W"

// withEXIF puts an EXIF segment (TIFF in the byte order given) right after
// a JPEG's start, holding orientation o, a GPS directory, and
// fictionalPlace.
func withEXIF(jpg []byte, o uint16, bo binary.ByteOrder) []byte {
	var t bytes.Buffer
	put16 := func(v uint16) { _ = binary.Write(&t, bo, v) }
	put32 := func(v uint32) { _ = binary.Write(&t, bo, v) }
	if bo == binary.LittleEndian {
		t.WriteString("II")
	} else {
		t.WriteString("MM")
	}
	put16(42)
	put32(8)
	// IFD0 at 8: two entries, then the next directory (none).
	put16(2)
	put16(0x0112) // orientation, SHORT, one, the value
	put16(3)
	put32(1)
	put16(o)
	put16(0)
	put16(0x8825) // GPS directory, LONG, one, its offset
	put16(4)
	put32(1)
	put32(8 + 2 + 2*12 + 4)
	put32(0)
	// The GPS directory: latitude reference "N", then the place's text.
	put16(1)
	put16(0x0001)
	put16(2)
	put32(2)
	t.WriteString("N\x00\x00\x00")
	put32(0)
	t.WriteString(fictionalPlace)

	seg := append([]byte("Exif\x00\x00"), t.Bytes()...)
	var out bytes.Buffer
	out.Write(jpg[:2])
	out.Write([]byte{0xFF, 0xE1})
	_ = binary.Write(&out, binary.BigEndian, uint16(len(seg)+2)) //nolint:gosec // a short test segment
	out.Write(seg)
	out.Write(jpg[2:])
	return out.Bytes()
}

func requireInvalidFile(t *testing.T, err error, name string) {
	t.Helper()
	var ie *InvalidError
	if !errors.As(err, &ie) || ie.Field != "file" {
		t.Errorf("%s: err = %v, want an InvalidError for file", name, err)
	}
}

func TestPictureKind(t *testing.T) {
	for name, c := range map[string]struct {
		data []byte
		want string
	}{
		"jpeg":            {testJPEG(t, 4, 4), "jpeg"},
		"png":             {append(append([]byte{}, pngMagic...), 0, 0), "png"},
		"gif":             {[]byte("GIF89a......"), ""},
		"webp":            {[]byte("RIFF\x00\x00\x00\x00WEBPVP8 "), ""},
		"text named .jpg": {[]byte("first,last\nAlex,Example\n"), ""},
		"half a magic":    {[]byte{0x89, 'P', 'N', 'G'}, ""},
		"empty":           {nil, ""},
	} {
		if got := pictureKind(c.data); got != c.want {
			t.Errorf("%s: pictureKind = %q, want %q", name, got, c.want)
		}
	}
}

func TestPreparePictureRefuses(t *testing.T) {
	_, err := preparePicture(nil)
	var ie *InvalidError
	if !errors.As(err, &ie) || !ie.Required {
		t.Errorf("nothing: err = %v, want required", err)
	}
	// Over the limit, whatever it is.
	big := make([]byte, MaxPictureBytes+1)
	copy(big, jpegMagic)
	_, err = preparePicture(big)
	requireInvalidFile(t, err, "over 8 MB")
	if !errors.As(err, &ie) || ie.Message != "file must be at most 8 MB." {
		t.Errorf("over 8 MB: %v", err)
	}
	// Other kinds, and a file that starts like a JPEG but is not one.
	for name, data := range map[string][]byte{
		"gif":         []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;"),
		"csv":         []byte("first,last\nAlex,Example\n"),
		"broken jpeg": append(append([]byte{}, jpegMagic...), []byte("not really")...),
		"cut jpeg":    testJPEG(t, 64, 64)[:300],
	} {
		_, err := preparePicture(data)
		requireInvalidFile(t, err, name)
	}
}

// pngHeader is the start of a PNG that claims to be w×h: enough for its
// header to be read, nothing more.
func pngHeader(w, h uint32) []byte {
	var ihdr bytes.Buffer
	ihdr.WriteString("IHDR")
	_ = binary.Write(&ihdr, binary.BigEndian, w)
	_ = binary.Write(&ihdr, binary.BigEndian, h)
	ihdr.Write([]byte{8, 6, 0, 0, 0}) // 8-bit RGBA
	var out bytes.Buffer
	out.Write(pngMagic)
	_ = binary.Write(&out, binary.BigEndian, uint32(13))
	out.Write(ihdr.Bytes())
	_ = binary.Write(&out, binary.BigEndian, crc32.ChecksumIEEE(ihdr.Bytes()))
	return out.Bytes()
}

func TestPreparePictureChecksPixelsBeforeDecoding(t *testing.T) {
	// 6000×5000 is 30 megapixels: refused from the header, so the
	// missing pixels are never looked for.
	_, err := preparePicture(pngHeader(6000, 5000))
	var ie *InvalidError
	if !errors.As(err, &ie) || ie.Message != "file must be at most 25 megapixels." {
		t.Errorf("30 megapixels: %v", err)
	}
	// A header within the limit whose pixels are missing is unreadable.
	_, err = preparePicture(pngHeader(100, 100))
	requireInvalidFile(t, err, "no pixels")
}

func TestPreparePictureStripsMetadataAndTurnsUpright(t *testing.T) {
	for _, bo := range []binary.ByteOrder{binary.LittleEndian, binary.BigEndian} {
		upload := withEXIF(testJPEG(t, 32, 16), 6, bo)
		if exifOrientation(upload) != 6 || !bytes.Contains(upload, []byte(fictionalPlace)) {
			t.Fatalf("%v: the test picture is not as meant", bo)
		}
		got, err := preparePicture(upload)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.HasPrefix(got.data, jpegMagic) {
			t.Error("not a JPEG")
		}
		for _, leak := range []string{"Exif", fictionalPlace, "N\x00\x00\x00"} {
			if bytes.Contains(got.data, []byte(leak)) {
				t.Errorf("%v: the kept picture still holds %q", bo, leak)
			}
		}
		if exifOrientation(got.data) != 1 {
			t.Error("the kept picture has an orientation")
		}
		// Turned a quarter clockwise: 16 wide, 32 tall, the red half on top.
		if got.width != 16 || got.height != 32 {
			t.Errorf("%v: %d×%d, want 16×32", bo, got.width, got.height)
		}
		img, err := jpeg.Decode(bytes.NewReader(got.data))
		if err != nil {
			t.Fatal(err)
		}
		if r, _, b, _ := img.At(8, 4).RGBA(); r < 0xC000 || b > 0x4000 {
			t.Errorf("%v: the top is not red", bo)
		}
		if r, _, b, _ := img.At(8, 28).RGBA(); b < 0xC000 || r > 0x4000 {
			t.Errorf("%v: the bottom is not blue", bo)
		}
	}
}

func TestPreparePictureUpright(t *testing.T) {
	// No EXIF: kept as it is, as a fresh JPEG.
	got, err := preparePicture(testJPEG(t, 40, 30))
	if err != nil || got.width != 40 || got.height != 30 || !bytes.HasPrefix(got.data, jpegMagic) {
		t.Errorf("= %d×%d, %v", got.width, got.height, err)
	}
	// Orientation 1 in EXIF: the same, without the EXIF.
	got, err = preparePicture(withEXIF(testJPEG(t, 40, 30), 1, binary.BigEndian))
	if err != nil || got.width != 40 || got.height != 30 || bytes.Contains(got.data, []byte(fictionalPlace)) {
		t.Errorf("orientation 1 = %d×%d, %v", got.width, got.height, err)
	}
}

func TestPreparePicturePNG(t *testing.T) {
	// Half transparent, half green: kept as a JPEG on white.
	img := image.NewNRGBA(image.Rect(0, 0, 20, 10))
	for y := range 10 {
		for x := range 20 {
			if x >= 10 {
				img.Set(x, y, color.NRGBA{G: 255, A: 255})
			}
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	got, err := preparePicture(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(got.data, jpegMagic) || got.width != 20 || got.height != 10 {
		t.Fatalf("= %d×%d", got.width, got.height)
	}
	out, err := jpeg.Decode(bytes.NewReader(got.data))
	if err != nil {
		t.Fatal(err)
	}
	if r, g, bl, _ := out.At(2, 5).RGBA(); r < 0xF000 || g < 0xF000 || bl < 0xF000 {
		t.Errorf("the transparent half is %x %x %x, want white", r, g, bl)
	}
	if r, g, _, _ := out.At(17, 5).RGBA(); g < 0xC000 || r > 0x4000 {
		t.Error("the green half is not green")
	}
}

func TestOrient(t *testing.T) {
	// A 3×2 picture whose pixels are numbered 0 to 5 in their red value:
	//
	//	0 1 2
	//	3 4 5
	src := image.NewRGBA(image.Rect(0, 0, 3, 2))
	for i := range 6 {
		src.Set(i%3, i/3, color.RGBA{R: uint8(i), A: 255})
	}
	want := map[int][]string{
		1: {"012", "345"},
		2: {"210", "543"},
		3: {"543", "210"},
		4: {"345", "012"},
		5: {"03", "14", "25"},
		6: {"30", "41", "52"},
		7: {"52", "41", "30"},
		8: {"25", "14", "03"},
	}
	for o, rows := range want {
		got := orient(src, o)
		var lines []string
		for y := range got.Bounds().Dy() {
			line := ""
			for x := range got.Bounds().Dx() {
				line += string(rune('0' + got.RGBAAt(x, y).R))
			}
			lines = append(lines, line)
		}
		if len(lines) != len(rows) {
			t.Errorf("orientation %d: %v, want %v", o, lines, rows)
			continue
		}
		for i := range rows {
			if lines[i] != rows[i] {
				t.Errorf("orientation %d: %v, want %v", o, lines, rows)
				break
			}
		}
	}
}

func TestEXIFOrientationIgnoresJunk(t *testing.T) {
	jpg := testJPEG(t, 8, 8)
	for name, data := range map[string][]byte{
		"no exif":          jpg,
		"orientation 9":    withEXIF(jpg, 9, binary.LittleEndian),
		"truncated":        withEXIF(jpg, 6, binary.LittleEndian)[:20],
		"not a jpeg":       []byte("hello"),
		"segment too long": append(append([]byte{}, jpg[:2]...), 0xFF, 0xE1, 0xFF, 0xFF, 'E'),
	} {
		if o := exifOrientation(data); o != 1 {
			t.Errorf("%s: orientation %d, want 1", name, o)
		}
	}
}

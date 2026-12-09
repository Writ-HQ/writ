package messaging

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"strings"
	"testing"
	"time"
)

func testJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 128, A: 255}) //nolint:gosec // a test pattern
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestFitPicture(t *testing.T) {
	for _, tc := range []struct{ w, h, wantW, wantH int }{
		{800, 600, 800, 600},     // fits: kept as it is
		{2400, 1200, 1200, 600},  // too wide
		{1000, 3200, 500, 1600},  // too tall
		{3000, 4000, 1200, 1600}, // both
	} {
		in := testJPEG(t, tc.w, tc.h)
		out, w, h, err := fitPicture(in, MaxPictureWidth, MaxPictureHeight)
		if err != nil {
			t.Fatal(err)
		}
		if w != tc.wantW || h != tc.wantH {
			t.Errorf("%dx%d: fitted to %dx%d, want %dx%d", tc.w, tc.h, w, h, tc.wantW, tc.wantH)
		}
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(out))
		if err != nil || cfg.Width != w || cfg.Height != h {
			t.Errorf("%dx%d: the file is %dx%d (%v)", tc.w, tc.h, cfg.Width, cfg.Height, err)
		}
		if tc.w == tc.wantW && !bytes.Equal(in, out) {
			t.Errorf("%dx%d: a picture that fits was changed", tc.w, tc.h)
		}
	}
}

func TestRenderShowsThePicture(t *testing.T) {
	pic := &shownPicture{Width: 1200, Height: 800, Alt: map[string]string{"en": `People at a "town hall"`, "fr": "Des gens à une assemblée"}}
	both := render(versions, "both", settings, "https://app.example.test/en/unsubscribe?token=abc", false, false, pic).HTML
	if !strings.Contains(both, `<img src="cid:picture@writ" alt="People at a &#34;town hall&#34; / Des gens à une assemblée" width="600" height="400"`) {
		t.Errorf("html = %s", both)
	}
	fr := render(versions, "fr", settings, "x", false, false, pic).HTML
	if !strings.Contains(fr, `alt="Des gens à une assemblée"`) {
		t.Errorf("french html = %s", fr)
	}
	// No description: decoration. A small picture is shown at its size.
	plain := render(versions, "en", settings, "x", false, false, &shownPicture{Width: 300, Height: 100, Alt: map[string]string{}}).HTML
	if !strings.Contains(plain, `alt="" width="300" height="100"`) {
		t.Errorf("html = %s", plain)
	}
	if strings.Contains(render(versions, "en", settings, "x", false, false, nil).HTML, "<img") {
		t.Error("a picture with no picture")
	}
	// The picture is never loaded from anywhere.
	if strings.Contains(both, `src="http`) {
		t.Error("a remote picture")
	}
}

func TestBytesWithAPicture(t *testing.T) {
	data := testJPEG(t, 40, 20)
	e := Email{
		From: "mail@example.test", FromName: "Example Office", To: "sam@example.test", Subject: "Town hall",
		Text: "Hello", HTML: `<p>Hello</p><img src="cid:picture@writ">`,
		Inline: []Inline{{ContentID: pictureCID, ContentType: "image/jpeg", Data: data}},
	}
	raw, err := e.Bytes(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	kind, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil || kind != "multipart/related" || params["type"] != "multipart/alternative" {
		t.Fatalf("content type = %q %v (%v)", kind, params, err)
	}
	r := multipart.NewReader(msg.Body, params["boundary"])
	first, err := r.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	altKind, altParams, _ := mime.ParseMediaType(first.Header.Get("Content-Type"))
	if altKind != "multipart/alternative" {
		t.Fatalf("first part = %q", altKind)
	}
	alt := multipart.NewReader(first, altParams["boundary"])
	var kinds []string
	for {
		p, err := alt.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		kinds = append(kinds, p.Header.Get("Content-Type"))
	}
	if len(kinds) != 2 || !strings.HasPrefix(kinds[0], "text/plain") || !strings.HasPrefix(kinds[1], "text/html") {
		t.Errorf("alternative parts = %v", kinds)
	}
	pic, err := r.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	if pic.Header.Get("Content-ID") != "<picture@writ>" || pic.Header.Get("Content-Type") != "image/jpeg" || pic.Header.Get("Content-Disposition") != "inline" {
		t.Errorf("picture headers = %v", pic.Header)
	}
	encoded, _ := io.ReadAll(pic)
	for _, line := range strings.Split(strings.TrimSpace(string(encoded)), "\r\n") {
		if len(line) > 76 {
			t.Fatalf("a base64 line of %d characters", len(line))
		}
	}
	got, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(string(encoded), "\r\n", ""))
	if err != nil || !bytes.Equal(got, data) {
		t.Errorf("the picture did not come through (%v)", err)
	}
	if _, err := r.NextPart(); err != io.EOF {
		t.Errorf("more parts: %v", err)
	}

	// Without pictures the message is as it was: multipart/alternative.
	e.Inline = nil
	raw, _ = e.Bytes(time.Now())
	msg, _ = mail.ReadMessage(bytes.NewReader(raw))
	if kind, _, _ := mime.ParseMediaType(msg.Header.Get("Content-Type")); kind != "multipart/alternative" {
		t.Errorf("content type without a picture = %q", kind)
	}
	// A content id cannot carry anything into the headers.
	e.Inline = []Inline{{ContentID: "a>\r\nBcc: x@example.test", ContentType: "image/jpeg", Data: data}}
	if _, err := e.Bytes(time.Now()); err == nil {
		t.Error("a bad content id was accepted")
	}
}

package cases

import (
	"strings"
	"testing"

	"github.com/Writ-HQ/writ/api/internal/oapi"
)

func ftyp(major string, compatible ...string) []byte {
	box := "ftyp" + major + "\x00\x00\x00\x00" + strings.Join(compatible, "")
	size := len(box) + 4
	return append([]byte{0, 0, 0, byte(size)}, box...) //nolint:gosec // a short test box
}

func TestSniffDocument(t *testing.T) {
	for name, tt := range map[string]struct {
		data []byte
		want string
	}{
		"a PDF":                      {[]byte("%PDF-1.7\n%âãÏÓ"), "application/pdf"},
		"a JPEG":                     {[]byte{0xFF, 0xD8, 0xFF, 0xE1, 0, 0}, "image/jpeg"},
		"a PNG":                      {[]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"), "image/png"},
		"an iPhone photo":            {ftyp("heic", "mif1", "heic"), "image/heic"},
		"a generic HEIF of HEVC":     {ftyp("mif1", "mif1", "heic"), "image/heic"},
		"an AVIF":                    {ftyp("avif", "mif1", "avif"), ""},
		"a generic AVIF":             {ftyp("mif1", "mif1", "avif"), ""},
		"an MP4 video":               {ftyp("isom", "isom", "mp42"), ""},
		"HTML":                       {[]byte("<!DOCTYPE html><script>"), ""},
		"a Word file":                {[]byte("PK\x03\x04\x14\x00\x06\x00"), ""},
		"an executable":              {[]byte("MZ\x90\x00\x03\x00"), ""},
		"a PDF inside HTML":          {[]byte(" %PDF-1.7"), ""},
		"a box larger than the file": {append([]byte{0, 0, 0x10, 0}, ftyp("mif1", "heic")[4:]...), ""},
		"nothing":                    {nil, ""},
	} {
		if got := sniffDocument(tt.data); got != tt.want {
			t.Errorf("%s: %q, want %q", name, got, tt.want)
		}
	}
}

func TestDownloadName(t *testing.T) {
	for _, tt := range []struct{ name, contentType, want string }{
		{"Hydro bill.pdf", "application/pdf", "Hydro-bill.pdf"},
		{"Facture d'Hydro – été.PDF", "application/pdf", "Facture-d-Hydro-ete.pdf"},
		{"Lettre à l’ARC", "application/pdf", "Lettre-a-l-ARC.pdf"},
		{"scan_0001.jpeg", "image/jpeg", "scan_0001.jpg"},
		{"scan.jpeg", "image/png", "scan.jpeg.png"},
		{"IMG_2041.HEIC", "image/heic", "IMG_2041.heic"},
		{`a"; b.png`, "image/png", "a-b.png"},
		{"../../etc/passwd", "application/pdf", "etc-passwd.pdf"},
		{"文件", "image/png", "document.png"},
		{strings.Repeat("x", 200), "application/pdf", strings.Repeat("x", 90) + ".pdf"},
	} {
		got := downloadName(tt.name, tt.contentType)
		if got != tt.want {
			t.Errorf("downloadName(%q) = %q, want %q", tt.name, got, tt.want)
		}
		if len(got) > 100 || strings.ContainsAny(got, `"/\ `) {
			t.Errorf("downloadName(%q) = %q is not a safe file name", tt.name, got)
		}
	}
}

func TestDocumentEnumsMatchTheContract(t *testing.T) {
	for _, s := range []oapi.CaseDocumentScanStatus{
		oapi.CaseDocumentScanStatusPending, oapi.CaseDocumentScanStatusClean, oapi.CaseDocumentScanStatusInfected,
		oapi.CaseDocumentScanStatusFailed, oapi.CaseDocumentScanStatusUnscanned,
	} {
		switch ScanStatus(s) {
		case ScanPending, ScanClean, ScanInfected, ScanFailed, ScanUnscanned:
		default:
			t.Errorf("scan status %s is not the service's", s)
		}
	}
	for _, ct := range []oapi.CaseDocumentContentType{
		oapi.CaseDocumentContentTypeApplicationpdf, oapi.CaseDocumentContentTypeImagejpeg,
		oapi.CaseDocumentContentTypeImagepng, oapi.CaseDocumentContentTypeImageheic,
	} {
		if downloadName("x", string(ct)) == "x." {
			t.Errorf("content type %s has no extension", ct)
		}
	}
	for _, a := range []oapi.CaseEventAction{oapi.DocumentAdded, oapi.DocumentDeleted} {
		if a == "" {
			t.Error("empty action")
		}
	}
}

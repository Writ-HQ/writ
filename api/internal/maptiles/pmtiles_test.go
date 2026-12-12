package maptiles

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// The specification's numbering: zoom 0 is tile 0, zoom 1 goes round its
// four tiles on the Hilbert curve, and so on.
func TestTileID(t *testing.T) {
	for _, tt := range []struct {
		z    uint8
		x, y uint32
		want uint64
	}{
		{0, 0, 0, 0},
		{1, 0, 0, 1}, {1, 0, 1, 2}, {1, 1, 1, 3}, {1, 1, 0, 4},
		{2, 0, 0, 5},
		{12, 3423, 1763, 19078479},
	} {
		if got := TileID(tt.z, tt.x, tt.y); got != tt.want {
			t.Errorf("TileID(%d, %d, %d) = %d, want %d", tt.z, tt.x, tt.y, got, tt.want)
		}
	}
}

// memory is a basemap file in memory that counts its reads.
type memory struct {
	b     []byte
	reads int
}

func (m *memory) ReadRange(_ context.Context, offset, length uint64) ([]byte, error) {
	m.reads++
	if offset >= uint64(len(m.b)) {
		return nil, nil
	}
	end := min(offset+length, uint64(len(m.b)))
	return m.b[offset:end], nil
}

func encodeDirectory(es []entry) []byte {
	var b []byte
	put := func(v uint64) { b = binary.AppendUvarint(b, v) }
	put(uint64(len(es)))
	var last uint64
	for _, e := range es {
		put(e.tileID - last)
		last = e.tileID
	}
	for _, e := range es {
		put(uint64(e.runLength))
	}
	for _, e := range es {
		put(uint64(e.length))
	}
	for i, e := range es {
		if i > 0 && e.offset == es[i-1].offset+uint64(es[i-1].length) {
			put(0)
		} else {
			put(e.offset + 1)
		}
	}
	return b
}

func gz(t *testing.T, b []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	if _, err := w.Write(b); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

type tile struct {
	z    uint8
	x, y uint32
	data string
	run  uint32 // tiles after it with the same data, by id
}

// build writes a PMTiles file of tiles. With leaves, the root directory
// points at two leaf directories that hold the entries.
func build(t *testing.T, tiles []tile, leaves bool, tileCompression Compression) []byte {
	t.Helper()
	var data []byte
	var entries []entry
	for _, tl := range tiles {
		run := tl.run
		if run == 0 {
			run = 1
		}
		entries = append(entries, entry{tileID: TileID(tl.z, tl.x, tl.y), offset: uint64(len(data)), length: uint32(len(tl.data)), runLength: run}) //nolint:gosec // test tiles are a few bytes
		data = append(data, tl.data...)
	}
	slices.SortFunc(entries, func(a, b entry) int { return cmp.Compare(a.tileID, b.tileID) })
	var root, leafBytes []byte
	if leaves {
		half := len(entries) / 2
		var rootEntries []entry
		for _, part := range [][]entry{entries[:half], entries[half:]} {
			dir := gz(t, encodeDirectory(part))
			rootEntries = append(rootEntries, entry{tileID: part[0].tileID, offset: uint64(len(leafBytes)), length: uint32(len(dir))}) //nolint:gosec // a test directory is a few bytes
			leafBytes = append(leafBytes, dir...)
		}
		root = gz(t, encodeDirectory(rootEntries))
	} else {
		root = gz(t, encodeDirectory(entries))
	}
	h := make([]byte, headerLength)
	copy(h, "PMTiles")
	h[7] = 3
	put := func(at int, v uint64) { binary.LittleEndian.PutUint64(h[at:], v) }
	rootOffset := uint64(headerLength)
	leavesOffset := rootOffset + uint64(len(root))
	tilesOffset := leavesOffset + uint64(len(leafBytes))
	put(8, rootOffset)
	put(16, uint64(len(root)))
	put(40, leavesOffset)
	put(48, uint64(len(leafBytes)))
	put(56, tilesOffset)
	put(64, uint64(len(data)))
	h[97], h[98], h[99] = byte(CompressionGzip), byte(tileCompression), tileTypeMVT
	h[100], h[101] = 0, 15
	out := append(h, root...)
	out = append(out, leafBytes...)
	return append(out, data...)
}

var sample = []tile{
	{z: 0, x: 0, y: 0, data: "world"},
	{z: 1, x: 0, y: 0, data: "north-west"},
	{z: 2, x: 0, y: 0, data: "ocean", run: 3},
	{z: 12, x: 1170, y: 1500, data: "a town"},
	{z: 14, x: 4681, y: 6000, data: "a street"},
}

func TestReader(t *testing.T) {
	for _, leaves := range []bool{false, true} {
		src := &memory{b: build(t, sample, leaves, CompressionGzip)}
		r, err := Open(t.Context(), src)
		if err != nil {
			t.Fatalf("leaves %v: %v", leaves, err)
		}
		for _, tt := range []struct {
			z    uint8
			x, y uint32
			want string
		}{
			{0, 0, 0, "world"},
			{1, 0, 0, "north-west"},
			{12, 1170, 1500, "a town"},
			{14, 4681, 6000, "a street"},
			{2, 0, 0, "ocean"},
		} {
			got, c, found, err := r.Tile(t.Context(), tt.z, tt.x, tt.y)
			if err != nil || !found || string(got) != tt.want || c != CompressionGzip {
				t.Errorf("leaves %v: tile %d/%d/%d = %q, %v, %v, %v; want %q", leaves, tt.z, tt.x, tt.y, got, c, found, err, tt.want)
			}
		}
		// The run: (2, 0, 0) and the two tiles after it on the curve
		// share its data; zoom 2's other tiles are missing.
		first := TileID(2, 0, 0)
		for x := range uint32(4) {
			for y := range uint32(4) {
				got, _, found, err := r.Tile(t.Context(), 2, x, y)
				id := TileID(2, x, y)
				inRun := id >= first && id < first+3
				if err != nil || found != inRun || (found && string(got) != "ocean") {
					t.Errorf("leaves %v: tile 2/%d/%d (id %d) = %q, %v, %v; in the run: %v", leaves, x, y, id, got, found, err, inRun)
				}
			}
		}
		type square struct {
			z    uint8
			x, y uint32
		}
		for _, missing := range []square{{1, 1, 1}, {12, 1, 1}, {15, 0, 0}, {16, 0, 0}, {3, 8, 0}} {
			if _, _, found, err := r.Tile(t.Context(), missing.z, missing.x, missing.y); found || err != nil {
				t.Errorf("leaves %v: tile %v found %v, %v", leaves, missing, found, err)
			}
		}
		if leaves {
			// A leaf directory read once is kept.
			before := src.reads
			if _, _, _, err := r.Tile(t.Context(), 12, 1170, 1500); err != nil {
				t.Fatal(err)
			}
			if src.reads != before+1 {
				t.Errorf("a second tile through a known leaf took %d reads, want 1 (the tile)", src.reads-before)
			}
		}
	}
}

func TestOpenRefusesWhatItCannotRead(t *testing.T) {
	good := build(t, sample, false, CompressionGzip)
	for name, b := range map[string][]byte{
		"empty":            {},
		"not PMTiles":      append([]byte("NotTile"), good[7:]...),
		"version 2":        append(append(slices.Clone(good[:7]), 2), good[8:]...),
		"brotli tiles":     build(t, sample, false, CompressionBrotli),
		"raster tiles":     func() []byte { b := slices.Clone(good); b[99] = 2; return b }(),
		"cut in the root":  good[:headerLength+3],
		"root past 16 KiB": func() []byte { b := slices.Clone(good); binary.LittleEndian.PutUint64(b[8:], firstRead); return b }(),
	} {
		if _, err := Open(t.Context(), &memory{b: b}); !errors.Is(err, ErrInvalidFile) {
			t.Errorf("%s: %v, want ErrInvalidFile", name, err)
		}
	}
}

func TestReaderRefusesATileOutsideTheFile(t *testing.T) {
	b := build(t, sample, false, CompressionGzip)
	// The tile data's length says less than the entries hold.
	binary.LittleEndian.PutUint64(b[64:], 3)
	r, err := Open(t.Context(), &memory{b: b})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := r.Tile(t.Context(), 12, 1170, 1500); !errors.Is(err, ErrInvalidFile) {
		t.Errorf("err = %v, want ErrInvalidFile", err)
	}
}

func TestHandler(t *testing.T) {
	ctx := t.Context()
	resp, err := NewHandler(nil).GetMapTile(ctx, oapi.GetMapTileRequestObject{Z: 0, X: 0, Y: 0})
	if _, ok := resp.(oapi.GetMapTile503JSONResponse); err != nil || !ok {
		t.Errorf("no basemap: %T, %v", resp, err)
	}
	h := NewHandler(NewBasemap(&memory{b: build(t, sample, true, CompressionGzip)}))
	for _, bad := range []oapi.GetMapTileRequestObject{{Z: 16}, {Z: -1}, {Z: 2, X: 4}, {Z: 2, Y: -1}} {
		if resp, err := h.GetMapTile(ctx, bad); err != nil {
			t.Errorf("%v: %v", bad, err)
		} else if _, ok := resp.(oapi.GetMapTile400JSONResponse); !ok {
			t.Errorf("%v: %T, want 400", bad, resp)
		}
	}
	if resp, err := h.GetMapTile(ctx, oapi.GetMapTileRequestObject{Z: 3, X: 7, Y: 7}); err != nil {
		t.Fatal(err)
	} else if _, ok := resp.(oapi.GetMapTile204Response); !ok {
		t.Errorf("missing tile: %T, want 204", resp)
	}
	resp, err = h.GetMapTile(ctx, oapi.GetMapTileRequestObject{Z: 12, X: 1170, Y: 1500})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	if err := resp.VisitGetMapTileResponse(rec); err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(rec.Body)
	if rec.Code != 200 || string(body) != "a town" || rec.Header().Get("Content-Encoding") != "gzip" ||
		rec.Header().Get("Cache-Control") != cacheControl || rec.Header().Get("Content-Type") != "application/vnd.mapbox-vector-tile" {
		t.Errorf("tile: %d %q %v", rec.Code, body, rec.Header())
	}
}

func TestFromEnv(t *testing.T) {
	env := func(kv ...string) func(string) string {
		m := map[string]string{}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return func(k string) string { return m[k] }
	}
	if b, err := FromEnv(t.Context(), env()); b != nil || err != nil {
		t.Errorf("nothing set: %v, %v", b, err)
	}
	for name, e := range map[string]func(string) string{
		"both":              env("MAP_TILES_FILE", "x.pmtiles", "MAP_TILES_BUCKET", "writ-tiles"),
		"key alone":         env("MAP_TILES_KEY", "basemap.pmtiles"),
		"region with file":  env("MAP_TILES_FILE", "x.pmtiles", "MAP_TILES_REGION", "ca-central-1"),
		"region outside":    env("MAP_TILES_BUCKET", "writ-tiles", "MAP_TILES_REGION", "us-east-1"),
		"bad bucket":        env("MAP_TILES_BUCKET", "Writ Tiles"),
		"file that is none": env("MAP_TILES_FILE", t.TempDir()+"/none.pmtiles"),
	} {
		if _, err := FromEnv(t.Context(), e); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

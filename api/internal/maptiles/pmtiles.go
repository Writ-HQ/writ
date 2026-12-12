// Package maptiles serves the basemap the map page draws under people and
// ridings (decision 0075): vector tiles of OpenStreetMap data in one
// PMTiles file, kept in a private S3 bucket (or a local file in
// development) and read a range at a time. The tiles hold no workspace's
// data, so the endpoint is public.
//
// The reader follows the PMTiles version 3 specification
// (https://github.com/protomaps/PMTiles/blob/main/spec/v3/spec.md): a
// 127-byte header, a root directory in the first 16 KiB, leaf
// directories, then the tiles. It reads only what one tile needs and
// keeps the header, the root directory and recent leaf directories in
// memory.
package maptiles

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"sort"
	"sync"
)

// Compression is how the file compresses its directories or tiles.
type Compression uint8

// The compressions the specification names. Writ reads none and gzip,
// which is what the Protomaps basemap uses.
const (
	CompressionUnknown Compression = 0
	CompressionNone    Compression = 1
	CompressionGzip    Compression = 2
	CompressionBrotli  Compression = 3
	CompressionZstd    Compression = 4
)

// tileTypeMVT is Mapbox Vector Tiles, the only kind the map draws.
const tileTypeMVT = 1

const (
	headerLength = 127
	// firstRead is where the specification promises the header and the
	// root directory fit.
	firstRead = 16384
	// MaxZoom is the deepest zoom a tile is asked for. The basemap stops
	// at 15; the map draws closer zooms from those tiles.
	MaxZoom = 15
	// maxDepth is how many directories deep a tile may be: the root and
	// leaves.
	maxDepth = 4
	// Limits on what one read may be, so that a damaged file cannot make
	// the API read or unpack gigabytes.
	maxTileBytes      = 8 << 20
	maxDirectoryBytes = 32 << 20
	// leafCache is how many leaf directories are kept in memory.
	leafCache = 256
)

// Source reads byte ranges of the basemap file.
type Source interface {
	// ReadRange returns length bytes from offset, or fewer at the end of
	// the file.
	ReadRange(ctx context.Context, offset, length uint64) ([]byte, error)
}

// ErrInvalidFile means the file is not a PMTiles version 3 file of vector
// tiles that Writ can read.
var ErrInvalidFile = errors.New("maptiles: not a PMTiles v3 file of vector tiles compressed with gzip or not at all")

type header struct {
	rootOffset, rootLength     uint64
	leavesOffset, leavesLength uint64
	tilesOffset, tilesLength   uint64
	internalCompression        Compression
	tileCompression            Compression
	tileType                   uint8
	minZoom, maxZoom           uint8
}

func parseHeader(b []byte) (header, error) {
	if len(b) < headerLength || string(b[:7]) != "PMTiles" || b[7] != 3 {
		return header{}, ErrInvalidFile
	}
	u := func(at int) uint64 { return binary.LittleEndian.Uint64(b[at : at+8]) }
	h := header{
		rootOffset: u(8), rootLength: u(16),
		leavesOffset: u(40), leavesLength: u(48),
		tilesOffset: u(56), tilesLength: u(64),
		internalCompression: Compression(b[97]), tileCompression: Compression(b[98]), tileType: b[99],
		minZoom: b[100], maxZoom: b[101],
	}
	readable := func(c Compression) bool { return c == CompressionNone || c == CompressionGzip }
	if h.tileType != tileTypeMVT || !readable(h.internalCompression) || !readable(h.tileCompression) ||
		h.rootOffset+h.rootLength > firstRead {
		return header{}, ErrInvalidFile
	}
	return h, nil
}

type entry struct {
	tileID    uint64
	offset    uint64
	length    uint32
	runLength uint32
}

// decodeDirectory reads a directory once it is uncompressed.
func decodeDirectory(b []byte) ([]entry, error) {
	r := bytes.NewReader(b)
	n, err := binary.ReadUvarint(r)
	// Each entry takes at least four bytes, one for each of its numbers.
	if err != nil || n > uint64(len(b))/4+1 {
		return nil, ErrInvalidFile
	}
	entries := make([]entry, n)
	next := func() (uint64, error) {
		v, err := binary.ReadUvarint(r)
		if err != nil {
			return 0, ErrInvalidFile
		}
		return v, nil
	}
	var id uint64
	for i := range entries {
		v, err := next()
		if err != nil {
			return nil, err
		}
		id += v
		entries[i].tileID = id
	}
	for i := range entries {
		v, err := next()
		if err != nil || v > 1<<32-1 {
			return nil, ErrInvalidFile
		}
		entries[i].runLength = uint32(v)
	}
	for i := range entries {
		v, err := next()
		if err != nil || v > 1<<32-1 {
			return nil, ErrInvalidFile
		}
		entries[i].length = uint32(v)
	}
	for i := range entries {
		v, err := next()
		if err != nil {
			return nil, err
		}
		// 0 means "right after the entry before".
		if v == 0 && i > 0 {
			entries[i].offset = entries[i-1].offset + uint64(entries[i-1].length)
		} else {
			entries[i].offset = v - 1
		}
	}
	return entries, nil
}

// findTile returns the entry that holds id: a run of tiles that includes
// it, or a leaf directory (runLength 0) to look in.
func findTile(entries []entry, id uint64) (entry, bool) {
	i := sort.Search(len(entries), func(i int) bool { return entries[i].tileID > id }) - 1
	if i < 0 {
		return entry{}, false
	}
	e := entries[i]
	if e.runLength == 0 || id-e.tileID < uint64(e.runLength) {
		return e, true
	}
	return entry{}, false
}

// TileID numbers a tile as the specification does: every tile of the
// zooms above, then the tile's place on a Hilbert curve across its zoom.
func TileID(z uint8, x, y uint32) uint64 {
	var base uint64
	for i := uint8(0); i < z; i++ {
		base += uint64(1) << (2 * i)
	}
	n := uint64(1) << z
	tx, ty := uint64(x), uint64(y)
	var d uint64
	for s := n / 2; s > 0; s /= 2 {
		var rx, ry uint64
		if tx&s > 0 {
			rx = 1
		}
		if ty&s > 0 {
			ry = 1
		}
		d += s * s * ((3 * rx) ^ ry)
		if ry == 0 {
			if rx == 1 {
				tx, ty = n-1-tx, n-1-ty
			}
			tx, ty = ty, tx
		}
	}
	return base + d
}

func uncompress(b []byte, c Compression, limit int64) ([]byte, error) {
	if c == CompressionNone {
		return b, nil
	}
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, ErrInvalidFile
	}
	defer zr.Close() //nolint:errcheck // reading from memory
	out, err := io.ReadAll(io.LimitReader(zr, limit+1))
	if err != nil || int64(len(out)) > limit {
		return nil, ErrInvalidFile
	}
	return out, nil
}

// Reader finds tiles in one PMTiles file.
type Reader struct {
	src    Source
	header header
	root   []entry

	mu     sync.Mutex
	leaves map[uint64][]entry
	order  []uint64
}

// Open reads the file's header and root directory.
func Open(ctx context.Context, src Source) (*Reader, error) {
	b, err := src.ReadRange(ctx, 0, firstRead)
	if err != nil {
		return nil, fmt.Errorf("maptiles: reading the header: %w", err)
	}
	h, err := parseHeader(b)
	if err != nil {
		return nil, err
	}
	if uint64(len(b)) < h.rootOffset+h.rootLength {
		return nil, ErrInvalidFile
	}
	raw, err := uncompress(b[h.rootOffset:h.rootOffset+h.rootLength], h.internalCompression, maxDirectoryBytes)
	if err != nil {
		return nil, err
	}
	root, err := decodeDirectory(raw)
	if err != nil {
		return nil, err
	}
	return &Reader{src: src, header: h, root: root, leaves: map[uint64][]entry{}}, nil
}

// Tile returns a tile as the file keeps it, compressed as Compression
// says; found is false where the file has none.
func (r *Reader) Tile(ctx context.Context, z uint8, x, y uint32) (data []byte, compression Compression, found bool, err error) {
	if z > MaxZoom || uint64(x) >= uint64(1)<<z || uint64(y) >= uint64(1)<<z {
		return nil, 0, false, nil
	}
	if z < r.header.minZoom || z > r.header.maxZoom {
		return nil, 0, false, nil
	}
	id := TileID(z, x, y)
	entries := r.root
	for range maxDepth {
		e, ok := findTile(entries, id)
		if !ok {
			return nil, 0, false, nil
		}
		if e.runLength > 0 {
			if e.length > maxTileBytes || e.offset+uint64(e.length) > r.header.tilesLength {
				return nil, 0, false, ErrInvalidFile
			}
			data, err := r.read(ctx, r.header.tilesOffset+e.offset, uint64(e.length))
			if err != nil {
				return nil, 0, false, err
			}
			return data, r.header.tileCompression, true, nil
		}
		if entries, err = r.leaf(ctx, e); err != nil {
			return nil, 0, false, err
		}
	}
	return nil, 0, false, ErrInvalidFile
}

func (r *Reader) read(ctx context.Context, offset, length uint64) ([]byte, error) {
	b, err := r.src.ReadRange(ctx, offset, length)
	if err != nil {
		return nil, fmt.Errorf("maptiles: reading %d bytes at %d: %w", length, offset, err)
	}
	if uint64(len(b)) != length {
		return nil, ErrInvalidFile
	}
	return b, nil
}

func (r *Reader) leaf(ctx context.Context, e entry) ([]entry, error) {
	if e.length > maxDirectoryBytes || e.offset+uint64(e.length) > r.header.leavesLength {
		return nil, ErrInvalidFile
	}
	offset := r.header.leavesOffset + e.offset
	r.mu.Lock()
	cached, ok := r.leaves[offset]
	r.mu.Unlock()
	if ok {
		return cached, nil
	}
	b, err := r.read(ctx, offset, uint64(e.length))
	if err != nil {
		return nil, err
	}
	raw, err := uncompress(b, r.header.internalCompression, maxDirectoryBytes)
	if err != nil {
		return nil, err
	}
	entries, err := decodeDirectory(raw)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.leaves[offset]; !ok {
		if len(r.order) >= leafCache {
			delete(r.leaves, r.order[0])
			r.order = r.order[1:]
		}
		r.leaves[offset] = entries
		r.order = append(r.order, offset)
	}
	return entries, nil
}

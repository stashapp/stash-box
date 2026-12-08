// Package mihamming implements exact multi-index Hamming search over 64-bit fingerprints.
package mihamming

import "math/bits"

type Entry struct {
	Hash int64
	ID   int
}

type layout struct {
	widths []uint
	wide   bool
}

func layoutForDistance(distance int) layout {
	switch {
	case distance > 0 && distance <= 2:
		return layout{widths: []uint{16, 16, 16, 16}}
	case distance > 4:
		// At radius eight the first three chunks also probe one-bit neighbors.
		// Give them more bits to keep those extra posting lists selective.
		return layout{widths: []uint{12, 12, 12, 10, 9, 9}, wide: true}
	default:
		// Also used by clustering when fuzzy scene lookup is disabled.
		return layout{widths: []uint{13, 13, 13, 13, 12}}
	}
}

type posting interface{ uint32 | uint64 }

type shardIndex interface {
	Matches([]Entry, int64, int) []Entry
	Len() int
}

type chunk[P posting] struct {
	signatureRotation int
	width             uint
	shift             uint
	mask              uint64
	offsets           []uint32
	postings          []P
}

type index[P posting] struct {
	rowBits uint
	rowMask uint32
	entries []Entry
	chunks  []chunk[P]
}

// build takes ownership of entries. The returned index is immutable.
func build(entries []Entry, l layout) shardIndex {
	if l.wide {
		return buildIndex[uint64](entries, l)
	}
	return buildIndex[uint32](entries, l)
}

func (idx *index[P]) Len() int { return len(idx.entries) }

func buildIndex[P posting](entries []Entry, l layout) *index[P] {
	rowBits := uint(bits.Len(uint(max(0, len(entries)-1))))
	idx := &index[P]{chunks: make([]chunk[P], len(l.widths)), entries: entries, rowBits: rowBits, rowMask: 1<<rowBits - 1}
	var shift uint
	for i, width := range l.widths {
		c := &idx.chunks[i]
		c.width = width
		c.shift, c.mask = shift, 1<<width-1
		if l.wide {
			c.signatureRotation = -int(shift + width)
		}
		shift += width
		c.offsets = make([]uint32, 1<<width+1)
		for _, e := range entries {
			c.offsets[c.key(e.Hash)+1]++
		}
		for j := 1; j < len(c.offsets); j++ {
			c.offsets[j] += c.offsets[j-1]
		}
		cursor := append([]uint32(nil), c.offsets...)
		c.postings = make([]P, len(entries))
		for j, e := range entries {
			k := c.key(e.Hash)
			// Pack a hash signature above the row position.
			// This rejects distant candidates before fetching the full entry.
			signature := c.signature(e.Hash, rowBits)
			c.postings[cursor[k]] = signature | P(j)
			cursor[k]++
		}
	}
	return idx
}

func (c *chunk[P]) signature(h int64, rowBits uint) P {
	if uint64(^P(0)) == 1<<32-1 {
		// XOR disjoint groups of input bits into the available signature.
		// Flipping one hash bit flips one parity bit, so signature distance
		// is always a lower bound on the full Hamming distance.
		width := 32 - rowBits
		x := uint64(h)
		x ^= x >> width
		x ^= x >> (2 * width)
		x ^= x >> (4 * width)
		return P(x) << rowBits
	}
	return P(bits.RotateLeft64(uint64(h), c.signatureRotation)) << rowBits
}

func (c *chunk[P]) key(h int64) uint64 { return uint64(h) >> c.shift & c.mask }

// firstProbe reports whether earlier chunks all missed this entry.
func (idx *index[P]) firstProbe(diff uint64, chunkIndex, oneBitChunks int) bool {
	for i := 0; i < chunkIndex; i++ {
		c := &idx.chunks[i]
		local := diff >> c.shift & c.mask
		if local == 0 || (i < oneBitChunks && local&(local-1) == 0) {
			return false
		}
	}
	return true
}

// Matches appends each matching entry exactly once.
func (idx *index[P]) Matches(dst []Entry, target int64, radius int) []Entry {
	if radius < 0 {
		return dst
	}
	if radius >= 2*len(idx.chunks) {
		for _, e := range idx.entries {
			if bits.OnesCount64(uint64(e.Hash^target)) <= radius {
				dst = append(dst, e)
			}
		}
		return dst
	}
	// Allocate local distances so missing every bucket requires at least
	// radius+1 differing bits across the disjoint chunks.
	n := min(radius+1, len(idx.chunks))
	oneBitChunks := radius + 1 - n
	for i, c := range idx.chunks[:n] {
		key := c.key(target)
		signature := c.signature(target, idx.rowBits)
		probe := func(k uint64) {
			for _, posting := range c.postings[c.offsets[k]:c.offsets[k+1]] {
				if bits.OnesCount64(uint64((signature^posting)&^P(idx.rowMask))) > radius {
					continue
				}
				e := idx.entries[posting&P(idx.rowMask)]
				diff := uint64(e.Hash ^ target)
				if bits.OnesCount64(diff) > radius {
					continue
				}
				if idx.firstProbe(diff, i, oneBitChunks) {
					dst = append(dst, e)
				}
			}
		}
		probe(key)
		if i < oneBitChunks {
			for bit := range c.width {
				probe(key ^ (1 << bit))
			}
		}
	}
	return dst
}

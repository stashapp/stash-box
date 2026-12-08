package mihamming

import (
	"math/bits"
	"math/rand/v2"
	"slices"
	"testing"
)

func TestMatchesAgainstScan(t *testing.T) {
	rng := rand.New(rand.NewPCG(11, 23))
	var entries []Entry
	for i := range 2048 {
		// Populate every Hamming shell, including repeated hashes and sign bits.
		positions := rng.Perm(64)
		var h uint64
		for _, p := range positions[:i%65] {
			h |= 1 << p
		}
		entries = append(entries, Entry{ID: i, Hash: int64(h)})
	}
	for _, distance := range []int{2, 4, 6, 8} {
		index := build(entries, layoutForDistance(distance))
		for _, target := range []int64{0, -1, 1, -1 << 63, entries[1000].Hash} {
			for radius := -1; radius <= 65; radius++ {
				var want, got []int
				for _, e := range entries {
					if bits.OnesCount64(uint64(target^e.Hash)) <= radius {
						want = append(want, e.ID)
					}
				}
				for _, e := range index.Matches(nil, target, radius) {
					got = append(got, e.ID)
				}
				slices.Sort(got)
				if !slices.Equal(got, want) {
					t.Fatalf("distance %d target %x radius %d: got %d matches, want %d", distance, target, radius, len(got), len(want))
				}
			}
		}
	}
}

// Every single-bit change must survive the fold as at most one signature bit
// so that the compact posting filter can never reject a valid neighbor.
func TestCompactSignatureBitDistance(t *testing.T) {
	var c chunk[uint32]
	for rowBits := uint(0); rowBits <= shardBits; rowBits++ {
		for bit := range 64 {
			h := int64(uint64(1) << bit)
			if bits.OnesCount32(c.signature(h, rowBits)) != 1 {
				t.Fatalf("rowBits %d, bit %d: expected one changed parity bit", rowBits, bit)
			}
		}
	}
}

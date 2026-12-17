package search

import (
	"cmp"
	"container/heap"
	"encoding/binary"
	"math"
	"math/bits"
	"slices"
	"strings"
	"sync"

	"github.com/agnivade/levenshtein"
	"github.com/gofrs/uuid"
)

type Kind string

const (
	Scene     Kind = "scene"
	Performer Kind = "performer"
	Studio    Kind = "studio"
	Tag       Kind = "tag"
)

type Document struct {
	ID     uuid.UUID
	Fields []string
	Gender string
}
type posting struct {
	doc    uint32
	weight float32
}

// Each block holds the reverse word lists for consecutive startup scene slots.
const scenesPerTermBlock = 1024

type termBlock struct {
	data    []byte
	offsets []int
}
type documentMetadata struct {
	phrases []string
	gender  string
}
type fieldStats struct{ documents [8]uint32 }
type sceneStats struct {
	frequencies []fieldStats
	lengths     [][8]uint16
	total       [8]uint64
	documents   int
	ready       bool
}
type score struct {
	coverage uint32
	weight   float32
}
type scratch struct {
	scores  []score
	touched []uint32
}
type index struct {
	scene       sceneStats
	scratch     sync.Pool
	words       map[string]uint32
	posts       [][]posting
	docs        []uuid.UUID
	terms       [][]uint32
	packed      []termBlock
	editedTerms map[uuid.UUID][]uint32
	metadata    []documentMetadata
	ids         map[uuid.UUID]uint32
	free        []uint32
}

func newIndex() *index { return &index{words: map[string]uint32{}, ids: map[uuid.UUID]uint32{}} }
func tokens(s string) []string {
	var out []string
	unicodeWords(s, math.MaxInt, func(w string) { out = append(out, w) })
	return out
}
func position(ps []posting, d uint32) (int, bool) {
	return slices.BinarySearchFunc(ps, d, func(p posting, v uint32) int { return cmp.Compare(p.doc, v) })
}
func (x *index) remove(id uuid.UUID) {
	d, ok := x.ids[id]
	if !ok {
		return
	}
	removePosting := func(w uint32) {
		ps := x.posts[w]
		at, _ := position(ps, d)
		x.posts[w] = slices.Delete(ps, at, at+1)
	}
	if !x.scene.ready {
		for _, w := range x.terms[d] {
			removePosting(w)
		}
		x.terms[d] = nil
	} else if terms, edited := x.editedTerms[id]; edited {
		for _, w := range terms {
			removePosting(w)
		}
		delete(x.editedTerms, id)
	} else {
		block := &x.packed[d/scenesPerTermBlock]
		i := d % scenesPerTermBlock
		data := block.data[block.offsets[i]:block.offsets[i+1]]
		var w uint32
		for len(data) > 0 {
			delta, n := binary.Uvarint(data)
			w += uint32(delta)
			removePosting(w)
			data = data[n:]
		}
	}
	delete(x.ids, id)
	x.docs[d] = uuid.Nil
	if int(d) < len(x.metadata) {
		x.metadata[d] = documentMetadata{}
	}
	x.free = append(x.free, d)
}
func (x *index) add(kind Kind, v Document) {
	x.remove(v.ID)
	d := uint32(len(x.docs))
	if n := len(x.free); n > 0 {
		d = x.free[n-1]
		x.free = x.free[:n-1]
	} else {
		x.docs = append(x.docs, uuid.Nil)
	}
	metadata := documentMetadata{gender: v.Gender}
	// During the scene build, record which fields contain each word. finishScenes
	// replaces these eight-bit masks with weights after all field counts are known.
	weights := map[uint32]float32{}
	var lengths [8]uint16
	for col, field := range v.Fields {
		ws := tokens(field)
		if kind == Scene {
			lengths[col] = uint16(min(len(ws), math.MaxUint16))
			if !x.scene.ready {
				x.scene.total[col] += uint64(len(ws))
			}
		}
		if kind == Performer || kind == Tag {
			metadata.phrases = append(metadata.phrases, " "+strings.Join(ws, " ")+" ")
		}
		weight := float32(1)
		if kind == Studio && col == 0 {
			weight = 2
		}
		for _, w := range ws {
			id, ok := x.words[w]
			if !ok {
				id = uint32(len(x.posts))
				x.words[strings.Clone(w)] = id
				x.posts = append(x.posts, nil)
			}
			if kind == Scene {
				weights[id] = float32(uint8(weights[id]) | 1<<col)
			} else {
				weights[id] = max(weight, weights[id])
			}
		}
	}
	if kind == Scene && !x.scene.ready {
		x.scene.documents++
		x.scene.lengths = append(x.scene.lengths, lengths)
		for len(x.scene.frequencies) < len(x.posts) {
			x.scene.frequencies = append(x.scene.frequencies, fieldStats{})
		}
	}
	terms := make([]uint32, 0, len(weights))
	for w, v := range weights {
		if kind == Scene {
			mask := uint8(v)
			if x.scene.ready {
				v = x.scene.weight(w, mask, lengths)
			} else {
				for m := mask; m != 0; m &= m - 1 {
					x.scene.frequencies[w].documents[bits.TrailingZeros8(m)]++
				}
			}
		}
		ps := x.posts[w]
		at := len(ps)
		if at > 0 && ps[at-1].doc > d {
			at, _ = position(ps, d)
		}
		x.posts[w] = slices.Insert(ps, at, posting{d, v})
		terms = append(terms, w)
	}
	x.docs[d] = v.ID
	switch {
	case x.scene.ready:
		x.editedTerms[v.ID] = terms
	case int(d) == len(x.terms):
		x.terms = append(x.terms, terms)
	default:
		x.terms[d] = terms
	}
	if kind == Performer || kind == Tag {
		if int(d) == len(x.metadata) {
			x.metadata = append(x.metadata, metadata)
		} else {
			x.metadata[d] = metadata
		}
	}
	x.ids[v.ID] = d
}

// Freeze corpus-wide ranking statistics at rebuild. Edits use the same scale as existing postings.
func (s *sceneStats) weight(w uint32, mask uint8, lengths [8]uint16) float32 {
	var best float32
	for m := mask; m != 0; m &= m - 1 {
		col := bits.TrailingZeros8(m)
		df := float64(1)
		if int(w) < len(s.frequencies) {
			df = float64(s.frequencies[w].documents[col])
		}
		n := float64(max(1, s.documents))
		idf := math.Log1p((n - df + .5) / (df + .5))
		norm := 1.0
		if col == 3 {
			idf *= 2
		}
		if col != 3 && col != 5 && col != 7 {
			relative := float64(lengths[col]) * n / float64(max(s.total[col], 1))
			norm = 2.2 / (1 + 1.2*(.25+.75*relative))
		}
		best = max(best, float32(idf*norm))
	}
	return best
}
func (x *index) finishScenes() {
	for w, ps := range x.posts {
		for i, p := range ps {
			ps[i].weight = x.scene.weight(uint32(w), uint8(p.weight), x.scene.lengths[p.doc])
		}
		// Reclaim bulk-load growth capacity on large lists. Leave room for edits.
		spare := max(16, len(ps)/32)
		if cap(ps)-len(ps) > 2*spare {
			compact := make([]posting, len(ps), len(ps)+spare)
			copy(compact, ps)
			x.posts[w] = compact
		}
	}
	x.scene.lengths = nil
	// Only edits need these lists. Pack the startup snapshot once and let
	// subsequent versions use ordinary slices that the GC can reclaim.
	for docs := range slices.Chunk(x.terms, scenesPerTermBlock) {
		block := termBlock{offsets: make([]int, len(docs)+1)}
		for i, terms := range docs {
			slices.Sort(terms)
			var prev uint32
			for _, w := range terms {
				block.data = binary.AppendUvarint(block.data, uint64(w-prev))
				prev = w
			}
			block.offsets[i+1] = len(block.data)
		}
		x.packed = append(x.packed, block)
	}
	x.terms = nil
	x.editedTerms = make(map[uuid.UUID][]uint32)
	x.scene.ready = true
}

type Result struct {
	IDs     []uuid.UUID
	Count   int
	Genders map[string]int
}

func (x *index) strict(term string) []uuid.UUID {
	var lists [][]posting
	for _, w := range tokens(term) {
		id, ok := x.words[w]
		if !ok {
			return nil
		}
		lists = append(lists, x.posts[id])
	}
	if len(lists) == 0 {
		return nil
	}
	slices.SortFunc(lists, func(a, b []posting) int { return cmp.Compare(len(a), len(b)) })
	var ids []uuid.UUID
outer:
	for _, p := range lists[0] {
		for _, other := range lists[1:] {
			if _, ok := position(other, p.doc); !ok {
				continue outer
			}
		}
		ids = append(ids, x.docs[p.doc])
	}
	return ids
}

type hit struct {
	id       uuid.UUID
	coverage int
	weight   float64
}

func compare(a, b hit) int {
	if n := cmp.Compare(b.coverage, a.coverage); n != 0 {
		return n
	}
	if n := cmp.Compare(b.weight, a.weight); n != 0 {
		return n
	}
	return slices.Compare(a.id[:], b.id[:])
}

type hits []hit

func (h hits) Len() int           { return len(h) }
func (h hits) Less(i, j int) bool { return compare(h[i], h[j]) > 0 }
func (h hits) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *hits) Push(v any)        { *h = append(*h, v.(hit)) }
func (h *hits) Pop() any          { n := len(*h) - 1; v := (*h)[n]; *h = (*h)[:n]; return v }
func fuzzy(w, term string) bool {
	if strings.HasPrefix(w, term) {
		return true
	}
	letters := []rune(w)
	n := len([]rune(term))
	for k := max(1, n-1); k <= min(n+1, len(letters)); k++ {
		if levenshtein.ComputeDistance(string(letters[:k]), term) <= 1 {
			return true
		}
	}
	return false
}

// A word found only in aliases counts toward coverage and weight only when
// a single alias contains the entire query phrase.
func performerWordMatches(fields []string, word, phrase string) bool {
	if len(fields) <= 2 || strings.Contains(fields[0], word) || strings.Contains(fields[1], word) {
		return true
	}
	for _, alias := range fields[2:] {
		if strings.Contains(alias, phrase) {
			return true
		}
	}
	return false
}

func tagScore(fields, words []string) int {
	best := 0
fieldLoop:
	for _, field := range fields {
		score := 1
		for _, q := range words {
			matched := false
			for w := range strings.FieldsSeq(field) {
				if w == q {
					score++
					matched = true
					break
				}
				if fuzzy(w, q) {
					matched = true
				}
			}
			if !matched {
				continue fieldLoop
			}
		}
		best = max(best, score)
	}
	return best
}

func (x *index) ranked(kind Kind, term string, limit, offset int, gender *string) Result {
	if kind == Scene {
		term = expandFilenameWords(term)
	}
	ws := tokens(term)
	phrase := " " + strings.Join(ws, " ") + " "
	buf, _ := x.scratch.Get().(*scratch)
	if buf == nil {
		buf = &scratch{}
	}
	if cap(buf.scores) < len(x.docs) {
		// Leave room for newly indexed scenes between requests.
		buf.scores = make([]score, len(x.docs), len(x.docs)+len(x.docs)/64)
	} else {
		buf.scores = buf.scores[:len(x.docs)]
	}
	defer func() {
		for _, d := range buf.touched {
			buf.scores[d] = score{}
		}
		buf.touched = buf.touched[:0]
		x.scratch.Put(buf)
	}()
	scores := buf.scores
	checkAliases := kind == Performer && len(ws) > 1
	seen := map[string]bool{}
	for _, w := range ws {
		if seen[w] {
			continue
		}
		seen[w] = true
		id, ok := x.words[w]
		if kind == Tag {
			for name, j := range x.words {
				if fuzzy(name, w) {
					for _, p := range x.posts[j] {
						if scores[p.doc].coverage == 0 {
							buf.touched = append(buf.touched, p.doc)
							scores[p.doc].coverage = 1
						}
					}
				}
			}
			continue
		}
		if !ok {
			continue
		}
		ps := x.posts[id]
		idf := math.Log1p((float64(len(x.ids)-len(ps)) + .5) / (float64(len(ps)) + .5))
		var paddedWord string
		if checkAliases {
			paddedWord = " " + w + " "
		}
		for _, p := range ps {
			if checkAliases && !performerWordMatches(x.metadata[p.doc].phrases, paddedWord, phrase) {
				continue
			}
			v := &scores[p.doc]
			if v.coverage == 0 {
				buf.touched = append(buf.touched, p.doc)
			}
			v.coverage++
			if kind == Scene {
				v.weight += p.weight
			} else {
				v.weight += float32(idf) * p.weight
			}
		}
	}
	var top hits
	r := Result{Genders: map[string]int{}}
	offset = max(0, offset)
	size := offset + min(max(limit, 0), len(buf.touched))
	if size < offset {
		size = len(buf.touched)
	}
	for _, d := range buf.touched {
		sc := scores[d]
		if kind == Scene && size > 0 && len(top) == size && (int(sc.coverage) < top[0].coverage || int(sc.coverage) == top[0].coverage && float64(sc.weight) < top[0].weight) {
			r.Count++
			continue
		}
		v := hit{coverage: int(sc.coverage), weight: float64(sc.weight)}
		v.id = x.docs[d]
		var metadata documentMetadata
		if kind == Performer || kind == Tag {
			metadata = x.metadata[d]
		}
		if gender != nil && metadata.gender != *gender {
			continue
		}
		if kind == Performer && strings.Contains(metadata.phrases[0], phrase) {
			v.weight += 10
		}
		if kind == Tag {
			v.coverage = tagScore(metadata.phrases, ws)
			if v.coverage == 0 {
				continue
			}
		}
		r.Count++
		if metadata.gender != "" {
			r.Genders[metadata.gender]++
		}
		if size == 0 {
			continue
		}
		if len(top) < size {
			heap.Push(&top, v)
		} else if compare(v, top[0]) < 0 {
			top[0] = v
			heap.Fix(&top, 0)
		}
	}
	slices.SortFunc(top, compare)
	for _, v := range top[min(offset, len(top)):] {
		r.IDs = append(r.IDs, v.id)
	}
	return r
}

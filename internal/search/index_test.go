package search

import (
	"encoding/binary"
	"fmt"
	"slices"
	"testing"

	"github.com/gofrs/uuid"
)

func TestPackedSceneEdits(t *testing.T) {
	x := newIndex()
	sceneID := func(i int) (id uuid.UUID) {
		binary.BigEndian.PutUint32(id[12:], uint32(i+1))
		return id
	}
	add := func(i int, title string) {
		x.add(Scene, Document{ID: sceneID(i), Fields: []string{title}})
	}
	check := func(word string, want ...uuid.UUID) {
		t.Helper()
		if got := x.strict(word); !slices.Equal(got, want) {
			t.Fatalf("%s: got %v, want %v", word, got, want)
		}
	}
	for i := range scenesPerTermBlock + 1 {
		add(i, fmt.Sprintf("shared title%d", i))
	}
	x.finishScenes()
	last := scenesPerTermBlock
	add(last, "firstedit")
	check(fmt.Sprintf("title%d", last))
	add(last, "")
	check("firstedit")
	x.remove(sceneID(last))
	add(last+1, "replacement")
	check("replacement", sceneID(last+1))
	x.remove(sceneID(last + 1))
	check("replacement")
	check(fmt.Sprintf("title%d", last-1), sceneID(last-1))
	if len(x.editedTerms) != 0 || len(x.strict("shared")) != last {
		t.Fatal("scene removal left stale terms or changed another scene's postings")
	}
}

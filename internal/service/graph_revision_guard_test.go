package service

import (
	"reflect"
	"strings"
	"testing"
)

func TestGraphUnlinkAtRevisionRejectsStaleSelection(t *testing.T) {
	path, repo, ids := graphFixture(t)
	images := &ImageService{}
	if err := images.LinkSource(path, ids[0], ids[1]); err != nil {
		t.Fatal(err)
	}
	before := layoutSnapshot(t, images, path)
	edgeID := before.Relationships[0].ID
	// A direct writer changes layout without changing the target edge.
	if _, err := repo.DB.Exec("UPDATE images SET canvas_x = 20, canvas_y = 30 WHERE id = ?", ids[0]); err != nil {
		t.Fatal(err)
	}
	current := layoutSnapshot(t, images, path)
	cursor, err := repo.UndoCursor()
	if err != nil {
		t.Fatal(err)
	}
	if err := images.UnlinkSourcesAtRevision(path, []int64{edgeID}, before.Revision); err == nil || !strings.Contains(err.Error(), "stale layout revision") {
		t.Fatalf("unlink with stale revision: %v", err)
	}
	if after := layoutSnapshot(t, images, path); !reflect.DeepEqual(current, after) {
		t.Fatalf("rejected unlink changed the layout: before=%+v after=%+v", current, after)
	}
	if got, err := repo.UndoCursor(); err != nil || got != cursor {
		t.Fatalf("rejected unlink updated the undo cursor: %d, %v; want %d", got, err, cursor)
	}
}

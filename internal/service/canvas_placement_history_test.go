package service

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestPlaceImagesAtRevisionPreservesGridAndExactHistory(t *testing.T) {
	path, repo, ids := graphFixture(t)
	for i := len(ids); i < 8; i++ {
		file := filepath.Join(path, fmt.Sprintf("%d.png", i))
		if err := os.WriteFile(file, []byte("fixture"), 0o600); err != nil {
			t.Fatal(err)
		}
		row, err := repo.DB.Exec(`INSERT INTO images (file_path) VALUES (?)`, file)
		if err != nil {
			t.Fatal(err)
		}
		id, err := row.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	s := &ImageService{}
	alreadyPlaced := rect(ids[0], 40, 25, 150, 125)
	customSize := rect(ids[1], 0, 0, 175, 135)
	customSize.X, customSize.Y = nil, nil
	if err := s.SetGeometry(path, []GeometryUpdate{alreadyPlaced, customSize}); err != nil {
		t.Fatal(err)
	}
	if err := s.LinkSource(path, ids[0], ids[1]); err != nil {
		t.Fatal(err)
	}
	before := layoutSnapshot(t, s, path)
	baseHistory := snapshotGraph(t, repo)
	request := []int64{ids[2], ids[0], ids[2], ids[1], ids[3], ids[4], ids[5], ids[6]}
	if err := s.PlaceImagesAtRevision(path, request, -15, 8, before.Revision); err != nil {
		t.Fatal(err)
	}
	placed := layoutSnapshot(t, s, path)
	want := geometrySnapshot(t, s, path, ids...)
	for i, expect := range [][2]float64{{40, 25}, {365, 8}, {-15, 8}, {555, 8}, {745, 8}, {935, 8}, {-15, 168}} {
		if want[i].X == nil || want[i].Y == nil || *want[i].X != expect[0] || *want[i].Y != expect[1] {
			t.Fatalf("placement %d = %+v; want %v", i, want[i], expect)
		}
	}
	if !equalGeometry(want[0], alreadyPlaced) || !equalGeometry(want[1], rect(ids[1], 365, 8, 175, 135)) ||
		want[2].W != nil || want[2].H != nil || want[7].X != nil || want[7].Y != nil ||
		!reflect.DeepEqual(before.Relationships, placed.Relationships) || before.Revision == placed.Revision {
		t.Fatal("placement changed an existing box, nullable size, relationship, or unrelated asset")
	}
	placedHistory := snapshotGraph(t, repo)
	if placedHistory.cursor != baseHistory.cursor+1 || placedHistory.log == baseHistory.log {
		t.Fatal("placement did not create one history operation")
	}
	if err := s.PlaceImagesAtRevision(path, request, 200, 200, placed.Revision); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(layoutSnapshot(t, s, path), placed) || !reflect.DeepEqual(snapshotGraph(t, repo), placedHistory) {
		t.Fatal("placing the same set again changed geometry, revision, or history")
	}
	history := &UndoService{}
	mustUndo(t, history, path, false)
	undone := layoutSnapshot(t, s, path)
	if !reflect.DeepEqual(undone.Images, before.Images) || !reflect.DeepEqual(undone.Relationships, before.Relationships) ||
		snapshotGraph(t, repo).cursor != baseHistory.cursor {
		t.Fatal("one Undo did not restore exact stored null positions and prior history")
	}
	mustUndo(t, history, path, true)
	reopened := layoutSnapshot(t, &ImageService{}, path)
	if !reflect.DeepEqual(reopened.Images, placed.Images) || !reflect.DeepEqual(reopened.Relationships, placed.Relationships) ||
		snapshotGraph(t, repo).cursor != placedHistory.cursor {
		t.Fatal("redo or reopen did not retain exact placement")
	}
}

func TestPlaceImagesAtRevisionRejectsStaleUnavailableAndIncompleteBaselines(t *testing.T) {
	path, repo, ids := graphFixture(t)
	s := &ImageService{}
	original := layoutSnapshot(t, s, path)
	if err := s.SetGeometry(path, []GeometryUpdate{rect(ids[3], 10, 20, 100, 100)}); err != nil {
		t.Fatal(err)
	}
	current := layoutSnapshot(t, s, path)
	beforeHistory := snapshotGraph(t, repo)
	assertUnchanged := func() {
		t.Helper()
		if !reflect.DeepEqual(layoutSnapshot(t, s, path), current) || !reflect.DeepEqual(snapshotGraph(t, repo), beforeHistory) {
			t.Fatal("rejected placement changed geometry, revision, relationships, or history")
		}
	}
	if err := s.PlaceImagesAtRevision(path, ids[:2], 60, 70, original.Revision); err == nil || !strings.Contains(err.Error(), "stale layout revision") {
		t.Fatalf("stale placement: %v", err)
	}
	assertUnchanged()
	if err := os.Remove(filepath.Join(path, "1.png")); err != nil {
		t.Fatal(err)
	}
	if err := s.PlaceImagesAtRevision(path, ids[:2], 60, 70, current.Revision); err == nil || !strings.Contains(err.Error(), "unavailable") {
		t.Fatalf("placement with a missing member: %v", err)
	}
	assertUnchanged()
	if _, err := repo.DB.Exec(`UPDATE images SET canvas_x = 20 WHERE id = ?`, ids[2]); err != nil {
		t.Fatal(err)
	}
	current = layoutSnapshot(t, s, path)
	if err := s.PlaceImagesAtRevision(path, []int64{ids[0], ids[2]}, 60, 70, current.Revision); err == nil || !strings.Contains(err.Error(), "cannot restore prior geometry") {
		t.Fatalf("placement with non-replayable historic half-position: %v", err)
	}
	assertUnchanged()
}

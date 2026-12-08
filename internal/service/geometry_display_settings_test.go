package service

import (
	"reflect"
	"testing"
)

func TestDisplayedGeometryAndSettingsRollbackTogether(t *testing.T) {
	path, repo, ids := graphFixture(t)
	images := &ImageService{}
	settings := &SettingsService{}
	for key, value := range map[string]string{
		"canvas_mode":                     "view",
		"canvas_view_layout_width":        "1800",
		"canvas_projection_group_spacing": "120",
	} {
		if err := settings.Set(path, key, value); err != nil {
			t.Fatal(err)
		}
	}
	initial := layoutSnapshot(t, images, path)
	expected := []GeometryUpdate{initial.Images[0].Geometry}
	before := []GeometryUpdate{rect(ids[0], 10, 20, 30, 40)}
	after := []GeometryUpdate{rect(ids[0], 50, 60, 30, 40)}
	history := snapshotGraph(t, repo)
	if _, err := repo.DB.Exec(`CREATE TRIGGER fail_projection_spacing BEFORE UPDATE ON settings
		WHEN NEW.key = 'canvas_projection_group_spacing' AND NEW.value = '240'
		BEGIN SELECT RAISE(ABORT, 'injected projection setting failure'); END`); err != nil {
		t.Fatal(err)
	}

	err := images.SetGeometryFromDisplayAtRevisionWithSettings(path, initial.Revision, expected, before, after, map[string]string{
		"canvas_mode":                     "edit",
		"canvas_projection_group_spacing": "240",
		"canvas_view_layout_width":        "1400",
	})
	if err == nil {
		t.Fatal("atomic geometry and settings commit succeeded with a failing projection setting")
	}
	if got := layoutSnapshot(t, images, path); !reflect.DeepEqual(got, initial) {
		t.Fatalf("failed commit changed the layout snapshot: got=%+v want=%+v", got, initial)
	}
	if got := snapshotGraph(t, repo); !reflect.DeepEqual(got, history) {
		t.Fatalf("failed commit changed geometry history: got=%+v want=%+v", got, history)
	}
	for key, want := range map[string]string{
		"canvas_mode":                     "view",
		"canvas_view_layout_width":        "1800",
		"canvas_projection_group_spacing": "120",
	} {
		if got, err := settings.Get(path, key); err != nil || got != want {
			t.Fatalf("failed commit persisted %s = %q, %v; want %q", key, got, err, want)
		}
	}
}

func TestSettingsCommitStoresChangedGeometryWithoutVisibleHistory(t *testing.T) {
	path, repo, _ := graphFixture(t)
	images := &ImageService{}
	initial := layoutSnapshot(t, images, path)
	if len(initial.Images) == 0 {
		t.Fatal("fixture has no images")
	}
	imageID := initial.Images[0].ID
	expected := []GeometryUpdate{initial.Images[0].Geometry}
	visible := []GeometryUpdate{rect(imageID, 80, 90, 100, 70)}
	history := snapshotGraph(t, repo)
	if err := images.SetGeometryFromDisplayAtRevisionWithSettings(
		path, initial.Revision, expected, visible, visible,
		map[string]string{"canvas_mode": "edit"},
	); err != nil {
		t.Fatal(err)
	}
	if got := geometrySnapshot(t, images, path, imageID); !reflect.DeepEqual(got, visible) {
		t.Fatalf("settings commit did not store active geometry: got=%+v want=%+v", got, visible)
	}
	if got := snapshotGraph(t, repo); !reflect.DeepEqual(got, history) {
		t.Fatalf("storage-only projection update added history: got=%+v want=%+v", got, history)
	}
}

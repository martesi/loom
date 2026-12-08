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

func TestWailsProjectionCommitReplacesLegacyAndNativeSettings(t *testing.T) {
	testCases := []struct {
		name             string
		nativeProjection bool
	}{
		{name: "legacy baselines"},
		{name: "previous native projection", nativeProjection: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			path, repo, _ := graphFixture(t)
			initial := map[string]string{
				"canvas_mode":             "view",
				canvasLayoutWidthSetting:  "1800",
				canvasGroupSpacingSetting: "180",
			}
			if testCase.nativeProjection {
				initial[canvasViewLayoutWidthSetting] = "1800"
				initial[canvasProjectionGroupSpacingSetting] = "180"
			}
			for key, value := range initial {
				if err := repo.SetSetting(key, value); err != nil {
					t.Fatal(err)
				}
			}

			settings := &SettingsService{}
			for key, value := range map[string]string{
				canvasLayoutWidthSetting:  "2400",
				canvasGroupSpacingSetting: "240",
			} {
				if err := settings.Set(path, key, value); err != nil {
					t.Fatal(err)
				}
			}
			baseline := map[string]string{
				CanvasLegacyViewLayoutWidthSetting: "1800",
				CanvasLegacyGroupSpacingSetting:    "180",
			}
			if testCase.nativeProjection {
				baseline[CanvasLegacyViewLayoutWidthSetting] = ""
				baseline[CanvasLegacyGroupSpacingSetting] = ""
			}
			for key, want := range baseline {
				if got, err := settings.Get(path, key); err != nil || got != want {
					t.Fatalf("pre-commit baseline %s = %q, %v; want %q", key, got, err, want)
				}
			}

			images := &ImageService{}
			snapshot := layoutSnapshot(t, images, path)
			if len(snapshot.Images) == 0 {
				t.Fatal("fixture has no image geometry")
			}
			unchanged := []GeometryUpdate{snapshot.Images[0].Geometry}
			if err := images.SetGeometryFromDisplayAtRevisionWithSettings(
				path,
				snapshot.Revision,
				unchanged,
				unchanged,
				unchanged,
				map[string]string{
					"canvas_mode":                       "view",
					canvasViewLayoutWidthSetting:        "2400",
					canvasProjectionGroupSpacingSetting: "240",
				},
			); err != nil {
				t.Fatalf("commit unchanged Wails layout with projection settings: %v", err)
			}
			for key, want := range map[string]string{
				"canvas_mode":                       "view",
				canvasViewLayoutWidthSetting:        "2400",
				canvasProjectionGroupSpacingSetting: "240",
				CanvasLegacyViewLayoutWidthSetting:  "",
				CanvasLegacyGroupSpacingSetting:     "",
			} {
				if got, err := settings.Get(path, key); err != nil || got != want {
					t.Fatalf("post-commit setting %s = %q, %v; want %q", key, got, err, want)
				}
			}
		})
	}
}

func TestProjectionMetadataUndoRedoRestoresAndClearsLegacyBaselines(t *testing.T) {
	path, repo, _ := graphFixture(t)
	defer repo.Close()
	settings := &SettingsService{}
	for key, value := range map[string]string{
		"canvas_mode":             "view",
		canvasLayoutWidthSetting:  "1800",
		canvasGroupSpacingSetting: "120",
	} {
		if err := repo.SetSetting(key, value); err != nil {
			t.Fatal(err)
		}
	}
	if err := settings.Set(path, canvasLayoutWidthSetting, "2400"); err != nil {
		t.Fatal(err)
	}
	if err := settings.Set(path, canvasGroupSpacingSetting, "240"); err != nil {
		t.Fatal(err)
	}

	images := &ImageService{}
	snapshot := layoutSnapshot(t, images, path)
	if len(snapshot.Images) == 0 {
		t.Fatal("fixture has no images")
	}
	unchanged := []GeometryUpdate{snapshot.Images[0].Geometry}
	if err := images.SetGeometryFromDisplayAtRevisionWithSettings(
		path, snapshot.Revision, unchanged, unchanged, unchanged,
		map[string]string{
			"canvas_mode":                       "view",
			canvasViewLayoutWidthSetting:        "2400",
			canvasProjectionGroupSpacingSetting: "240",
		},
	); err != nil {
		t.Fatalf("commit projection metadata without geometry changes: %v", err)
	}

	assertSettings := func(want map[string]string) {
		t.Helper()
		for key, value := range want {
			if got, err := settings.Get(path, key); err != nil || got != value {
				t.Errorf("setting %s = %q, %v; want %q", key, got, err, value)
			}
		}
	}
	assertSettings(map[string]string{
		"canvas_mode": "view", canvasViewLayoutWidthSetting: "2400",
		canvasProjectionGroupSpacingSetting: "240",
		CanvasLegacyViewLayoutWidthSetting:  "",
		CanvasLegacyGroupSpacingSetting:     "",
	})

	undo := &UndoService{}
	if result, err := undo.Undo(path); err != nil || result == nil || !result.Applied {
		t.Fatalf("undo projection metadata = %#v, %v", result, err)
	}
	assertSettings(map[string]string{
		"canvas_mode": "view", canvasViewLayoutWidthSetting: "",
		canvasProjectionGroupSpacingSetting: "",
		CanvasLegacyViewLayoutWidthSetting:  "1800",
		CanvasLegacyGroupSpacingSetting:     "120",
	})

	if result, err := undo.Redo(path); err != nil || result == nil || !result.Applied {
		t.Fatalf("redo projection metadata = %#v, %v", result, err)
	}
	assertSettings(map[string]string{
		"canvas_mode": "view", canvasViewLayoutWidthSetting: "2400",
		canvasProjectionGroupSpacingSetting: "240",
		CanvasLegacyViewLayoutWidthSetting:  "",
		CanvasLegacyGroupSpacingSetting:     "",
	})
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

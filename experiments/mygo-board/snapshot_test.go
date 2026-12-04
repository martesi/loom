//go:build linux

package main

import (
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSnapshotStageAndLoadUseBoundedOpaqueFiles(t *testing.T) {
	root := t.TempDir()
	scenePath := filepath.Join(root, "scene.json")
	scene := sceneInput{
		Camera: snapshotCamera{X: 125, Y: 43, Zoom: snapshotZoom},
		Nodes: []sceneNode{
			{X: 100, Y: 100, W: 150, H: 110},
			{X: 500, Y: 100, W: 150, H: 110},
			{X: 300, Y: 360, W: 180, H: 120},
		},
		Relationships: []snapshotEdge{{Source: 0, Target: 1}},
	}
	encoded, err := json.Marshal(scene)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(scenePath, encoded, 0o600); err != nil {
		t.Fatal(err)
	}
	images := make([]string, len(scene.Nodes))
	for i := range images {
		images[i] = filepath.Join(root, "source-secret-name-"+itoa(i)+".png")
		file, err := os.Create(images[i])
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(file, fixtureImage(i)); err != nil {
			file.Close()
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
	}
	output := filepath.Join(root, "staged")
	args := []string{"--scene", scenePath, "--output", output}
	for _, imagePath := range images {
		args = append(args, "--image", imagePath)
	}
	if err := stageSnapshot(args); err != nil {
		t.Fatal(err)
	}

	stagedFiles, err := os.ReadDir(output)
	if err != nil {
		t.Fatal(err)
	}
	wantFiles := []string{"0001.png", "0002.png", "0003.png", "manifest.json"}
	if len(stagedFiles) != len(wantFiles) {
		t.Fatalf("staged files=%v", stagedFiles)
	}
	for i, want := range wantFiles {
		if stagedFiles[i].Name() != want {
			t.Fatalf("staged file[%d]=%q, want %q", i, stagedFiles[i].Name(), want)
		}
	}
	manifestBytes, err := os.ReadFile(filepath.Join(output, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(manifestBytes), "source-secret-name") || strings.Contains(string(manifestBytes), root) {
		t.Fatalf("manifest leaked source name or path: %s", manifestBytes)
	}
	snapshot, err := loadSnapshot(output)
	if err != nil {
		t.Fatal(err)
	}
	b, err := newBoardFromSnapshot(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.cleanup)
	if len(b.images) != 3 || len(b.edges) != 1 || b.edges[0] != (edge{0, 1}) {
		t.Fatalf("loaded nodes/edges: %d/%v", len(b.images), b.edges)
	}
	if b.x != 125 || b.y != 43 || b.zoom != float32(snapshotZoom) {
		t.Fatalf("loaded camera=(%v,%v,%v)", b.x, b.y, b.zoom)
	}
	if got := b.nodeRect(2); got.X != 300 || got.Y != 360 || got.W != 180 || got.H != 120 {
		t.Fatalf("loaded node geometry=%+v", got)
	}

	tester := ui.NewTester(b.view, snapshotViewportWidth, snapshotViewportHeight)
	center := b.screen(b.center(2))
	tester.ClickAt(center.x, center.y)
	if !b.selected[2] || len(b.selected) != 1 {
		t.Fatalf("Tester did not hit custom node rectangle: %v", b.selected)
	}
}

func TestSyntheticSnapshotSupportsBoardScaleInput(t *testing.T) {
	output := filepath.Join(t.TempDir(), "board-scale")
	if err := stageSyntheticSnapshot([]string{"--output", output}); err != nil {
		t.Fatal(err)
	}
	snapshot, err := loadSnapshot(output)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.images) != 650 || len(snapshot.manifest.Relationships) != 458 {
		t.Fatalf("board-scale snapshot nodes=%d edges=%d", len(snapshot.images), len(snapshot.manifest.Relationships))
	}
	b, err := newBoardFromSnapshot(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.cleanup)
	if b.edges[0] != (edge{0, 11}) || b.edges[len(b.edges)-1] != (edge{457, (457*17 + 11) % 650}) {
		t.Fatalf("board-scale directed edge range=%+v..%+v", b.edges[0], b.edges[len(b.edges)-1])
	}
	if got := b.nodeRect(649); got.X != float64(649%columns*(cardW+gapX)) || got.Y != float64(649/columns*(cardH+gapY)) {
		t.Fatalf("last node geometry=%+v", got)
	}
	tester := ui.NewTester(b.view, snapshotViewportWidth, snapshotViewportHeight)
	center := b.screen(b.center(1))
	tester.ClickAt(center.x, center.y)
	if !b.selected[1] {
		t.Fatalf("Tester could not select board-scale node at 5%% zoom: %v", b.selected)
	}
}

func TestSnapshotLoadRejectsExtraFilesAndUnknownManifestFields(t *testing.T) {
	root := t.TempDir()
	manifest := snapshotManifest{
		Version:  snapshotVersion,
		Viewport: snapshotViewport{snapshotViewportWidth, snapshotViewportHeight},
		Camera:   snapshotCamera{Zoom: snapshotZoom},
		Nodes: []snapshotRect{
			{Image: "0001.png", W: 150, H: 110},
			{Image: "0002.png", X: 200, W: 150, H: 110},
		},
	}
	for i := range manifest.Nodes {
		file, err := os.Create(filepath.Join(root, imageName(i)))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(file, fixtureImage(i)); err != nil {
			file.Close()
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
	}
	encoded, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "manifest.json"), encoded, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "unexpected.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadSnapshot(root); err == nil || !strings.Contains(err.Error(), "only its manifest") {
		t.Fatalf("extra file error=%v", err)
	}
	if err := os.Remove(filepath.Join(root, "unexpected.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "manifest.json"), []byte(`{"version":1,"unexpected":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadSnapshot(root); err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("unknown manifest field error=%v", err)
	}
}

func TestSnapshotLoadRequiresAbsoluteCleanPath(t *testing.T) {
	if _, err := loadSnapshot("relative/snapshot"); err == nil {
		t.Fatal("relative snapshot path was accepted")
	}
	if _, err := loadSnapshot(string(os.PathSeparator) + "tmp" + string(os.PathSeparator) + ".." + string(os.PathSeparator) + "snapshot"); err == nil {
		t.Fatal("traversal snapshot path was accepted")
	}
}

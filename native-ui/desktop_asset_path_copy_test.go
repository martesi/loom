package nativeui

import (
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"loom/internal/store"
)

func TestAssetsCopyFilePathUsesClickedSource(t *testing.T) {
	prior := extendedWorkspace
	extendedWorkspace = false
	t.Cleanup(func() { extendedWorkspace = prior })
	for _, view := range []string{"Asset list view", "Asset gallery view"} {
		t.Run(view, func(t *testing.T) {
			isolateConfigDir(t)
			path, images := seedAssetSortAssets(t)
			d, dispatch, tester := openPreviewWindowMedia(t, path)
			tester.Resize(1240, 900)
			tester.Frame()
			click := func(label string) {
				t.Helper()
				if err := tester.Click(label); err != nil {
					t.Fatal(err)
				}
				tester.Frame()
			}
			openMenu := func(name string) {
				t.Helper()
				if err := tester.RightClick(assetListItemLabel(images[name].ID, name)); err != nil {
					t.Fatal(err)
				}
				tester.Frame()
			}
			click("Assets")
			click(view)
			click(assetListItemLabel(images["tie-a.png"].ID, "tie-a.png"))
			selected := slices.Clone(d.canvasDrawers.assetsSelection)
			if !slices.Equal(selected, []int64{images["tie-a.png"].ID}) {
				t.Fatalf("fixture did not select first row: %v", selected)
			}

			const command = "Copy file path"
			openMenu("tie-b.png")
			click(command)
			want := images["tie-b.png"].FilePath
			awaitRepositoryPhase(t, dispatch, func() bool { return tester.Clipboard() != want }, func() { tester.Frame() }, "asset path clipboard write")
			if !slices.Equal(d.canvasDrawers.assetsSelection, selected) {
				t.Fatal("path copy changed the existing selection")
			}

			openMenu("tie-a.png")
			tester.FailClipboard(errors.New("clipboard unavailable"))
			click(command)
			awaitRepositoryPhase(t, dispatch, func() bool { return d.errorText == "" }, func() { tester.Frame() }, "asset path clipboard failure")
			if d.errorText != "Could not copy the file path to the clipboard." || tester.Clipboard() != want {
				t.Fatalf("failed copy replaced clipboard or lost its notice: %q", d.errorText)
			}
			tester.FailClipboard(nil)

			openMenu("newest.png")
			if err := os.Remove(images["newest.png"].FilePath); err != nil {
				t.Fatal(err)
			}
			click(command)
			awaitRepositoryPhase(t, dispatch, func() bool { return d.errorText == "" }, func() { tester.Frame() }, "stale asset path refusal")
			if d.errorText != "Could not copy the file path. Check that the file is still available." || tester.Clipboard() != want {
				t.Fatalf("stale copy replaced clipboard or lost its notice: %q", d.errorText)
			}

			if view == "Asset list view" {
				func() {
					unlock := store.LockRepoOperations(path)
					defer unlock()
					openMenu("tie-a.png")
					sequence := d.assetPathCopySequence
					click(command)
					if d.assetPathCopySequence != sequence+1 {
						t.Fatal("fixture did not start the blocked copy")
					}
					click("Close Assets")
				}()
				deadline := time.Now().Add(8 * time.Second)
				for d.pendingBackgroundWork() && time.Now().Before(deadline) {
					time.Sleep(time.Millisecond)
				}
				if d.pendingBackgroundWork() {
					t.Fatal("path check did not return after unlocking the repository")
				}
				drainQueuedUpdates(dispatch)
				tester.Frame()
				if tester.Clipboard() != want || d.errorText != "" {
					t.Fatal("closing Assets did not discard the pending copy result")
				}
			}
		})
	}
}

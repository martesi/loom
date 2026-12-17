package nativeui

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"loom/internal/store"
)

type menuClipboard struct{ tester *ui.Tester }

func (c menuClipboard) ReadFiles() ([]string, error) {
	return filesFromClipboard(c.tester.ClipboardData())
}

func (c menuClipboard) WriteFiles(paths ...string) error {
	data, err := transfer.FileData(paths...)
	if err == nil {
		c.tester.SetClipboardData(data)
	}
	return err
}

func TestAssetsCopyFilePathUsesClickedSource(t *testing.T) {
	prior := extendedWorkspace
	extendedWorkspace = false
	t.Cleanup(func() { extendedWorkspace = prior })
	for _, view := range []string{"Asset list view", "Asset gallery view"} {
		t.Run(view, func(t *testing.T) {
			isolateConfigDir(t)
			path, images := seedAssetSortAssets(t)
			d, dispatch, tester := openPreviewWindowMedia(t, path)
			staging := t.TempDir()
			d.runOnUI(func() {
				d.fileClipboard = menuClipboard{tester}
				d.clipboardStageDir = staging
			})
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

			const command = "Copy as Path"
			openMenu("tie-b.png")
			if item, ok := tester.AccessByRole(ui.RoleMenuItem, "Copy"); !ok || !item.Expandable || tester.HasText(command) {
				t.Fatalf("Copy did not start as a closed submenu: %+v", item)
			}
			if err := tester.Focus("Copy"); err != nil {
				t.Fatal(err)
			}
			tester.Key(0, ui.KeyRight)
			tester.Frame()
			if !tester.Focused("Copy") || !tester.HasText(command) {
				t.Fatal("Right did not open the submenu on its default Copy action")
			}
			tester.Key(0, ui.KeyEscape)
			tester.Frame()
			if !tester.Focused("Copy") || tester.HasText(command) {
				t.Fatal("Escape did not close the submenu and restore its trigger focus")
			}
			tester.Key(0, ui.KeyEnter)
			tester.Frame()
			tester.Key(0, ui.KeyEnter)
			tester.Frame()
			awaitRepositoryPhase(t, dispatch, func() bool { return d.clipboardCopyPending }, func() { tester.Frame() }, "native file clipboard write")
			data := tester.ClipboardData()
			files, err := data.Files()
			if err != nil || len(files) != 1 || filepath.Base(files[0]) != "tie-b.png" ||
				!slices.Contains(data.Formats(), transfer.FileList) || !slices.Contains(data.Formats(), transfer.URIList) ||
				slices.Contains(data.Formats(), transfer.Text) {
				t.Fatalf("default Copy did not publish only the clicked file: files=%v formats=%v err=%v", files, data.Formats(), err)
			}

			openPath := func(name string) {
				t.Helper()
				openMenu(name)
				click("Copy")
			}
			openPath("tie-b.png")
			click(command)
			want := images["tie-b.png"].FilePath
			awaitRepositoryPhase(t, dispatch, func() bool { return tester.Clipboard() != want }, func() { tester.Frame() }, "asset path clipboard write")
			if !slices.Equal(tester.ClipboardData().Formats(), []transfer.Format{transfer.Text}) {
				t.Fatalf("Copy as Path did not publish plain text only: %v", tester.ClipboardData().Formats())
			}
			if !slices.Equal(d.canvasDrawers.assetsSelection, selected) {
				t.Fatal("path copy changed the existing selection")
			}

			if view == "Asset list view" {
				// Keep the queued file publication undelivered until after
				// the second menu has admitted the newer text copy.
				openMenu("newest.png")
				if err := tester.Focus("Copy"); err != nil {
					t.Fatal(err)
				}
				tester.Key(0, ui.KeyRight)
				tester.Frame()
				tester.Key(0, ui.KeyEnter)
				tester.Frame()
				if !d.clipboardCopyPending {
					t.Fatal("fixture did not queue native file copy")
				}
				openPath("tie-a.png")
				click(command)
				newer := images["tie-a.png"].FilePath
				awaitRepositoryPhase(t, dispatch, func() bool {
					return d.clipboardCopyPending || tester.Clipboard() != newer
				}, func() {
					tester.Frame()
					if slices.Contains(tester.ClipboardData().Formats(), transfer.FileList) {
						t.Fatal("an older native file copy overwrote the newer text request")
					}
				}, "superseding clipboard request")
				want = newer
			}

			notice := func(reason string, w, h float32) {
				t.Helper()
				tester.Advance(250 * time.Millisecond)
				alert, ok := tester.AccessByRole(ui.RoleAlert, copyPathErrorTitle)
				card, placed := tester.AccessByRole(ui.RoleGroup, "Action failure")
				offset := float32(16)
				if w < 820 {
					offset = 60
				}
				if !ok || alert.Description != reason || !placed ||
					card.Bounds.X+card.Bounds.W != w-16 || card.Bounds.Y+card.Bounds.H != h-offset ||
					d.errorText != "" || tester.Clipboard() != want {
					t.Fatalf("expected a bottom-right copy notice, not inline error: alert=%+v card=%+v inline=%q", alert, card, d.errorText)
				}
			}
			openPath("tie-a.png")
			tester.FailClipboard(errors.New("clipboard unavailable"))
			click(command)
			awaitRepositoryPhase(t, dispatch, func() bool { return !d.revealNotice.Peek().visible() }, func() { tester.Frame() }, "asset path clipboard failure")
			notice(copyPathWriteReason, 1240, 900)
			if !tester.Focused(assetListItemLabel(images["tie-a.png"].ID, "tie-a.png")) {
				t.Fatal("copy notice stole focus from the invoking row")
			}
			tester.Resize(680, 480)
			tester.Frame()
			notice(copyPathWriteReason, 680, 480)
			tester.Resize(1240, 900)
			tester.Frame()
			click("Dismiss notification")
			if d.revealNotice.Peek().visible() || !tester.Focused(assetListItemLabel(images["tie-a.png"].ID, "tie-a.png")) {
				t.Fatal("dismissal did not clear the notice and restore invoking row focus")
			}
			tester.FailClipboard(nil)

			openPath("newest.png")
			if err := os.Remove(images["newest.png"].FilePath); err != nil {
				t.Fatal(err)
			}
			click(command)
			awaitRepositoryPhase(t, dispatch, func() bool { return !d.revealNotice.Peek().visible() }, func() { tester.Frame() }, "stale asset path refusal")
			notice(copyPathSourceReason, 1240, 900)

			if view == "Asset list view" {
				func() {
					unlock := store.LockRepoOperations(path)
					defer unlock()
					sequence := d.clipboardCopySequence
					openPath("newest.png")
					click(command)
					openMenu("tie-b.png")
					click("Preview")
					if d.clipboardCopySequence != sequence+1 || d.lightbox == nil {
						t.Fatal("fixture did not open Preview with the copy still pending")
					}
				}()
				d.noOwnerWork.Wait()
				drainQueuedUpdates(dispatch)
				tester.Frame()
				click("Close preview")
				tester.Advance(250 * time.Millisecond)
				_, alert := tester.AccessByRole(ui.RoleAlert, copyPathErrorTitle)
				if d.lightbox != nil || d.revealNotice.Peek().visible() || alert || tester.Clipboard() != want {
					t.Fatal("a failed copy from behind Preview reappeared after it closed")
				}

				func() {
					unlock := store.LockRepoOperations(path)
					defer unlock()
					openPath("tie-a.png")
					sequence := d.clipboardCopySequence
					click(command)
					if d.clipboardCopySequence != sequence+1 {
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
				if tester.Clipboard() != want || d.revealNotice.Peek().visible() || d.errorText != "" {
					t.Fatal("closing Assets did not discard the pending copy result")
				}
			}
		})
	}
}

func TestPeekAssetsKeepsPendingPathCopyVisible(t *testing.T) {
	isolateConfigDir(t)
	prior := extendedWorkspace
	extendedWorkspace = false
	t.Cleanup(func() { extendedWorkspace = prior })
	for _, mode := range []string{"complete", "stale workspace"} {
		t.Run(mode, func(t *testing.T) {
			invalidate := mode == "stale workspace"
			path, images := seedAssetSortAssets(t)
			d, dispatch, tester := openPreviewWindowMedia(t, path)
			tester.Resize(1240, 900)
			tester.Frame()
			tester.MoveTo(ui.Point{X: 45, Y: 28})
			tester.Frame()
			if !d.canvasDrawers.floating.peek {
				t.Fatal("hover did not open Assets in peek mode")
			}

			const name = "tie-a.png"
			const command = "Copy as Path"
			func() {
				unlock := store.LockRepoOperations(path)
				defer unlock()
				if err := tester.RightClick(assetListItemLabel(images[name].ID, name)); err != nil {
					t.Fatal(err)
				}
				if err := tester.Click("Copy"); err != nil {
					t.Fatal(err)
				}
				if err := tester.Click(command); err != nil {
					t.Fatal(err)
				}
				tester.MoveTo(ui.Point{X: 900, Y: 300})
				tester.Frame()
				if !d.canvasDrawers.floating.peek || d.canvasDrawers.floating.hovered || d.clipboardCopySequence == 0 {
					t.Fatal("fixture did not leave a copy pending outside the peeked drawer")
				}
				tester.Advance(350 * time.Millisecond)
				if !d.drawerAssetsVisibleOnUI() || tester.Clipboard() != "" {
					t.Fatal("peek hid Assets before its accepted file-path copy finished")
				}
				if invalidate {
					d.runOnUI(func() {
						d.stateMu.Lock()
						d.generation++
						d.stateMu.Unlock()
					})
				}
			}()
			if invalidate {
				d.noOwnerWork.Wait()
				drainQueuedUpdates(dispatch)
				tester.Frame()
				if tester.Clipboard() != "" {
					t.Fatal("a stale copy published after the workspace generation changed")
				}
			} else {
				want := images[name].FilePath
				awaitRepositoryPhase(t, dispatch, func() bool { return tester.Clipboard() != want }, func() { tester.Frame() }, "peek path clipboard write")
			}
			tester.Advance(350 * time.Millisecond)
			if d.drawerAssetsVisibleOnUI() {
				t.Fatal("peek stayed open after the path copy completed")
			}
		})
	}
}

func TestAssetsCopyPathResolvesRelativeLinkTarget(t *testing.T) {
	prior := extendedWorkspace
	extendedWorkspace = false
	t.Cleanup(func() { extendedWorkspace = prior })
	path, images := seedAssetSortAssets(t)
	const name = "tie-a.png"
	asset := images[name]
	target := filepath.Join(t.TempDir(), "original.png")
	data, err := os.ReadFile(asset.FilePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(asset.FilePath); err != nil {
		t.Fatal(err)
	}
	relativeTarget, err := filepath.Rel(filepath.Dir(asset.FilePath), target)
	if err != nil || filepath.IsAbs(relativeTarget) {
		t.Fatalf("expected a relative target: %q / %v", relativeTarget, err)
	}
	if err := os.Symlink(relativeTarget, asset.FilePath); err != nil {
		t.Skipf("file symlink unavailable: %v", err)
	}
	repo, err := store.Bootstrap(path)
	if err != nil {
		t.Fatal(err)
	}
	_, scanErr := repo.ScanAndRegisterImages(t.Context())
	row, rowErr := repo.GetImageByID(asset.ID)
	if closeErr := repo.Close(); scanErr != nil || rowErr != nil || closeErr != nil || row.FilePath != asset.FilePath {
		t.Fatalf("catalog did not retain linked alias: %v / %v / %v, path %q", scanErr, rowErr, closeErr, row.FilePath)
	}
	d, dispatcher, tester := openPreviewWindowMedia(t, path)
	tester.Resize(1240, 900)
	tester.Frame()
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatal(err)
		}
		tester.Frame()
	}
	click("Assets")
	click("Asset list view")
	copyPath := func() {
		t.Helper()
		if err := tester.RightClick(assetListItemLabel(asset.ID, name)); err != nil {
			t.Fatal(err)
		}
		tester.Frame()
		click("Copy")
		click("Copy as Path")
	}
	copyPath()
	awaitRepositoryPhase(t, dispatcher, func() bool {
		return tester.Clipboard() == "" && !d.revealNotice.Peek().visible()
	}, tester.Frame, "linked asset path copy")
	want, err := filepath.EvalSymlinks(target)
	if err != nil {
		t.Fatal(err)
	}
	if got := tester.Clipboard(); got != want || !slices.Equal(tester.ClipboardData().Formats(), []transfer.Format{transfer.Text}) ||
		d.revealNotice.Peek().visible() || d.errorText != "" {
		t.Fatalf("expected only the absolute link target as plain text, got clipboard %q, notice %v, inline %q",
			got, d.revealNotice.Peek().visible(), d.errorText)
	}
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	const previous = "Keep this clipboard text"
	tester.SetClipboard(previous)
	copyPath()
	awaitRepositoryPhase(t, dispatcher, func() bool { return !d.revealNotice.Peek().visible() }, tester.Frame, "broken symlink copy failure")
	tester.Advance(250 * time.Millisecond)
	alert, ok := tester.AccessByRole(ui.RoleAlert, copyPathErrorTitle)
	if !ok || alert.Description != copyPathSourceReason || tester.Clipboard() != previous {
		t.Fatalf("broken link should report a failure and preserve clipboard: alert=%+v clipboard=%q", alert, tester.Clipboard())
	}
}

package nativeui

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

func TestNativeModePreservesAcceptedReadOnlyFileActions(t *testing.T) {
	prior := extendedWorkspace
	extendedWorkspace = false
	t.Cleanup(func() { extendedWorkspace = prior })
	for _, kind := range []string{"Copy", "Copy as Path", "Reveal", "Changed source", "Closed drawer"} {
		t.Run(kind, func(t *testing.T) {
			isolateConfigDir(t)
			fixture := seedNativeModeFixture(t, "Mode file action")
			d, q, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
			staging := t.TempDir()
			d.runOnUI(func() {
				d.fileClipboard = menuClipboard{tester}
				d.clipboardStageDir = staging
			})
			tester.SetClipboard("previous")
			started, release := holdNativeModeCommit(t, d)
			mode := startNativeCanvasMode(t, d, tester, "edit")
			awaitSignal(t, started, "pending mode before file action")

			click := func(label string) {
				t.Helper()
				if err := tester.Click(label); err != nil {
					t.Fatal(err)
				}
				tester.Frame()
			}
			click("Assets")
			drainQueuedUpdates(q)
			id := fixture.ids["a.png"]
			if err := tester.RightClick(assetListItemLabel(id, "a.png")); err != nil {
				t.Fatal(err)
			}
			row, _ := lightboxAsset(d.workspace, id)
			switch kind {
			case "Copy":
				if err := tester.Focus("Copy"); err != nil {
					t.Fatal(err)
				}
				tester.Key(0, ui.KeyRight)
				tester.Frame()
				tester.Key(0, ui.KeyEnter)
				tester.Frame()
				if !d.clipboardCopyPending {
					t.Fatal("fixture did not start native file copy")
				}
			case "Reveal":
				// Deliver the proof failure across the switch without
				// opening the platform file manager in the test.
				if err := os.Remove(row.FilePath); err != nil {
					t.Fatal(err)
				}
				click(revealFileLabel())
				if d.assetFolderReveal == nil {
					t.Fatal("fixture did not start file reveal")
				}
			default:
				sequence := d.clipboardCopySequence
				click("Copy")
				click("Copy as Path")
				if d.clipboardCopySequence != sequence+1 {
					t.Fatal("fixture did not start text path copy")
				}
			}

			waitInspectorWorker(t, d)
			// Remove already-enqueued worker delivery, not the mode result.
			var held []func()
		collect:
			for {
				select {
				case callback := <-q.updates:
					held = append(held, callback)
				default:
					break collect
				}
			}
			if len(held) == 0 {
				t.Fatal("fixture did not hold file action delivery")
			}
			release()
			if result := finishNativeCanvasMode(t, d, q, tester, mode); result.Status != commandSucceeded || d.workspace.Mode != "edit" {
				t.Fatalf("mode did not commit before worker delivery: %+v", result)
			}
			switch kind {
			case "Changed source":
				d.runOnUI(func() {
					for i := range d.workspace.Assets {
						if d.workspace.Assets[i].ID == id {
							d.workspace.Assets[i].SourceRevision++
						}
					}
				})
			case "Closed drawer":
				click("Close Assets")
			}
			for _, callback := range held {
				callback()
			}
			tester.Frame()

			switch kind {
			case "Copy":
				files, err := tester.ClipboardData().Files()
				if err != nil || len(files) != 1 || filepath.Base(files[0]) != "a.png" ||
					slices.Contains(tester.ClipboardData().Formats(), transfer.Text) {
					t.Fatalf("mode discarded native file offer: %v / %v", files, err)
				}
			case "Copy as Path":
				if tester.Clipboard() != row.FilePath || !slices.Equal(tester.ClipboardData().Formats(), []transfer.Format{transfer.Text}) {
					t.Fatalf("mode discarded text path offer: %q", tester.Clipboard())
				}
			case "Reveal":
				if notice := d.revealNotice.Peek(); !notice.visible() || notice.content().title != revealErrorTitle {
					t.Fatalf("mode discarded Reveal outcome: %+v", notice)
				}
			default:
				if tester.Clipboard() != "previous" {
					t.Fatalf("stale file action replaced the clipboard: %q", tester.Clipboard())
				}
			}
		})
	}
}

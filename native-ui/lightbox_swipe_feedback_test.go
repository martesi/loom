package nativeui

import (
	"bytes"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
)

func TestLightboxSwipeShowsAndCancelsLiveOffset(t *testing.T) {
	if !cachedPreviewFixtureSupported() {
		t.Skip("cached preview fixture unavailable on this platform")
	}
	isolateConfigDir(t)
	repoPath, first, _, _ := seedLightboxFixture(t)
	if _, err := repoapp.New(nil).Open(repoPath); err != nil {
		t.Fatal(err)
	}
	d := NewDesktop(nil)
	dispatcher := attachPaletteTestDispatcher(t, d)
	tester := ui.NewTester(d.View, 1200, 800)
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v; %q", label, err, tester.Texts())
		}
		tester.Frame()
	}
	click(filepath.Base(repoPath))
	awaitDesktopWorkspace(t, d, dispatcher)
	tester.Frame()
	clickAssetListItem(t, tester, d, first.ID, filepath.Base(first.FilePath))
	click("Open image preview")
	box := d.lightbox
	waitLightboxBitmap(t, box, dispatcher, tester)
	stage, ok := tester.AccessByRole(ui.RoleRegion, "Preview image")
	if !ok {
		t.Fatal("preview stage missing")
	}
	x, y := stage.Bounds.X+stage.Bounds.W/2, stage.Bounds.Y+stage.Bounds.H/2
	row := func() []byte {
		screen := tester.Image()
		left := screen.PixOffset(int(stage.Bounds.X+2), int(y))
		right := screen.PixOffset(int(stage.Bounds.X+stage.Bounds.W-2), int(y))
		return bytes.Clone(screen.Pix[left:right])
	}
	baseline := row()
	tester.Press(x, y)
	tester.Move(x-50, y)
	tester.Move(x-200, y)
	if bytes.Equal(row(), baseline) || box.position.id != first.ID {
		t.Fatal("the current image did not follow the drag before release")
	}
	tester.CancelPress()
	if !bytes.Equal(row(), baseline) || box.position.id != first.ID {
		t.Fatal("cancel did not restore the initial image position")
	}

	tester.Scroll(x, y, 40, 0)
	tester.Scroll(x, y, 100, 0)
	if bytes.Equal(row(), baseline) || box.position.id != first.ID {
		t.Fatal("the current image did not follow the incomplete trackpad swipe")
	}
	tester.Advance(2*lightboxSwipeDuration + 100*time.Millisecond)
	if !bytes.Equal(row(), baseline) || box.position.id != first.ID {
		t.Fatal("an incomplete trackpad swipe did not return to the initial position")
	}
}

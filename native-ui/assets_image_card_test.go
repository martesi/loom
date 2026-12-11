package nativeui

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestAssetsCardsShowSelectionAndBoundCachedPreview(t *testing.T) {
	isolateConfigDir(t)
	fixture := seedArchivedAssetsFixture(t, "visual asset cards")
	available := fixture.images["active-plain.png"]
	missing := fixture.images["active-missing.png"]
	seedPreviewCache(t, fixture.path, available, canvasPosterTier)
	// Prove the displayed pixels come from the existing WebP, not FFmpeg.
	t.Setenv("PATH", t.TempDir())

	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	desktop.openRepository(fixture.path)
	awaitDesktopLoad(t, desktop, dispatcher)
	tester := ui.NewTester(desktop.View, 1200, 800)
	tester.Frame()
	desktop.runOnUI(func() { desktop.assetSortActionOnUI()(assetsNameAscending) })
	openCatalogDrawer(t, tester)
	desktop.preview.mu.Lock()
	demanded := len(desktop.preview.canvasPosters.keys)
	desktop.preview.mu.Unlock()
	wantPixels := cachedPreviewFixtureSupported()
	bitmaps := 0
	if wantPixels {
		bitmaps = 1
	}
	awaitCanvasPosters(t, desktop, dispatcher, tester, bitmaps, demanded)

	availableLabel := assetListItemLabel(available.ID, "active-plain.png")
	missingLabel := assetListItemLabel(missing.ID, "active-missing.png")
	availableCard := requirePageButton(t, tester, desktop, canvasPage, availableLabel)
	missingCard := requirePageButton(t, tester, desktop, canvasPage, missingLabel)
	if !availableCard.Focusable || !missingCard.Focusable || !strings.Contains(missingCard.Description, "missing source") {
		t.Fatalf("cards do not expose keyboard focus and missing-source state: available=%+v missing=%+v", availableCard, missingCard)
	}
	if canvasPosterHasFixturePixels(tester.Image(), assetDrawerPosterWell(availableCard.Bounds)) != wantPixels ||
		canvasPosterHasFixturePixels(tester.Image(), assetDrawerPosterWell(missingCard.Bounds)) {
		t.Fatal("unselected Assets thumbnails did not paint the cached source only")
	}
	clickShelfControl(t, tester, availableLabel)
	availableCard = requirePageButton(t, tester, desktop, canvasPage, availableLabel)
	if !strings.HasPrefix(availableCard.Description, "Selected. ") ||
		canvasPosterHasFixturePixels(tester.Image(), assetDrawerPosterWell(availableCard.Bounds)) != wantPixels {
		t.Fatalf("selected row did not retain its cached WebP: %+v", availableCard)
	}

	// Move actual keyboard focus from the current card without inventing a
	// separate selection path, then activate the missing card with Enter.
	for n := 0; n < 40; n++ {
		if card := requirePageButton(t, tester, desktop, canvasPage, missingLabel); card.Focused {
			break
		}
		tester.Key(0, ui.KeyTab)
		tester.Frame()
	}
	if card := requirePageButton(t, tester, desktop, canvasPage, missingLabel); !card.Focused {
		t.Fatal("the missing card was not reachable by Tab")
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if desktop.selectedID != 0 || !slices.Equal(desktop.canvasDrawers.assetsSelection, []int64{missing.ID}) {
		t.Fatalf("Enter selected Assets %v and Canvas %d, want only the focused Assets row %d", desktop.canvasDrawers.assetsSelection, desktop.selectedID, missing.ID)
	}
	missingCard = requirePageButton(t, tester, desktop, canvasPage, missingLabel)
	if !strings.HasPrefix(missingCard.Description, "Selected. ") {
		t.Fatalf("keyboard selection was not exposed: %+v", missingCard)
	}
	availableCard = requirePageButton(t, tester, desktop, canvasPage, availableLabel)
	if strings.HasPrefix(availableCard.Description, "Selected. ") || canvasPosterHasFixturePixels(tester.Image(), assetDrawerPosterWell(availableCard.Bounds)) != wantPixels {
		t.Fatal("the previously selected card still exposes selection or lost its cached poster")
	}
}

func assetDrawerPosterWell(bounds ui.Rect) ui.Rect {
	return ui.Rect{X: bounds.X + 8, Y: bounds.Y + (bounds.H-36)/2, W: 36, H: 36}
}

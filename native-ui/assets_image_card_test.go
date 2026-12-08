package nativeui

import (
	"image"
	"math"
	"runtime"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestAssetsCardsShowSelectionAndBoundCachedPreview(t *testing.T) {
	isolateConfigDir(t)
	fixture := seedArchivedAssetsFixture(t, "visual asset cards")
	available := fixture.images["active-plain.png"]
	missing := fixture.images["active-missing.png"]
	seedPreviewCache(t, fixture.path, available, previewTier)

	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	desktop.openRepository(fixture.path)
	awaitDesktopLoad(t, desktop, dispatcher)
	tester := ui.NewTester(desktop.View, 1200, 800)
	tester.Frame()

	availableLabel := assetListItemLabel(available.ID, "active-plain.png")
	missingLabel := assetListItemLabel(missing.ID, "active-missing.png")
	availableCard := requirePageButton(t, tester, desktop, assetsPage, availableLabel)
	missingCard := requirePageButton(t, tester, desktop, assetsPage, missingLabel)
	if !availableCard.Focusable || !missingCard.Focusable || !strings.Contains(missingCard.Description, "missing source") {
		t.Fatalf("cards do not expose keyboard focus and missing-source state: available=%+v missing=%+v", availableCard, missingCard)
	}
	if cardHasFixtureRed(tester.Image(), availableCard.Bounds) {
		t.Fatal("the unselected card already paints selected cached pixels")
	}

	clickAssetListItem(t, tester, desktop, available.ID, "active-plain.png")
	want := previewViewUnsupported
	if runtime.GOOS == "linux" {
		want = previewViewReady
	}
	waitDesktopPreview(t, desktop, dispatcher, tester, want)
	availableCard = requirePageButton(t, tester, desktop, assetsPage, availableLabel)
	if !strings.HasPrefix(availableCard.Description, "Selected. ") {
		t.Fatalf("selected card description = %q", availableCard.Description)
	}
	if want == previewViewReady && !cardHasFixtureRed(tester.Image(), availableCard.Bounds) {
		t.Fatal("the selected card does not paint the cached WebP inside its thumbnail")
	}

	// Move actual keyboard focus from the current card without inventing a
	// separate selection path, then activate the missing card with Enter.
	for n := 0; n < 40; n++ {
		if card := requirePageButton(t, tester, desktop, assetsPage, missingLabel); card.Focused {
			break
		}
		tester.Key(0, ui.KeyTab)
		tester.Frame()
	}
	if card := requirePageButton(t, tester, desktop, assetsPage, missingLabel); !card.Focused {
		t.Fatal("the missing card was not reachable by Tab")
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if desktop.selectedID != missing.ID {
		t.Fatalf("Enter selected %d, want the focused asset %d", desktop.selectedID, missing.ID)
	}
	missingCard = requirePageButton(t, tester, desktop, assetsPage, missingLabel)
	if !strings.HasPrefix(missingCard.Description, "Selected. ") {
		t.Fatalf("keyboard selection was not exposed: %+v", missingCard)
	}
	availableCard = requirePageButton(t, tester, desktop, assetsPage, availableLabel)
	if strings.HasPrefix(availableCard.Description, "Selected. ") || cardHasFixtureRed(tester.Image(), availableCard.Bounds) {
		t.Fatal("the previously selected card still exposes its selection or cached pixels")
	}
}

func cardHasFixtureRed(pixels *image.RGBA, bounds ui.Rect) bool {
	card := image.Rect(int(math.Ceil(float64(bounds.X)))+8, int(math.Ceil(float64(bounds.Y)))+2,
		int(math.Floor(float64(bounds.X)))+58, int(math.Floor(float64(bounds.Y+bounds.H)))-2).Intersect(pixels.Bounds())
	for y := card.Min.Y; y < card.Max.Y; y++ {
		for x := card.Min.X; x < card.Max.X; x++ {
			pixel := pixels.RGBAAt(x, y)
			if pixel.R >= 210 && pixel.G <= 75 && pixel.B <= 75 && pixel.A == 255 {
				return true
			}
		}
	}
	return false
}

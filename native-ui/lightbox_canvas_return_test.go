package nativeui

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

func TestNativeLightboxReturnKeepsCanvasPosters(t *testing.T) {
	if !cachedPreviewFixtureSupported() {
		t.Skip("confined native previews require Linux or Windows")
	}
	input := chronolayout.Input{
		Nodes: []chronolayout.Node{
			{ID: "a", Width: 120, Height: 90}, {ID: "b", Width: 120, Height: 90},
			{ID: "c", Width: 120, Height: 90},
		},
		Edges: []chronolayout.Edge{{Source: "a", Target: "b"}},
	}
	fixture := seedNativeArrangeFixture(t, "Canvas preview return", input, nativeArrangeFixtureOptions{})
	if err := (&service.SettingsService{}).Set(fixture.path, canvasModeSetting, "edit"); err != nil {
		t.Fatal(err)
	}
	if err := (&service.ImageService{}).SetViewport(fixture.path, service.Viewport{Zoom: 1}); err != nil {
		t.Fatal(err)
	}
	d := NewDesktop(nil)
	dispatch := newQueuedDispatcher()
	d.attachDispatcher(dispatch)
	t.Cleanup(func() { closeDesktopAndWait(t, d) })
	var lookupCount atomic.Int32
	d.preview.canvasPosterLookup = func(ctx context.Context, session desktopPreviewSession, request service.PreviewRequest) (service.PreviewResult, error) {
		lookupCount.Add(1)
		return session.(*service.PreviewSession).LookupPosterRendition(ctx, request)
	}
	d.openRepository(fixture.path)
	awaitDesktopLoad(t, d, dispatch)
	tester := ui.NewTester(d.View, float32(1440), float32(960))
	tester.Frame()
	if err := openCanvasInJourney(tester); err != nil {
		t.Fatal(err)
	}
	awaitCanvasPosters(t, d, dispatch, tester, 3, 3)

	names := []string{"a.png", "b.png", "c.png"}
	points := make([]ui.Point, 0, len(names))
	before := tester.Image()
	for _, name := range names {
		card := canvasPointerCard(t, tester, fixture, name, false)
		point := ui.Point{X: card.X + card.W/2, Y: card.Y + card.H/2}
		pixel := before.RGBAAt(int(point.X), int(point.Y))
		if pixel.G < 110 || pixel.G > 130 || pixel.B < 170 || pixel.B > 190 {
			t.Fatalf("%s did not paint its fixture pixel before preview: %v", name, pixel)
		}
		points = append(points, point)
	}
	initialLookups := lookupCount.Load()
	tester.ClickAt(points[0])
	if err := tester.Focus("Preview"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeySpace)
	tester.Frame()
	awaitRepositoryPhase(t, dispatch, func() bool { return d.lightbox == nil || d.lightbox.bitmap == nil }, tester.Frame, "Lightbox image")
	if err := tester.Click("Show info panel"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if _, ok := tester.AccessByRole(ui.RoleRegion, "Image info"); !ok {
		t.Fatal("Lightbox image info is not visible")
	}
	showRelatedForTest(t, tester)
	related, ok := tester.AccessByRole(ui.RoleButton, "b.png")
	if !ok {
		t.Fatal("Lightbox related image control is not visible")
	}
	awaitLightboxRelatedPoster(t, d, dispatch, tester, canvasPosterKey{id: fixture.ids["b.png"]})
	pixel := tester.Image().RGBAAt(int(related.Bounds.X+related.Bounds.W/2), int(related.Bounds.Y+related.Bounds.H/2))
	if pixel.G < 110 || pixel.G > 130 || pixel.B < 170 || pixel.B > 190 {
		t.Fatalf("Lightbox related image did not paint its fixture pixel: %v", pixel)
	}
	tester.Key(0, ui.KeyEscape)
	tester.Advance(100 * time.Millisecond)
	tester.Frame()
	if d.lightbox != nil {
		t.Fatal("Escape did not close the Lightbox")
	}
	if !tester.Focused("Preview") {
		t.Fatal("Escape did not restore focus to the dock Preview button")
	}
	after := tester.Image()
	for i, point := range points {
		x, y := int(point.X), int(point.Y)
		if want, got := before.RGBAAt(x, y), after.RGBAAt(x, y); got != want {
			t.Errorf("%s changed first return pixel: got %v, want %v", names[i], got, want)
		}
	}
	tester.Key(0, ui.KeyTab)
	if !tester.Focused("Locate") {
		t.Fatal("Tab did not advance from Preview to Locate")
	}
	awaitCanvasPosters(t, d, dispatch, tester, 3, 3)
	if got := lookupCount.Load(); got != initialLookups {
		t.Errorf("Canvas poster lookup count increased after preview: %d -> %d", initialLookups, got)
	}
}

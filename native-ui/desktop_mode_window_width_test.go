package nativeui

import (
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"loom/internal/media"
	"loom/internal/service"
	"loom/internal/store"
	"loom/native-ui/chronolayout"
)

func TestNativeViewTransitionAndArrangeUseWindowWidthForTallBoard(t *testing.T) {
	var input chronolayout.Input
	for group := range 100 {
		root, child := fmt.Sprintf("%03da", group), fmt.Sprintf("%03db", group)
		input.Nodes = append(input.Nodes,
			chronolayout.Node{ID: root, Width: 420, Height: 780},
			chronolayout.Node{ID: child, Width: 400, Height: 720},
		)
		input.Edges = append(input.Edges, chronolayout.Edge{
			ID: root, Source: root, Target: child, PairingOrder: float64(group),
		})
	}
	for _, tc := range []struct {
		name, width      string
		windowW, windowH int
	}{
		{name: "automatic-wide", windowW: 1200, windowH: 800},
		{name: "automatic-minimum", windowW: 680, windowH: 480},
		{name: "explicit", width: "3959", windowW: 1200, windowH: 800},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := seedNativeArrangeFixture(t, "Tall View Board", input, nativeArrangeFixtureOptions{})
			settings := &service.SettingsService{}
			if err := settings.Set(fixture.path, canvasModeSetting, "edit"); err != nil {
				t.Fatal(err)
			}
			if err := settings.Set(fixture.path, arrangeLayoutWidthSetting, tc.width); err != nil {
				t.Fatal(err)
			}
			if err := (&service.ImageService{}).SetViewport(fixture.path, service.Viewport{Zoom: .303143}); err != nil {
				t.Fatal(err)
			}
			seedTallBoardSourceDimensions(t, fixture.path)
			d, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, tc.windowW, tc.windowH)
			host := committedCanvasBounds(t, tester)
			id := clickNativeCanvasMode(t, d, dispatcher, tester, "view")
			outcome, ok := d.owner.Outcome(id)
			if !ok || outcome.Status != commandSucceeded || outcome.Mode == nil {
				t.Fatalf("Edit-to-View outcome = %#v", outcome)
			}
			if d.workspace.Viewport.Zoom != .303143 {
				t.Fatalf("mode transition changed zoom to %g", d.workspace.Viewport.Zoom)
			}
			width := outcome.Mode.LayoutWidth
			stored, err := settings.Get(fixture.path, canvasViewLayoutWidthSetting)
			if err != nil || stored != canvasViewLayoutWidthValue(width) {
				t.Fatalf("stored width = %q (%v), want %g", stored, err, width)
			}
			switchedWidth := width
			arrangeID := clickNativeArrange(t, d, dispatcher, tester)
			arranged, found := d.owner.Outcome(arrangeID)
			if !found || arranged.Status != commandSucceeded || arranged.Arrange == nil {
				t.Fatalf("whole-Canvas View Arrange: %#v", arranged)
			}
			width = arranged.Arrange.LayoutWidth
			if width != switchedWidth || d.workspace.Viewport.Zoom != .303143 {
				t.Fatalf("Arrange changed View packing or zoom: width %g to %g, zoom %g", switchedWidth, width, d.workspace.Viewport.Zoom)
			}
			if tc.width != "" && canvasViewLayoutWidthValue(width) != tc.width {
				t.Fatalf("Arrange changed explicit width to %g", width)
			}
			if tc.width != "" {
				if stored != tc.width {
					t.Fatalf("explicit width = %q, want %q", stored, tc.width)
				}
				return
			}
			boxes, err := layoutCanvasMode(nativeGeometrySnapshot(t, fixture.path), "view", width, arranged.Arrange.GroupSpacing)
			if err != nil {
				t.Fatal(err)
			}
			bounds := modeBounds(boxes)
			fit, err := fitViewportForBoxes(boxes, float64(host.W), float64(host.H))
			if err != nil {
				t.Fatal(err)
			}
			fill := (bounds.right - bounds.left) * fit.Zoom / float64(host.W)
			t.Logf("overview uses %.1f%% of window width at %.3f zoom", fill*100, fit.Zoom)
			if fill < .65 || fill > 1 {
				t.Fatalf("overview uses %.1f%% of window width (packing width %.0f)", fill*100, width)
			}
		})
	}
}

// The fixture writer makes all source PNGs the same size. Seed their real
// dimensions in one transaction: this geometry test doesn't need 200
// discovery writes competing with the timed workspace open on Windows.
func seedTallBoardSourceDimensions(t *testing.T, path string) {
	t.Helper()
	size, err := media.SourceDimensions(filepath.Join(path, "000a.png"))
	if err != nil {
		t.Fatal(err)
	}
	repo, err := store.Bootstrap(path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = repo.DB.ExecContext(t.Context(), `UPDATE images SET width = ?, height = ?`, size.Width, size.Height)
	if err := errors.Join(err, repo.Close()); err != nil {
		t.Fatal(err)
	}
}

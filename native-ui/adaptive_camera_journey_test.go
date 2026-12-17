package nativeui

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

func TestNativeAdaptiveCameraAndPopoverC(t *testing.T) {
	for _, size := range [][2]int{{680, 480}, {1200, 800}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			fixture := seedNativeArrangeFixture(t, "Adaptive Camera Synthetic", chronolayout.Input{
				Nodes: []chronolayout.Node{{ID: "a", Width: 112, Height: 100}, {ID: "b", Width: 112, Height: 100}, {ID: "c", Width: 112, Height: 100}},
				Edges: []chronolayout.Edge{{Source: "a", Target: "b", PairingOrder: 1}},
			}, nativeArrangeFixtureOptions{})
			if err := (&service.SettingsService{}).Set(fixture.path, canvasModeSetting, "edit"); err != nil {
				t.Fatal(err)
			}
			// Separate the two later arrows from A→B so the real edge click is unambiguous.
			x, y, width, height := 544.0, 240.0, 112.0, 100.0
			if err := (&service.ImageService{}).SetGeometry(fixture.path, []service.GeometryUpdate{{
				ImageID: fixture.ids["c.png"], X: &x, Y: &y, W: &width, H: &height,
			}}); err != nil {
				t.Fatal(err)
			}
			if err := (&service.ImageService{}).SetViewport(fixture.path, service.Viewport{Zoom: .9, X: 26, Y: 84}); err != nil {
				t.Fatal(err)
			}
			observer := &canvasCurveRecorder{}
			d, q, tt := openNativeArrangeJourney(t, fixture.path, size[0], size[1], observer)
			host := committedCanvasBounds(t, tt)
			camera := d.workspace.Viewport
			geometry := nativeGeometrySnapshot(t, fixture.path)
			point := func(b ui.Rect) ui.Point { return ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2} }
			card := func(name string, mods ui.Modifiers, checked bool) {
				t.Helper()
				tt.Advance(time.Second) // prevent a second press from becoming a double-click
				testerClickAtWith(tt, mods, point(canvasPointerCard(t, tt, fixture, name, checked)))
				tt.Frame()
			}
			focus := func(label string) {
				t.Helper()
				for i := 0; i < 45; i++ {
					if tt.Focused(label) {
						return
					}
					tt.Key(0, ui.KeyTab)
				}
				t.Fatalf("Tab did not reach %q, tree: %q", label, tt.Texts())
			}
			click := func(label string) {
				t.Helper()
				node, ok := tt.AccessNamed(label)
				if !ok || node.Disabled {
					t.Fatalf("missing or unavailable %q; tree: %q", label, tt.Texts())
				}
				tt.ClickAt(point(node.Bounds))
				tt.Frame()
			}
			group, ok := tt.AccessByRole(ui.RoleGroup, "Camera")
			if !ok {
				t.Fatal("missing adaptive camera")
			}
			assertCamera := func(label string) {
				t.Helper()
				got, found := tt.AccessByRole(ui.RoleGroup, "Camera")
				if !found || got.Bounds != group.Bounds || committedCanvasBounds(t, tt) != host {
					t.Fatalf("camera or Canvas moved: camera=%+v want=%+v", got.Bounds, group.Bounds)
				}
				if _, found := tt.AccessByRole(ui.RoleButton, label); !found {
					t.Fatalf("missing primary %q: %q", label, tt.Texts())
				}
			}
			assertUnmoved := func() {
				t.Helper()
				if d.workspace.Viewport != camera {
					t.Fatalf("selection/linking changed camera: got %+v want %+v", d.workspace.Viewport, camera)
				}
			}
			assertRole := func(label string) {
				t.Helper()
				option, ok := tt.AccessByRole(ui.RoleRadio, label)
				if !ok || !option.Checked {
					t.Fatalf("pending role %q not selected: %+v", label, option)
				}
			}
			assertClosed := func(anchor int64) {
				t.Helper()
				if _, shown := tt.AccessByRole(ui.RoleGroup, "Pending link"); shown || d.selectedID != anchor || d.arrangeCommandID != 0 {
					t.Fatalf("closed link lost anchor or was not dismissed: %q", tt.Texts())
				}
			}
			assertEdge := func(source, target string) {
				t.Helper()
				for _, edge := range canvasRelationshipFixtureSnapshot(t, fixture.path).Relationships {
					if edge.SourceImageID == fixture.ids[source] && edge.DerivedImageID == fixture.ids[target] {
						return
					}
				}
				t.Fatalf("no committed link %s → %s", source, target)
			}
			history := countNativeArrangeHistory(t, fixture.path)
			assertCamera("Fit View")
			focus("Camera options")
			tt.Key(0, ui.KeyDown)
			if !tt.Focused("Reset Zoom") {
				t.Fatalf("empty camera menu didn't focus Reset Zoom: %q", tt.Texts())
			}
			if _, found := tt.AccessByRole(ui.RoleMenuItem, "Fit View"); found {
				t.Fatal("empty camera menu duplicates its primary")
			}
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if !tt.Focused("Camera options") {
				t.Fatal("Escape didn't restore camera trigger focus")
			}

			card("a.png", 0, false)
			assertCamera("Center Selection")
			focus("Camera options")
			tt.Key(0, ui.KeyDown)
			if !tt.Focused("Fit View") {
				t.Fatal("selected camera menu didn't put Fit View first")
			}
			menu, ok := tt.AccessByRole(ui.RoleMenu, "Camera actions")
			if !ok || menu.Bounds.X != group.Bounds.X {
				t.Fatalf("camera menu not aligned to the group: %v vs %v", menu.Bounds, group.Bounds)
			}
			tt.Key(0, ui.KeyDown)
			if !tt.Focused("Reset Zoom") {
				t.Fatal("Down didn't reach Reset Zoom")
			}
			tt.Key(0, ui.KeyEscape)
			focus("Start link")
			tt.Key(0, ui.KeyEnter)
			tt.Frame()
			assertRole("Destination")
			if !tt.Focused("Cancel link") {
				t.Fatal("arming from the keyboard lost the Start/Cancel focus")
			}
			tt.Key(0, ui.KeyTab)
			tt.Key(0, ui.KeyTab)
			if !tt.Focused("Source") {
				t.Fatal("Tab couldn't enter the pending link direction controls")
			}
			tt.Key(0, ui.KeySpace)
			tt.Frame()
			assertRole("Source")
			if !tt.Focused("Source") {
				t.Fatal("choosing a direction lost radio focus")
			}
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			assertClosed(fixture.ids["a.png"])
			if !tt.Focused("Start link") {
				t.Fatal("Escape didn't return focus to Start link")
			}
			click("Start link")
			click("Cancel link")
			assertClosed(fixture.ids["a.png"])
			if countNativeArrangeHistory(t, fixture.path) != history || !reflect.DeepEqual(geometry, nativeGeometrySnapshot(t, fixture.path)) {
				t.Fatal("staging and canceling wrote a relationship or geometry")
			}
			assertUnmoved()

			click("Start link")
			assertRole("Source") // same workspace remembers the last direction, as in Popover C
			click("Destination")
			card("b.png", 0, false) // existing A→B: cannot duplicate
			assertRole("Destination")
			if !tt.HasText("Link relationship failed") || !tt.HasText("This relationship already exists.") {
				t.Fatal("duplicate target was not rejected")
			}
			click("Source")
			card("b.png", 0, false) // B→A would create a cycle
			assertRole("Source")
			if !tt.HasText("Link relationship failed") || !tt.HasText("This relationship creates a cycle.") {
				t.Fatal("cyclic target was not rejected")
			}
			click("Destination")
			if d.currentWorkspaceRevealNotice().visible() {
				t.Fatal("changing direction kept the previous direction’s target error")
			}
			card("c.png", 0, false)
			if d.arrangeCommandID == 0 || d.currentCanvasConnectOnUI().tool != noCanvasConnect {
				t.Fatal("admitted relationship still advertises a cancellable target")
			}
			awaitCanvasEdit(t, d, q, tt, "Link relationship complete.")
			assertClosed(fixture.ids["a.png"])
			assertEdge("a.png", "c.png")

			card("c.png", 0, false)
			click("Start link")
			click("Source")
			card("b.png", 0, false)
			awaitCanvasEdit(t, d, q, tt, "Link relationship complete.")
			assertClosed(fixture.ids["c.png"])
			assertEdge("b.png", "c.png")
			assertUnmoved()
			card("b.png", ui.Shift, false)
			assertCamera("Center Selection")
			if _, found := tt.AccessNamed("Start link"); found {
				t.Fatal("group exposed a single-image link control")
			}
			var edgeID int64
			for _, edge := range canvasRelationshipFixtureSnapshot(t, fixture.path).Relationships {
				if edge.SourceImageID == fixture.ids["a.png"] && edge.DerivedImageID == fixture.ids["b.png"] {
					edgeID = edge.ID
				}
			}
			clickCanvasEdgeWithModifiers(t, d, tt, observer, edgeID, 0)
			assertCamera("Fit View")
			click("Reverse relationship")
			// Reversing which existing edge is selected is a transaction, not a Popover C direction.
			awaitCanvasEdit(t, d, q, tt, "Reverse relationship complete.")
			assertEdge("b.png", "a.png")
			if _, found := tt.AccessNamed("Pending link"); found {
				t.Fatal("Reverse opened the direction popover")
			}
			assertUnmoved()
			focus("Canvas viewport")
			tt.Key(ui.Cmd, ui.KeyZ)
			awaitCanvasEdit(t, d, q, tt, "Undo complete.")
			assertEdge("a.png", "b.png")
			assertUnmoved()

			card("a.png", 0, false)
			click("Start link")
			clickNativeCanvasMode(t, d, q, tt, string(workspaceToolbarView))
			assertCamera("Center Selection")
			assertClosed(fixture.ids["a.png"])
			for _, label := range []string{"Start link", "Auto Layout", "Reverse relationship"} {
				if _, found := tt.AccessNamed(label); found {
					t.Fatalf("View exposed %q", label)
				}
			}
			clickNativeCanvasMode(t, d, q, tt, string(workspaceToolbarEdit))
			assertCamera("Center Selection")
			assertClosed(fixture.ids["a.png"])
		})
	}
}

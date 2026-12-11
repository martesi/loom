package nativeui

import (
	"testing"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

func TestNativeViewArrangeRecentersWithoutChangingZoom(t *testing.T) {
	input := nativeThreeComponentModeInput()
	input.Nodes = append(input.Nodes, chronolayout.Node{ID: "loose", Width: 150, Height: 100})
	fixture := seedNativeArrangeFixture(t, "View Arrange camera", input, nativeArrangeFixtureOptions{layoutWidth: "1100", groupSpacing: "92"})
	api := &service.ImageService{}
	saved := service.Viewport{X: 70, Y: 120, Zoom: .9}
	if err := api.SetViewport(fixture.path, saved); err != nil {
		t.Fatal(err)
	}
	d, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1200, 800)
	host := committedCanvasBounds(t, tester)
	before := nativeGeometrySnapshot(t, fixture.path)
	history := countNativeArrangeHistory(t, fixture.path)
	id := clickNativeArrange(t, d, dispatcher, tester)
	outcome, ok := d.owner.Outcome(id)
	if !ok || outcome.Status != commandSucceeded || outcome.Arrange == nil {
		t.Fatalf("Arrange failed: %+v", outcome)
	}
	after := nativeGeometrySnapshot(t, fixture.path)
	boxes, err := layoutCanvasMode(after, "view", outcome.Arrange.LayoutWidth, outcome.Arrange.GroupSpacing)
	if err != nil {
		t.Fatal(err)
	}
	want, err := centeredViewportForBoxes(boxes, saved, float64(host.W), float64(host.H))
	if err != nil {
		t.Fatal(err)
	}
	if want == saved || want.Zoom != saved.Zoom {
		t.Fatalf("invalid same-zoom recenter fixture: %v vs %v", want, saved)
	}
	if d.workspace.Viewport != want || d.cameraCommandID == 0 {
		t.Fatalf("View Arrange camera: got %v, want %v", d.workspace.Viewport, want)
	}
	awaitCurrentCamera(t, d, dispatcher, tester, api, want)
	if d.workspace.Viewport != want {
		t.Fatalf("camera was not retained on completion: %v", d.workspace.Viewport)
	}
	assertNativeArrangePositions(t, fixture, fixture.input, outcome.Arrange.LayoutWidth, outcome.Arrange.GroupSpacing, outcome.Arrange.Canvas)
	if !serviceGeometryEqual(nativeImageByID(t, before, fixture.ids["loose.png"]).Geometry, nativeImageByID(t, after, fixture.ids["loose.png"]).Geometry) {
		t.Fatal("View Arrange moved a loose card")
	}
	assertNativeGeometryEqual(t, after, nativeGeometrySnapshot(t, fixture.path))
	if countNativeArrangeHistory(t, fixture.path) != history+1 {
		t.Fatal("View Arrange and its camera used more than one layout history entry")
	}
}

func TestNativeViewArrangeDoesNotReplaceNewerCamera(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "View Arrange newer camera", nativeThreeComponentModeInput(), nativeArrangeFixtureOptions{})
	d, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1200, 800)
	started, release := holdNativeArrangeCommit(t, d)
	id := clickNativeArrangeUntilRunning(t, d, tester)
	awaitSignal(t, started, "held View Arrange")
	newest := service.Viewport{X: 187, Y: 55, Zoom: 1.25}
	d.changeCamera(newest)
	release()
	awaitCommand(t, d.owner, id)
	for d.arrangeCommandID == id {
		awaitUpdate(t, dispatcher)()
		tester.Frame()
	}
	awaitCurrentCamera(t, d, dispatcher, tester, &service.ImageService{}, newest)
	if d.workspace.Viewport != newest {
		t.Fatalf("delayed Arrange replaced a newer camera: %v", d.workspace.Viewport)
	}
}

func TestNativeEditArrangeKeepsCamera(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Edit Arrange camera", nativeThreeComponentModeInput(), nativeArrangeFixtureOptions{})
	if err := (&service.SettingsService{}).Set(fixture.path, canvasModeSetting, "edit"); err != nil {
		t.Fatal(err)
	}
	saved := service.Viewport{X: 71, Y: 123, Zoom: .92}
	if err := (&service.ImageService{}).SetViewport(fixture.path, saved); err != nil {
		t.Fatal(err)
	}
	d, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1200, 800)
	clickNativeArrange(t, d, dispatcher, tester)
	persisted := mustGetNativeViewport(t, fixture.path)
	if d.workspace.Viewport != saved || persisted == nil || *persisted != saved || d.cameraCommandID != 0 {
		t.Fatalf("Edit Arrange changed the live or persisted camera: %v %v", d.workspace.Viewport, persisted)
	}
}

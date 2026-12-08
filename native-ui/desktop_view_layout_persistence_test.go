package nativeui

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

func nativeThreeComponentModeInput() chronolayout.Input {
	return chronolayout.Input{
		Nodes: []chronolayout.Node{
			{ID: "a-source", Width: 100, Height: 70}, {ID: "a-derived", Width: 100, Height: 70},
			{ID: "b-source", Width: 100, Height: 70}, {ID: "b-derived", Width: 100, Height: 70},
			{ID: "c-source", Width: 100, Height: 70}, {ID: "c-derived", Width: 100, Height: 70},
		},
		Edges: []chronolayout.Edge{
			{ID: "a", Source: "a-source", Target: "a-derived", PairingOrder: 1},
			{ID: "b", Source: "b-source", Target: "b-derived", PairingOrder: 2},
			{ID: "c", Source: "c-source", Target: "c-derived", PairingOrder: 3},
		},
	}
}

func TestNativeViewLayoutWidthPersistsAcrossReopen(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Native View Width Reopen", nativeThreeComponentModeInput(), nativeArrangeFixtureOptions{})
	settings := &service.SettingsService{}
	if err := settings.Set(fixture.path, canvasModeSetting, string(workspaceToolbarEdit)); err != nil {
		t.Fatal(err)
	}
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	tester.SetSize(720, 800)
	tester.Frame()
	tester.Frame()
	if desktop.workspace.LayoutWidthSetting != "" {
		t.Fatalf("fixture unexpectedly has arrange width %q", desktop.workspace.LayoutWidthSetting)
	}

	viewID := clickNativeCanvasMode(t, desktop, dispatcher, tester, string(workspaceToolbarView))
	viewOutcome, found := desktop.owner.Outcome(viewID)
	if !found || viewOutcome.Status != commandSucceeded || viewOutcome.Mode == nil {
		t.Fatalf("initial Edit-to-View transition = %#v found=%t", viewOutcome, found)
	}
	committedWidth := viewOutcome.Mode.LayoutWidth
	assertPersistedCanvasViewWidth(t, settings, fixture.path, committedWidth)
	assertNativeCardsMatchPersistedCanvas(t, desktop, tester)

	host := committedCanvasBounds(t, tester)
	viewport := desktop.workspace.Viewport
	centerX, centerY := float64(host.W)/2, float64(host.H)/2
	worldX, worldY := (centerX-viewport.X)/viewport.Zoom, (centerY-viewport.Y)/viewport.Zoom
	zoomed := service.Viewport{X: centerX - worldX*0.5, Y: centerY - worldY*0.5, Zoom: 0.5}
	desktop.changeCamera(zoomed)
	awaitCurrentCamera(t, desktop, dispatcher, tester, &service.ImageService{}, zoomed)

	if err := tester.Click("Recent"); err != nil {
		t.Fatalf("return to Recent before reopening: %v; texts=%q", err, tester.Texts())
	}
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	if desktop.workspace != nil || len(desktop.recent) != 1 {
		t.Fatalf("Recent did not clear the active workspace: workspace=%#v recent=%#v", desktop.workspace, desktop.recent)
	}
	recent := desktop.recent[0]
	row := fmt.Sprintf("%s, %s, %d images, %s", recent.Name, recent.Path, recent.ImageCount, recent.OpenedAt)
	if err := tester.Click(row); err != nil {
		t.Fatalf("reopen repository from Recent: %v; texts=%q", err, tester.Texts())
	}
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	if err := tester.Click("Canvas"); err != nil {
		t.Fatalf("open Canvas after reopen: %v; texts=%q", err, tester.Texts())
	}
	tester.Frame()
	tester.Frame()
	if desktop.workspace == nil || desktop.workspace.Mode != string(workspaceToolbarView) || desktop.workspace.LayoutWidthSetting != "" {
		t.Fatalf("reopened workspace mode/settings = %#v", desktop.workspace)
	}
	if !closeModeWidth(desktop.workspace.CanvasLayoutWidth, committedWidth) {
		t.Fatalf("reopened View width = %g, want persisted commit width %g", desktop.workspace.CanvasLayoutWidth, committedWidth)
	}
	assertPersistedCanvasViewWidth(t, settings, fixture.path, committedWidth)
	assertNativeCardsMatchPersistedCanvas(t, desktop, tester)

	reopenedHost := committedCanvasBounds(t, tester)
	resampledWidth := float64(reopenedHost.W) / desktop.workspace.Viewport.Zoom
	if closeModeWidth(resampledWidth, committedWidth) {
		t.Fatalf("reopen fixture did not distinguish the persisted width from host/zoom: %g == %g", resampledWidth, committedWidth)
	}
	snapshot := nativeGeometrySnapshot(t, fixture.path)
	persistedBoxes, err := layoutCanvasMode(snapshot, string(workspaceToolbarView), committedWidth, workspaceCanvasGroupSpacing(desktop.workspace))
	if err != nil {
		t.Fatal(err)
	}
	resampledBoxes, err := layoutCanvasMode(snapshot, string(workspaceToolbarView), resampledWidth, workspaceCanvasGroupSpacing(desktop.workspace))
	if err != nil {
		t.Fatal(err)
	}
	if reflect.DeepEqual(persistedBoxes, resampledBoxes) {
		t.Fatalf("reopen fixture does not distinguish persisted and resampled layouts: width=%g/%g", committedWidth, resampledWidth)
	}
}

func TestNativeViewArrangePersistsSampledLayoutWidth(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Native View Arrange Width", nativeThreeComponentModeInput(), nativeArrangeFixtureOptions{})
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	settings := &service.SettingsService{}
	host := committedCanvasBounds(t, tester)
	wantWidth := float64(host.W) / desktop.workspace.Viewport.Zoom

	id := clickNativeArrange(t, desktop, dispatcher, tester)
	outcome, found := desktop.owner.Outcome(id)
	if !found || outcome.Status != commandSucceeded || outcome.Arrange == nil || !outcome.Arrange.GeometryCommitted ||
		!closeModeWidth(outcome.Arrange.LayoutWidth, wantWidth) {
		t.Fatalf("View Arrange result = %#v found=%t, want committed width %g", outcome, found, wantWidth)
	}
	assertPersistedCanvasViewWidth(t, settings, fixture.path, wantWidth)
	if !closeModeWidth(desktop.workspace.CanvasLayoutWidth, wantWidth) {
		t.Fatalf("View Arrange render width = %g, want committed width %g", desktop.workspace.CanvasLayoutWidth, wantWidth)
	}
}

func TestNativeConfiguredViewWidthFeedsArrangeAndViewTransition(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Native configured View width", nativeThreeComponentModeInput(), nativeArrangeFixtureOptions{
		layoutWidth: "1800",
	})
	settings := &service.SettingsService{}
	if err := settings.Set(fixture.path, canvasModeSetting, string(workspaceToolbarEdit)); err != nil {
		t.Fatal(err)
	}
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	if desktop.workspace.LayoutWidthSetting != "1800" {
		t.Fatalf("configured View width loaded from %q, want 1800", desktop.workspace.LayoutWidthSetting)
	}

	arrangeID := clickNativeArrange(t, desktop, dispatcher, tester)
	arrange, found := desktop.owner.Outcome(arrangeID)
	if !found || arrange.Status != commandSucceeded || arrange.Arrange == nil || arrange.Arrange.LayoutWidth != 1800 {
		t.Fatalf("Arrange did not honor configured width 1800: %#v found=%t", arrange, found)
	}
	if configured, err := settings.Get(fixture.path, settingsViewWidthKey); err != nil || configured != "1800" {
		t.Fatalf("Arrange overwrote configured View width: %q, %v", configured, err)
	}
	lastUsed, err := settings.Get(fixture.path, canvasViewLayoutWidthSetting)
	if err != nil || parseCanvasLayoutWidth(lastUsed) != 1800 {
		t.Fatalf("Arrange did not persist last-used width separately: %q, %v", lastUsed, err)
	}

	viewID := clickNativeCanvasMode(t, desktop, dispatcher, tester, string(workspaceToolbarView))
	view, found := desktop.owner.Outcome(viewID)
	if !found || view.Status != commandSucceeded || view.Mode == nil || view.Mode.LayoutWidth != 1800 {
		t.Fatalf("View transition did not honor configured width 1800: %#v found=%t", view, found)
	}
	if configured, err := settings.Get(fixture.path, settingsViewWidthKey); err != nil || configured != "1800" {
		t.Fatalf("View transition overwrote configured View width: %q, %v", configured, err)
	}
	if desktop.workspace.LayoutWidthSetting != "1800" || desktop.workspace.CanvasLayoutWidth != 1800 {
		t.Fatalf("View transition lost configured width in workspace: configured=%q width=%g", desktop.workspace.LayoutWidthSetting, desktop.workspace.CanvasLayoutWidth)
	}
}

func assertPersistedCanvasViewWidth(t *testing.T, settings *service.SettingsService, path string, want float64) {
	t.Helper()
	configured, err := settings.Get(path, arrangeLayoutWidthSetting)
	if err != nil || configured != "" {
		t.Fatalf("View commit changed arrange_layout_width: value=%q err=%v", configured, err)
	}
	persisted, err := settings.Get(path, canvasViewLayoutWidthSetting)
	if err != nil || !closeModeWidth(parseCanvasLayoutWidth(persisted), want) {
		t.Fatalf("persisted canvas_view_layout_width = %q err=%v, want %g", persisted, err, want)
	}
}

func TestWorkspaceLoadsPersistedLayoutWidthOnlyForView(t *testing.T) {
	settings := map[string]string{
		canvasViewLayoutWidthSetting: "640",
	}
	getSetting := func(_ string, key string) (string, error) { return settings[key], nil }
	configured, width, err := loadWorkspaceCanvasLayoutWidth("repo", string(workspaceToolbarEdit), getSetting)
	if err != nil || configured != "" || width != 0 {
		t.Fatalf("Edit layout width loaded View-only setting: configured=%q width=%g err=%v", configured, width, err)
	}
	configured, width, err = loadWorkspaceCanvasLayoutWidth("repo", string(workspaceToolbarView), getSetting)
	if err != nil || configured != "" || width != 640 {
		t.Fatalf("View layout width = configured %q width %g err=%v, want 640", configured, width, err)
	}
	settings[arrangeLayoutWidthSetting] = "360"
	configured, width, err = loadWorkspaceCanvasLayoutWidth("repo", string(workspaceToolbarView), getSetting)
	if err != nil || configured != "360" || width != 640 {
		t.Fatalf("committed View width = configured %q width %g err=%v, want configured 360 and committed 640", configured, width, err)
	}
	settings[arrangeLayoutWidthSetting] = "invalid"
	configured, width, err = loadWorkspaceCanvasLayoutWidth("repo", string(workspaceToolbarView), getSetting)
	if err != nil || configured != "invalid" || width != 640 {
		t.Fatalf("invalid configured width did not fall back to persisted View width: configured=%q width=%g err=%v", configured, width, err)
	}
	configured, width, err = loadWorkspaceCanvasLayoutWidth("repo", string(workspaceToolbarEdit), getSetting)
	if err != nil || configured != "invalid" || width != 0 {
		t.Fatalf("Edit layout width used configured View width as its active width: configured=%q width=%g err=%v", configured, width, err)
	}
	delete(settings, canvasViewLayoutWidthSetting)
	configured, width, err = loadWorkspaceCanvasLayoutWidth("repo", string(workspaceToolbarView), getSetting)
	if err != nil || configured != "invalid" || width != 0 {
		t.Fatalf("View width without a committed projection = configured %q width %g err=%v", configured, width, err)
	}
	settings[arrangeLayoutWidthSetting] = "360"
	configured, width, err = loadWorkspaceCanvasLayoutWidth("repo", string(workspaceToolbarView), getSetting)
	if err != nil || configured != "360" || width != 0 {
		t.Fatalf("pending View width became active without a committed projection: configured=%q width=%g err=%v", configured, width, err)
	}
}

func TestWorkspaceLoadsCommittedProjectionGroupSpacingWithoutSettingsFallback(t *testing.T) {
	if got := persistedCanvasProjectionGroupSpacing(""); got != arrangeDefaultGroupSpacing {
		t.Fatalf("missing committed projection spacing = %g, want default %g", got, arrangeDefaultGroupSpacing)
	}
	if got := persistedCanvasProjectionGroupSpacing("invalid"); got != arrangeDefaultGroupSpacing {
		t.Fatalf("invalid committed projection spacing = %g, want default %g", got, arrangeDefaultGroupSpacing)
	}
	if got := persistedCanvasProjectionGroupSpacing("60"); got != 60 {
		t.Fatalf("committed projection spacing = %g, want 60", got)
	}
}

func TestNativeViewLayoutWidthSurvivesInvalidConfiguredWidthReopen(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Native View Width Invalid Setting", nativeThreeComponentModeInput(), nativeArrangeFixtureOptions{})
	settings := &service.SettingsService{}
	if err := settings.Set(fixture.path, arrangeLayoutWidthSetting, "invalid"); err != nil {
		t.Fatal(err)
	}
	if err := settings.Set(fixture.path, canvasModeSetting, string(workspaceToolbarEdit)); err != nil {
		t.Fatal(err)
	}
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	tester.SetSize(960, 800)
	tester.Frame()
	tester.Frame()
	host := committedCanvasBounds(t, tester)
	wantWidth := float64(host.W) / desktop.workspace.Viewport.Zoom

	viewID := clickNativeCanvasMode(t, desktop, dispatcher, tester, string(workspaceToolbarView))
	viewOutcome, found := desktop.owner.Outcome(viewID)
	if !found || viewOutcome.Status != commandSucceeded || viewOutcome.Mode == nil ||
		!closeModeWidth(viewOutcome.Mode.LayoutWidth, wantWidth) {
		t.Fatalf("View transition with invalid configured width = %#v found=%t, want sampled %g", viewOutcome, found, wantWidth)
	}
	if configured, err := settings.Get(fixture.path, arrangeLayoutWidthSetting); err != nil || configured != "invalid" {
		t.Fatalf("View transition changed invalid arrange_layout_width: value=%q err=%v", configured, err)
	}
	if persisted, err := settings.Get(fixture.path, canvasViewLayoutWidthSetting); err != nil || !closeModeWidth(parseCanvasLayoutWidth(persisted), wantWidth) {
		t.Fatalf("View fallback setting = %q err=%v, want %g", persisted, err, wantWidth)
	}
	setNativeWorkspaceZoom(t, desktop, dispatcher, tester, 0.5)
	closeDesktopAndWait(t, desktop)

	reopened, _, reopenedTester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	if reopened.workspace.Mode != string(workspaceToolbarView) || reopened.workspace.LayoutWidthSetting != "invalid" ||
		!closeModeWidth(reopened.workspace.CanvasLayoutWidth, wantWidth) {
		t.Fatalf("reopened invalid-setting View width = mode %q setting %q width %g, want View/%q/%g",
			reopened.workspace.Mode, reopened.workspace.LayoutWidthSetting, reopened.workspace.CanvasLayoutWidth, "invalid", wantWidth)
	}
	if configured, err := settings.Get(fixture.path, arrangeLayoutWidthSetting); err != nil || configured != "invalid" {
		t.Fatalf("reopen changed invalid arrange_layout_width: value=%q err=%v", configured, err)
	}
	if persisted := mustGetNativeViewport(t, fixture.path); persisted == nil || persisted.Zoom != 0.5 {
		t.Fatalf("zoomed camera was not preserved across close/reopen: %#v", persisted)
	}
	reopenedHost := committedCanvasBounds(t, reopenedTester)
	resampledWidth := float64(reopenedHost.W) / reopened.workspace.Viewport.Zoom
	if closeModeWidth(resampledWidth, wantWidth) {
		t.Fatalf("invalid-setting reopen does not distinguish saved and resampled widths: %g == %g", resampledWidth, wantWidth)
	}
	assertNativeCardsMatchPersistedCanvas(t, reopened, reopenedTester)
}

func assertNativeCardsMatchPersistedCanvas(t *testing.T, desktop *Desktop, tester *ui.Tester) {
	t.Helper()
	host, found := tester.AccessByRole(ui.RoleRegion, "Canvas viewport")
	if !found {
		t.Fatal("Canvas viewport is missing")
	}
	snapshot := nativeGeometrySnapshot(t, desktop.workspace.Repository.Path)
	for _, image := range desktop.workspace.Canvas.Images {
		geometry := nativeImageByID(t, snapshot, image.ID).Geometry
		if geometry.X == nil || geometry.Y == nil {
			t.Fatalf("View image %d has no committed geometry: %#v", image.ID, geometry)
		}
		card := nativeCanvasCardBounds(t, tester, image)
		assertNativeCardMatchesCanvasGeometry(t, card, host.Bounds, desktop.workspace.Viewport, image)
	}
}

func setNativeWorkspaceZoom(
	t *testing.T,
	desktop *Desktop,
	dispatcher *queuedDispatcher,
	tester *ui.Tester,
	zoom float64,
) {
	t.Helper()
	host := committedCanvasBounds(t, tester)
	viewport := desktop.workspace.Viewport
	centerX, centerY := float64(host.W)/2, float64(host.H)/2
	worldX, worldY := (centerX-viewport.X)/viewport.Zoom, (centerY-viewport.Y)/viewport.Zoom
	viewport = service.Viewport{X: centerX - worldX*zoom, Y: centerY - worldY*zoom, Zoom: zoom}
	desktop.changeCamera(viewport)
	awaitCurrentCamera(t, desktop, dispatcher, tester, &service.ImageService{}, viewport)
}

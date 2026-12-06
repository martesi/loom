package nativeui

import (
	"context"
	"errors"
	"fmt"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
)

type zoomJourneySnapshot struct {
	placements    map[int64]zoomJourneyPlacement
	relationships []service.RelationshipInfo
}

const (
	zoomJourneyCardWidth  float32 = 220
	zoomJourneyCardHeight float32 = 81
)

type zoomJourneyPlacement struct {
	placed bool
	x      float64
	y      float64
	w      float64
	h      float64
}

type zoomJourneyCanvas struct {
	originX   float32
	originY   float32
	originSet bool
}

type signaledShutdownContext struct {
	context.Context
	waiting   chan struct{}
	mu        sync.Mutex
	doneCalls int
}

// Done signals when WaitForShutdown reaches its command-owner wait.
func (c *signaledShutdownContext) Done() <-chan struct{} {
	c.mu.Lock()
	c.doneCalls++
	if c.doneCalls == 3 {
		close(c.waiting)
	}
	c.mu.Unlock()
	return c.Context.Done()
}

func TestNativeZoomButtonsPersistWailsViewportAndDrain(t *testing.T) {
	isolateConfigDir(t)
	repositoryPath, placedID := createZoomJourneyRepository(t)
	serviceAPI := &service.ImageService{}
	initial := service.Viewport{X: 23.5, Y: 155.25, Zoom: 0.08}
	if err := serviceAPI.SetViewport(repositoryPath, initial); err != nil {
		t.Fatal(err)
	}
	baseline := snapshotZoomJourney(t, repositoryPath)
	if placed := baseline.placements[placedID]; placed.w != 252.25 || placed.h != 164.75 {
		t.Fatalf("fixture stored placement size = %#v, want 252.25×164.75", placed)
	}

	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	desktop.openRepository(repositoryPath)
	awaitDesktopLoad(t, desktop, dispatcher)
	tester := ui.NewTester(desktop.View, 1200, 800)
	tester.Frame()
	if err := tester.Click("Canvas"); err != nil {
		t.Fatalf("open Canvas page: %v; texts=%q", err, tester.Texts())
	}
	canvas := &zoomJourneyCanvas{}
	canvas.assert(t, desktop, tester, placedID, 40, 35, initial)
	writeScreenshot(t, "native-camera-zoom", tester.Image())

	want := clickAndAwaitZoom(t, desktop, dispatcher, tester, serviceAPI, canvas, placedID, "Zoom in", "+", 1.2, 40, 35)
	if want.Zoom >= 0.1 {
		t.Fatalf("initial zoom below 0.1 was raised to the native minimum: got=%#v", want)
	}
	want = clickAndAwaitZoom(t, desktop, dispatcher, tester, serviceAPI, canvas, placedID, "Zoom out", "−", 1/1.2, 40, 35)
	if want != initial {
		t.Fatalf("one zoom-in and zoom-out did not restore the full saved viewport: got=%#v want=%#v", want, initial)
	}
	for click := 0; click < 3; click++ {
		want = clickAndAwaitZoom(t, desktop, dispatcher, tester, serviceAPI, canvas, placedID, "Zoom out", "−", 1/1.2, 40, 35)
	}
	if want.Zoom != 0.05 || want.X != initial.X || want.Y != initial.Y {
		t.Fatalf("zoom-out clamp did not match Wails bounds or preserve translation: %#v", want)
	}
	lowerClamp := want
	want = clickAndAwaitZoom(t, desktop, dispatcher, tester, serviceAPI, canvas, placedID, "Zoom out", "−", 1/1.2, 40, 35)
	if want != lowerClamp {
		t.Fatalf("repeated zoom-out at the lower clamp changed the full viewport: got=%#v want=%#v", want, lowerClamp)
	}

	upper := service.Viewport{X: -42.5, Y: 150.75, Zoom: 3.9}
	desktop.changeCamera(upper)
	awaitCurrentCamera(t, desktop, dispatcher, tester, serviceAPI, upper)
	canvas.assert(t, desktop, tester, placedID, 40, 35, upper)
	want = clickAndAwaitZoom(t, desktop, dispatcher, tester, serviceAPI, canvas, placedID, "Zoom in", "+", 1.2, 40, 35)
	if want.Zoom != 4 || want.X != upper.X || want.Y != upper.Y {
		t.Fatalf("zoom-in clamp did not match Wails bounds or preserve translation: %#v", want)
	}
	upperClamp := want
	want = clickAndAwaitZoom(t, desktop, dispatcher, tester, serviceAPI, canvas, placedID, "Zoom in", "+", 1.2, 40, 35)
	if want != upperClamp {
		t.Fatalf("repeated zoom-in at the upper clamp changed the full viewport: got=%#v want=%#v", want, upperClamp)
	}

	positiveOutOfRange := service.Viewport{X: upper.X, Y: upper.Y, Zoom: 6}
	desktop.changeCamera(positiveOutOfRange)
	awaitCurrentCamera(t, desktop, dispatcher, tester, serviceAPI, positiveOutOfRange)
	canvas.assert(t, desktop, tester, placedID, 40, 35, positiveOutOfRange)
	want = clickAndAwaitZoom(t, desktop, dispatcher, tester, serviceAPI, canvas, placedID, "Zoom out", "−", 1/1.2, 40, 35)
	if want.Zoom != 4 || want.X == 0 || want.Y == 0 || want.X != positiveOutOfRange.X || want.Y != positiveOutOfRange.Y {
		t.Fatalf("zoom-out from saved positive out-of-range viewport did not clamp to 4: %#v", want)
	}
	want = clickAndAwaitZoom(t, desktop, dispatcher, tester, serviceAPI, canvas, placedID, "Zoom out", "−", 1/1.2, 40, 35)

	firstCameraID, intermediateCameraID, finalCameraID, finalSaveStarted, releaseRapidSave, releaseFinalSave :=
		queueRapidZoomInputs(t, desktop, tester, canvas, placedID, want)
	finalViewport := desktop.owner.CurrentCameraOutcome().Camera
	if firstCameraID == finalCameraID {
		t.Fatal("rapid zoom inputs did not accept a distinct final camera command")
	}
	if err := tester.Click("Recent"); err != nil {
		t.Fatalf("queue Back while the real viewport save is held: %v", err)
	}
	desktop.stateMu.Lock()
	navigationID := desktop.activeID
	desktop.stateMu.Unlock()
	if navigationID == 0 {
		t.Fatal("Back did not accept a navigation command while the final camera save was held")
	}
	if desktop.workspace == nil || !desktop.loading {
		t.Fatalf("Back did not wait with the workspace mounted: loading=%t workspace=%#v", desktop.loading, desktop.workspace)
	}

	// Keep Back queued first behind the earlier save, then hold the distinct final save.
	releaseRapidSave()
	awaitCommand(t, desktop.owner, firstCameraID)
	if intermediateCameraID != 0 && intermediateCameraID != finalCameraID {
		awaitCommand(t, desktop.owner, intermediateCameraID)
	}
	awaitSignal(t, finalSaveStarted, "held final rapid camera save")
	if outcome, found := desktop.owner.Outcome(navigationID); found {
		t.Fatalf("Back completed before the final accepted viewport save: %#v", outcome)
	}
	releaseFinalSave()
	awaitCommand(t, desktop.owner, finalCameraID)
	awaitCommand(t, desktop.owner, navigationID)
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	backViewport := getStoredZoomViewport(t, serviceAPI, repositoryPath)
	finalOutcome, found := desktop.owner.Outcome(finalCameraID)
	if !found || finalOutcome.Status != commandSucceeded || backViewport != finalViewport {
		t.Fatalf("Back did not save the final accepted full viewport: got=%#v final=%#v outcome=%#v found=%t",
			backViewport, finalViewport, finalOutcome, found)
	}
	assertZoomJourneyUnchanged(t, repositoryPath, baseline)

	recentLabel := fmt.Sprintf("Native Zoom Fixture, %s, 2 images, Opened just now", repositoryPath)
	if err := tester.Click(recentLabel); err != nil {
		t.Fatalf("reopen repository after Back: %v; texts=%q", err, tester.Texts())
	}
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	if err := tester.Click("Canvas"); err != nil {
		t.Fatalf("reopen Canvas page: %v", err)
	}
	tester.Frame()
	if desktop.workspace == nil || desktop.workspace.Viewport != backViewport {
		t.Fatalf("reopened viewport = %#v; want full persisted viewport %#v", desktop.workspace, backViewport)
	}
	canvas.assert(t, desktop, tester, placedID, 40, 35, backViewport)

	closeSaveStarted, releaseCloseSave := installHeldZoomSave(t, desktop)
	if err := tester.Click("−"); err != nil {
		t.Fatalf("start held close-drain zoom save: %v", err)
	}
	tester.Frame()
	closeFirstID := desktop.cameraCommandID
	awaitSignal(t, closeSaveStarted, "held real close-drain camera save")
	closeFinal := zoomJourneyNext(backViewport, 1/1.2)
	if err := tester.Click("−"); err != nil {
		t.Fatalf("accept final zoom while close-drain save is held: %v", err)
	}
	tester.Frame()
	closeFinalID := desktop.cameraCommandID
	closeFinal = zoomJourneyNext(closeFinal, 1/1.2)
	canvas.assert(t, desktop, tester, placedID, 40, 35, closeFinal)
	if closeFinalID == 0 || closeFinalID == closeFirstID {
		t.Fatalf("close-drain zoom was not accepted after the held save: first=%d final=%d", closeFirstID, closeFinalID)
	}

	desktop.Close()
	desktop.stateMu.Lock()
	shutdownReady := desktop.shutdownReady
	noOwnerWorkDone := desktop.noOwnerWorkDone
	desktop.stateMu.Unlock()
	if shutdownReady == nil || noOwnerWorkDone == nil {
		t.Fatalf("Close did not publish shutdown readiness channels: ready=%v no-owner=%v", shutdownReady != nil, noOwnerWorkDone != nil)
	}
	awaitSignal(t, shutdownReady, "desktop shutdown readiness")
	awaitSignal(t, noOwnerWorkDone, "desktop non-owner work drain")
	desktop.stateMu.Lock()
	shutdownDone := desktop.shutdownDone
	desktop.stateMu.Unlock()
	if shutdownDone == nil {
		t.Fatal("Close did not publish the command-owner shutdown channel")
	}
	select {
	case <-shutdownDone:
		t.Fatal("command owner drained while the real camera save remained held")
	default:
	}

	shutdown := make(chan error, 1)
	shutdownWaiting := make(chan struct{})
	shutdownContext, cancelShutdown := context.WithCancel(context.Background())
	t.Cleanup(cancelShutdown)
	waitCtx := &signaledShutdownContext{Context: shutdownContext, waiting: shutdownWaiting}
	go func() { shutdown <- desktop.WaitForShutdown(waitCtx) }()
	awaitSignal(t, shutdownWaiting, "WaitForShutdown to enter its command-owner wait")
	cancelShutdown()
	select {
	case err := <-shutdown:
		if !errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), "accepted native repository work may still be running") {
			t.Fatalf("shutdown wait at the held command-owner stage = %v, want canceled owner-wait diagnostic", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("WaitForShutdown did not observe cancellation while the camera save was held")
	}
	releaseCloseSave()
	drainCtx, cancelDrain := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancelDrain()
	if err := desktop.WaitForShutdown(drainCtx); err != nil {
		t.Fatalf("drain accepted camera saves on close: %v", err)
	}
	if got := getStoredZoomViewport(t, serviceAPI, repositoryPath); got != closeFinal {
		t.Fatalf("final close-drained SQLite viewport = %#v, want %#v", got, closeFinal)
	}
	assertZoomJourneyUnchanged(t, repositoryPath, baseline)
}

func createZoomJourneyRepository(t *testing.T) (string, int64) {
	t.Helper()
	repositoryPath := filepath.Join(t.TempDir(), "Native Zoom Fixture")
	if err := os.MkdirAll(repositoryPath, 0o755); err != nil {
		t.Fatal(err)
	}
	writePNG(t, filepath.Join(repositoryPath, "placed.png"), color.RGBA{R: 180, G: 90, B: 60, A: 255})
	writePNG(t, filepath.Join(repositoryPath, "related.png"), color.RGBA{R: 40, G: 100, B: 160, A: 255})
	repo, err := store.Bootstrap(repositoryPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ScanAndRegisterImages(context.Background()); err != nil {
		_ = repo.Close()
		t.Fatal(err)
	}
	images, err := repo.ListImages()
	if err != nil {
		_ = repo.Close()
		t.Fatal(err)
	}
	var placedID, relatedID int64
	for _, image := range images {
		switch filepath.Base(image.FilePath) {
		case "placed.png":
			placedID = image.ID
		case "related.png":
			relatedID = image.ID
		}
	}
	if placedID == 0 || relatedID == 0 {
		_ = repo.Close()
		t.Fatalf("fixture image IDs: placed=%d related=%d", placedID, relatedID)
	}
	if err := repo.SetCanvasPosition(placedID, 40, 35); err != nil {
		_ = repo.Close()
		t.Fatal(err)
	}
	if err := repo.SetCanvasSize(placedID, 252.25, 164.75); err != nil {
		_ = repo.Close()
		t.Fatal(err)
	}
	if _, err := repo.LinkSource(placedID, relatedID); err != nil {
		_ = repo.Close()
		t.Fatal(err)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	return repositoryPath, placedID
}

func clickAndAwaitZoom(
	t *testing.T,
	desktop *Desktop,
	dispatcher *queuedDispatcher,
	tester *ui.Tester,
	serviceAPI *service.ImageService,
	canvas *zoomJourneyCanvas,
	placedID int64,
	name, label string,
	factor, canvasX, canvasY float64,
) service.Viewport {
	t.Helper()
	current := desktop.workspace.Viewport
	want := zoomJourneyNext(current, factor)
	if err := tester.Click(label); err != nil {
		t.Fatalf("click %s native zoom button: %v; texts=%q", name, err, tester.Texts())
	}
	tester.Frame()
	canvas.assert(t, desktop, tester, placedID, canvasX, canvasY, want)
	awaitCurrentCamera(t, desktop, dispatcher, tester, serviceAPI, want)
	return want
}

func zoomJourneyNext(current service.Viewport, factor float64) service.Viewport {
	current.Zoom = math.Max(0.05, math.Min(4, current.Zoom*factor))
	return current
}

func awaitCurrentCamera(
	t *testing.T,
	desktop *Desktop,
	dispatcher *queuedDispatcher,
	tester *ui.Tester,
	serviceAPI *service.ImageService,
	want service.Viewport,
) {
	t.Helper()
	id := desktop.cameraCommandID
	if id == 0 {
		t.Fatal("native zoom did not enqueue a viewport save")
	}
	awaitCommand(t, desktop.owner, id)
	awaitCameraStatus(t, desktop, dispatcher, tester, "Camera saved.")
	if got := getStoredZoomViewport(t, serviceAPI, desktop.workspace.Repository.Path); got != want {
		t.Fatalf("accepted full viewport in SQLite = %#v, want %#v", got, want)
	}
}

func (canvas *zoomJourneyCanvas) assert(
	t *testing.T,
	desktop *Desktop,
	tester *ui.Tester,
	placedID int64,
	canvasX, canvasY float64,
	want service.Viewport,
) {
	t.Helper()
	if desktop.workspace == nil || desktop.workspace.Viewport != want {
		t.Fatalf("native workspace viewport = %#v, want full viewport %#v", desktop.workspace, want)
	}
	if !tester.HasText(fmt.Sprintf("Canvas · 1 placed · 1 relationships · camera %.2f×", want.Zoom)) {
		t.Fatalf("native camera zoom label does not match %.2f: %q", want.Zoom, tester.Texts())
	}
	label := fmt.Sprintf("placed.png · %d", placedID)
	card, found := tester.AccessByRole(ui.RoleButton, label)
	if !found || card.Bounds.W <= 0 || card.Bounds.H <= 0 {
		t.Fatalf("placed canvas card is not present in Tester accessibility bounds: card=%#v found=%t", card, found)
	}
	if math.Abs(float64(card.Bounds.W-zoomJourneyCardWidth)) > 0.01 ||
		math.Abs(float64(card.Bounds.H-zoomJourneyCardHeight)) > 0.01 {
		t.Fatalf("placed canvas card bounds size = %.2f×%.2f, want native 220×81: %#v",
			card.Bounds.W, card.Bounds.H, card.Bounds)
	}
	localX := float32(canvasX*want.Zoom + want.X)
	localY := float32(canvasY*want.Zoom + want.Y)
	// MyGo exposes the card bounds but not the canvas-host bounds. Measure the
	// initial origin and verify relative card movement, not absolute host position.
	if !canvas.originSet {
		canvas.originX = card.Bounds.X - localX
		canvas.originY = card.Bounds.Y - localY
		canvas.originSet = true
	}
	wantX := canvas.originX + localX
	wantY := canvas.originY + localY
	if math.Abs(float64(card.Bounds.X-wantX)) > 0.01 || math.Abs(float64(card.Bounds.Y-wantY)) > 0.01 {
		t.Fatalf("native canvas card bounds = %#v; want position (%.2f, %.2f) using measured canvas origin and full viewport %#v",
			card.Bounds, wantX, wantY, want)
	}
}

func queueRapidZoomInputs(
	t *testing.T,
	desktop *Desktop,
	tester *ui.Tester,
	canvas *zoomJourneyCanvas,
	placedID int64,
	current service.Viewport,
) (uint64, uint64, uint64, <-chan struct{}, func(), func()) {
	t.Helper()
	firstWant := zoomJourneyNext(current, 1.2)
	intermediateWant := zoomJourneyNext(firstWant, 1.2)
	finalWant := zoomJourneyNext(intermediateWant, 1/1.2)
	if firstWant == finalWant {
		t.Fatalf("rapid sequence must distinguish its first and final viewports: first=%#v final=%#v", firstWant, finalWant)
	}
	started, releaseFirst, finalStarted, releaseFinal := installHeldZoomSaves(t, desktop, finalWant)
	if err := tester.Click("+"); err != nil {
		t.Fatalf("first rapid native zoom input: %v", err)
	}
	tester.Frame()
	firstID := desktop.cameraCommandID
	canvas.assert(t, desktop, tester, placedID, 40, 35, firstWant)
	awaitSignal(t, started, "held real rapid camera save")

	if err := tester.Click("+"); err != nil {
		t.Fatalf("intermediate rapid native zoom input: %v", err)
	}
	tester.Frame()
	intermediateID := desktop.cameraCommandID
	canvas.assert(t, desktop, tester, placedID, 40, 35, intermediateWant)

	if err := tester.Click("−"); err != nil {
		t.Fatalf("final rapid native zoom input: %v", err)
	}
	tester.Frame()
	finalID := desktop.cameraCommandID
	canvas.assert(t, desktop, tester, placedID, 40, 35, finalWant)
	if firstID == 0 || intermediateID == 0 || finalID == 0 || firstID == intermediateID || intermediateID == finalID {
		t.Fatalf("rapid zoom inputs did not each receive accepted command identities: first=%d intermediate=%d final=%d",
			firstID, intermediateID, finalID)
	}
	if latest := desktop.owner.CurrentCameraOutcome(); latest.ID != finalID || latest.Camera != finalWant {
		t.Fatalf("camera owner did not retain the final full rapid viewport: got=%#v want id=%d camera=%#v", latest, finalID, finalWant)
	}
	return firstID, intermediateID, finalID, finalStarted, releaseFirst, releaseFinal
}

func installHeldZoomSaves(
	t *testing.T,
	desktop *Desktop,
	finalViewport service.Viewport,
) (<-chan struct{}, func(), <-chan struct{}, func()) {
	t.Helper()
	firstStarted, releaseFirst := make(chan struct{}), make(chan struct{})
	finalStarted, releaseFinal := make(chan struct{}), make(chan struct{})
	var firstOnce, finalOnce sync.Once
	var releaseFirstOnce, releaseFinalOnce sync.Once
	releaseFirstGate := func() { releaseFirstOnce.Do(func() { close(releaseFirst) }) }
	releaseFinalGate := func() { releaseFinalOnce.Do(func() { close(releaseFinal) }) }
	t.Cleanup(releaseFirstGate)
	t.Cleanup(releaseFinalGate)
	realExecute := desktop.executeRepositoryCommand
	desktop.owner.setExecutor(func(command repositoryCommand) (commandStatus, error) {
		if command.kind == setCameraCommand {
			firstOnce.Do(func() {
				close(firstStarted)
				<-releaseFirst
			})
			if command.camera == finalViewport {
				finalOnce.Do(func() {
					close(finalStarted)
					<-releaseFinal
				})
			}
		}
		return realExecute(command)
	})
	return firstStarted, releaseFirstGate, finalStarted, releaseFinalGate
}

func installHeldZoomSave(t *testing.T, desktop *Desktop) (<-chan struct{}, func()) {
	t.Helper()
	started, release := make(chan struct{}), make(chan struct{})
	var startedOnce, releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(release) }) })
	realExecute := desktop.executeRepositoryCommand
	desktop.owner.setExecutor(func(command repositoryCommand) (commandStatus, error) {
		if command.kind == setCameraCommand {
			startedOnce.Do(func() {
				close(started)
				<-release
			})
		}
		return realExecute(command)
	})
	return started, func() { releaseOnce.Do(func() { close(release) }) }
}

func getStoredZoomViewport(t *testing.T, serviceAPI *service.ImageService, repositoryPath string) service.Viewport {
	t.Helper()
	got, err := serviceAPI.GetViewport(repositoryPath)
	if err != nil || got == nil {
		t.Fatalf("read full persisted viewport: %#v, %v", got, err)
	}
	return *got
}

func snapshotZoomJourney(t *testing.T, repositoryPath string) zoomJourneySnapshot {
	t.Helper()
	canvas, err := (&service.ImageService{}).LoadCanvas(repositoryPath)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := zoomJourneySnapshot{
		placements:    make(map[int64]zoomJourneyPlacement, len(canvas.Images)),
		relationships: append([]service.RelationshipInfo(nil), canvas.Relationships...),
	}
	for _, image := range canvas.Images {
		snapshot.placements[image.ID] = zoomJourneyPlacement{
			placed: image.Placed, x: image.CanvasX, y: image.CanvasY,
			w: image.CanvasW, h: image.CanvasH,
		}
	}
	return snapshot
}

func assertZoomJourneyUnchanged(t *testing.T, repositoryPath string, want zoomJourneySnapshot) {
	t.Helper()
	got := snapshotZoomJourney(t, repositoryPath)
	if len(got.placements) != len(want.placements) || len(got.relationships) != len(want.relationships) {
		t.Fatalf("zoom changed fixture placement or relationship counts: got=%#v want=%#v", got, want)
	}
	for id, placement := range want.placements {
		if got.placements[id] != placement {
			t.Fatalf("zoom changed image %d placement: got=%#v want=%#v", id, got.placements[id], placement)
		}
	}
	if !reflect.DeepEqual(got.relationships, want.relationships) {
		t.Fatalf("zoom changed relationship rows: got=%#v want=%#v", got.relationships, want.relationships)
	}
}

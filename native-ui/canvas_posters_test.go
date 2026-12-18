package nativeui

import (
	"context"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
	"loom/native-ui/chronolayout"
)

func TestCanvasVisiblePosterDemandKeepsAllEligibleCards(t *testing.T) {
	makeBox := func(id int64, bounds ui.Rect) displayedCanvasBox {
		return displayedCanvasBox{item: service.ImageInfo{ID: id, Placed: true}, bounds: bounds}
	}
	visible := ui.Rect{X: -10, Y: 3, W: 30, H: 20}
	boxes := []displayedCanvasBox{
		makeBox(1, ui.Rect{X: 100, W: 10, H: 10}),
		makeBox(2, ui.Rect{X: -10, W: 10, H: 10}),
		makeBox(3, ui.Rect{Y: float32(math.NaN()), W: 10, H: 10}),
		makeBox(4, visible),
		makeBox(5, visible),
		makeBox(6, ui.Rect{X: 40, Y: 20, H: 15}),
	}
	boxes[3].item.Missing = true
	boxes[4].item.Placed = false
	const count = 1103 // stills, plus one video below
	focusID := int64(10 + count)
	for id := int64(10); id <= focusID; id++ {
		box := makeBox(id, visible)
		if id == 10 {
			box.item.FilePath = "poster.mp4"
		}
		boxes = append(boxes, box, box)
	}
	keys := visibleCanvasPosterKeys(boxes, 100, 100, 0, nil)
	if len(keys) != count || keys[0] != (canvasPosterKey{id: 11}) {
		t.Fatalf("visible keys = %#v", keys)
	}
	for i, key := range keys {
		if key.id != int64(i+11) {
			t.Fatalf("demand order after culling and deduplication = %#v", keys)
		}
	}
	if keys := visibleCanvasPosterKeys(boxes, 0, 100, 0, nil); len(keys) != 0 {
		t.Fatalf("zero-size canvas demanded posters %v", keys)
	}
	focused := visibleCanvasPosterKeys(boxes, 100, 100, focusID, nil)
	if len(focused) != count || focused[0].id != focusID || !reflect.DeepEqual(focused[1:], keys[:count-1]) {
		t.Fatalf("selection changed the rest of visible demand: %v", focused)
	}
	if hidden := visibleCanvasPosterKeys(boxes, 100, 100, 1, nil); !reflect.DeepEqual(hidden, keys) {
		t.Fatalf("offscreen selection changed visible demand: %v", hidden)
	}
	if edit := visibleCanvasPosterKeys(boxes, 100, 100, 0, map[int64]bool{5: true}); len(edit) != count+1 || edit[0].id != 5 {
		t.Fatalf("Edit lost visible restored poster demand: %v", edit[:min(len(edit), 2)])
	}
}

func TestCanvasPosterQueueDrainsPastOldVisibleLimit(t *testing.T) {
	const count = 1103
	keys := make([]canvasPosterKey, count)
	for i := range keys {
		keys[i] = canvasPosterKey{id: int64(i + 1)}
	}
	path := t.TempDir()
	worker := &desktopPreview{repository: path, repoGen: 1, wake: make(chan struct{}, 1)}
	workspace := &WorkspaceData{Canvas: &service.CanvasData{}}
	workspace.Repository.Path = path
	desktop := &Desktop{workspace: workspace, page: canvasPage, preview: worker}
	scope := posterScope{canvas: workspace.Canvas}
	desktop.runOnUI(func() { desktop.setPosterScopeOnUI(scope, keys) })
	pixels := image.NewRGBA(image.Rect(0, 0, 3, 2))
	for i, key := range keys {
		work, _, ok := worker.nextCanvasPoster()
		if !ok || work.key != key || work.compact != (i >= canvasPosterLimit) {
			t.Fatalf("work %d = %+v, found %v", i, work, ok)
		}
		worker.finishCanvasPosterLocked(work)
		desktop.runOnUI(func() {
			if !desktop.commitCanvasPosterOnUI(worker, work, pixels, nil, nil, canvasDetailNone) {
				t.Fatalf("Canvas rejected thumbnail %d", i)
			}
		})
	}
	if desktop.canvasPosterOnUI(keys[count-1]) == nil || len(desktop.canvasPosterBitmaps) != count {
		t.Fatal("the end of the thumbnail queue did not reach the Canvas")
	}
	if _, _, ok := worker.nextCanvasPoster(); ok {
		t.Fatal("completed thumbnails were queued a second time")
	}
	selected := canvasPosterKey{id: count + 1}
	worker.setPosterDemand(scope, []canvasPosterKey{selected, keys[count-1]}, nil, nil)()
	if work, _, ok := worker.nextCanvasPoster(); !ok || work.key != selected {
		t.Fatalf("new selected card was not first: %+v, %v", work, ok)
	}
}

func TestCanvasPosterScopeChangeCancelsAndRejectsLateResult(t *testing.T) {
	worker := &desktopPreview{repository: t.TempDir(), repoGen: 1, wake: make(chan struct{}, 1)}
	canvas := &service.CanvasData{}
	first := canvasPosterKey{id: 42}
	worker.setPosterDemand(posterScope{canvas: canvas}, []canvasPosterKey{first}, nil, nil)()
	work, _, ok := worker.nextCanvasPoster()
	if !ok {
		t.Fatal("the initial visible card did not get a cache lookup")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	worker.canvasPosters.active, worker.canvasPosters.cancel = first, cancel
	worker.setPosterDemand(posterScope{canvas: &service.CanvasData{}}, []canvasPosterKey{first}, nil, nil)()
	if ctx.Err() != context.Canceled {
		t.Fatal("replacing the Canvas snapshot did not cancel the old lookup")
	}
	if worker.matchesCanvasPosterLocked(work) {
		t.Fatal("a late result matched a replacement Canvas snapshot with the same ID")
	}
	worker.setPosterDemand(posterScope{}, nil, nil, nil)()
	if _, _, ok := worker.nextCanvasPoster(); ok {
		t.Fatal("a hidden Canvas kept admitting cache reads")
	}
}

func TestNativeCanvasPaintsVisibleCachedPostersOnly(t *testing.T) {
	input := chronolayout.Input{Nodes: []chronolayout.Node{
		{ID: "hit", Width: 120, Height: 90}, {ID: "miss", Width: 120, Height: 90},
		{ID: "outside", Width: 120, Height: 90}, {ID: "unavailable", Width: 120, Height: 90},
		{ID: "under-rail", Width: 120, Height: 90},
	}}
	fixture := seedNativeArrangeFixture(t, "visible Canvas posters", input, nativeArrangeFixtureOptions{})
	if err := (&service.SettingsService{}).Set(fixture.path, canvasModeSetting, "edit"); err != nil {
		t.Fatal(err)
	}
	if err := (&service.ImageService{}).SetViewport(fixture.path, service.Viewport{Zoom: 1}); err != nil {
		t.Fatal(err)
	}
	repo, err := store.Bootstrap(fixture.path)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := repo.ListImages()
	if err != nil {
		_ = repo.Close()
		t.Fatal(err)
	}
	if err := repo.SetCanvasPosition(fixture.ids["under-rail.png"], 1490, 60); err != nil {
		_ = repo.Close()
		t.Fatal(err)
	}
	if err := repo.SetCanvasPosition(fixture.ids["outside.png"], 5000, 5000); err != nil {
		_ = repo.Close()
		t.Fatal(err)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		switch filepath.Base(row.FilePath) {
		case "hit.png", "outside.png", "unavailable.png", "under-rail.png":
			seedPreviewCache(t, fixture.path, row, canvasPosterTier)
		}
	}
	if err := os.Remove(filepath.Join(fixture.path, "unavailable.png")); err != nil {
		t.Fatal(err)
	}

	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	var mu sync.Mutex
	var attempted []int64
	desktop.preview.canvasPosterLookup = func(ctx context.Context, session desktopPreviewSession, request service.PreviewRequest) (service.PreviewResult, error) {
		desktop.preview.mu.Lock()
		batch := desktop.preview.canvasPosters
		isCanvas := batch.scope.canvas != nil && batch.epoch == request.RequestID
		desktop.preview.mu.Unlock()
		if isCanvas {
			mu.Lock()
			attempted = append(attempted, request.ImageID)
			mu.Unlock()
		}
		return session.Lookup(ctx, request)
	}
	desktop.openRepository(fixture.path)
	awaitDesktopLoad(t, desktop, dispatcher)
	const width, height = 1440, 960
	tester := ui.NewTester(desktop.View, float32(width), float32(height))
	tester.Frame()
	if err := openCanvasInJourney(tester); err != nil {
		t.Fatal(err)
	}
	if _, found := tester.AccessByRole(ui.RoleRegion, "Canvas viewport"); !found {
		tester.Frame()
	}
	demandSize := func() int {
		desktop.preview.mu.Lock()
		defer desktop.preview.mu.Unlock()
		return len(desktop.preview.canvasPosters.keys)
	}
	// The Edit projection samples the host width from the committed frame.
	if desktop.workspace.SampledCanvasLayoutWidth == 0 {
		if got := demandSize(); got != 0 {
			t.Fatalf("Canvas demanded %d posters before the cards were laid out", got)
		}
		tester.Frame()
	}
	if got := demandSize(); got != 2 {
		t.Fatalf("first laid-out Canvas cards demanded %d posters, want 2", got)
	}
	host, found := tester.AccessByRole(ui.RoleRegion, "Canvas viewport")
	if !found || host.Bounds.W >= 1490 || host.Bounds.X+host.Bounds.W > width {
		t.Fatalf("fixture card must lie outside the full-width Canvas at the initial viewport: %+v", host.Bounds)
	}
	hitRect := canvasPointerCard(t, tester, fixture, "hit.png", false)
	missRect := canvasPointerCard(t, tester, fixture, "miss.png", false)
	if card, found := tester.AccessByRole(ui.RoleButton, canvasAssetLabel(fixture.ids["unavailable.png"], "unavailable.png")); !found ||
		card.Description != "File not found on disk" || !tester.HasText("!") {
		t.Fatalf("visible missing card does not expose or show its fallback: %+v found=%t", card, found)
	}
	missingRect := canvasPointerCard(t, tester, fixture, "unavailable.png", false)
	frame := tester.Image()
	stripeY := int(missingRect.Y + missingRect.H/2)
	colors := map[color.RGBA]bool{}
	for x := int(missingRect.X) + 8; x < int(missingRect.X+missingRect.W)-8; x++ {
		colors[color.RGBAModel.Convert(frame.At(x, stripeY)).(color.RGBA)] = true
	}
	if !colors[color.RGBA{R: 236, G: 236, B: 236, A: 255}] || !colors[color.RGBA{R: 225, G: 225, B: 225, A: 255}] {
		t.Fatalf("missing Canvas card did not paint both diagonal fallback bands: %v", colors)
	}
	if _, found := tester.AccessByRole(ui.RoleButton, canvasAssetLabel(fixture.ids["outside.png"], "outside.png")); found {
		t.Fatal("offscreen card was rendered")
	}
	if cachedPreviewFixtureSupported() {
		awaitCanvasPosters(t, desktop, dispatcher, tester, 1, 2)
		hitRect = canvasPointerCard(t, tester, fixture, "hit.png", false)
		if !canvasPosterHasFixturePixels(tester.Image(), hitRect) {
			t.Fatal("real cached WebP pixels were not painted in the visible nonselected Canvas card")
		}
	} else {
		awaitCanvasPosters(t, desktop, dispatcher, tester, 0, 2)
		if canvasPosterHasFixturePixels(tester.Image(), hitRect) {
			t.Fatal("unsupported platform painted pixels without a confined reader")
		}
	}
	if desktop.selectedID != 0 || canvasPosterHasFixturePixels(tester.Image(), missRect) {
		t.Fatal("Canvas poster lookup changed selection or painted a cache miss")
	}
	mu.Lock()
	sort.Slice(attempted, func(i, j int) bool { return attempted[i] < attempted[j] })
	got := append([]int64(nil), attempted...)
	mu.Unlock()
	var want []int64
	if cachedPreviewFixtureSupported() {
		want = []int64{fixture.ids["hit.png"], fixture.ids["miss.png"]}
		sort.Slice(want, func(i, j int) bool { return want[i] < want[j] })
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("cache lookup IDs = %v, want only the two visible nonmissing IDs %v", got, want)
	}

	tester.Resize(float32(1720), float32(height))
	if cachedPreviewFixtureSupported() {
		awaitCanvasPosters(t, desktop, dispatcher, tester, 2, 3)
		card := canvasPointerCard(t, tester, fixture, "under-rail.png", false)
		if !canvasPosterHasFixturePixels(tester.Image(), card) {
			t.Fatal("growing the host did not paint the newly visible cached card")
		}
	} else {
		awaitCanvasPosters(t, desktop, dispatcher, tester, 0, 3)
	}
	tester.Resize(float32(width), float32(height))
	if desktop.canvasPosterOnUI(canvasPosterKey{id: fixture.ids["under-rail.png"]}) != nil {
		t.Fatal("shrinking the host retained a now-hidden poster")
	}
	if got := demandSize(); got != 2 {
		t.Fatalf("first paint after shrinking demanded %d posters, want 2", got)
	}

	if cachedPreviewFixtureSupported() {
		tester.Resize(1720, float32(height))
		card := canvasPointerCard(t, tester, fixture, "under-rail.png", false)
		if !canvasPosterHasFixturePixels(tester.Image(), card) {
			t.Fatal("returning to a visited card showed a placeholder")
		}
		awaitCanvasPosters(t, desktop, dispatcher, tester, 2, 3)
		mu.Lock()
		count := 0
		for _, id := range attempted {
			if id == fixture.ids["under-rail.png"] {
				count++
			}
		}
		mu.Unlock()
		if count != 1 {
			t.Fatalf("visited thumbnail looked up %d times, want 1", count)
		}
		tester.Resize(width, height)
	}

	clickNativeCanvasMode(t, desktop, dispatcher, tester, "View")
	if desktop.canvasPosterOnUI(canvasPosterKey{id: fixture.ids["hit.png"]}) != nil || demandSize() != 0 {
		t.Fatal("switching to View retained the Edit-only poster slots")
	}
}

func awaitCanvasPosters(t *testing.T, desktop *Desktop, dispatcher *queuedDispatcher, tester *ui.Tester, bitmaps, done int) {
	t.Helper()
	for until := time.Now().Add(5 * time.Second); time.Now().Before(until); time.Sleep(5 * time.Millisecond) {
		drainQueuedUpdates(dispatcher)
		tester.Frame()
		desktop.preview.mu.Lock()
		completed := len(desktop.preview.canvasPosters.done)
		desktop.preview.mu.Unlock()
		if completed == done && len(desktop.canvasPosterBitmaps) == bitmaps {
			return
		}
	}
	desktop.preview.mu.Lock()
	defer desktop.preview.mu.Unlock()
	t.Fatalf("Canvas posters did not settle: have %d bitmaps and %d completed, want %d/%d",
		len(desktop.canvasPosterBitmaps), len(desktop.preview.canvasPosters.done), bitmaps, done)
}

func canvasPosterHasFixturePixels(shot *image.RGBA, bounds ui.Rect) bool {
	card := image.Rect(int(math.Ceil(float64(bounds.X)))+2, int(math.Ceil(float64(bounds.Y)))+2,
		int(math.Floor(float64(bounds.X+bounds.W)))-2, int(math.Floor(float64(bounds.Y+bounds.H)))-2).Intersect(shot.Bounds())
	for y := card.Min.Y; y < card.Max.Y; y++ {
		for x := card.Min.X; x < card.Max.X; x++ {
			pixel := shot.RGBAAt(x, y)
			if pixel.G >= 205 && pixel.R <= 90 && pixel.B <= 90 && pixel.A == 255 {
				return true
			}
		}
	}
	return false
}

func TestRetainedPosterCrossSurfaceAndSourceChange(t *testing.T) {
	path := t.TempDir()
	key := canvasPosterKey{id: 42}
	row := service.LibraryRow{ID: key.id, FilePath: filepath.Join(path, "photo.png"), SourceRevision: 1}
	workspace := &WorkspaceData{Assets: []service.LibraryRow{row}, Canvas: &service.CanvasData{}}
	workspace.Repository.Path = path
	d := &Desktop{workspace: workspace, page: canvasPage}
	p := &desktopPreview{repository: path, repoGen: 1, wake: make(chan struct{}, 1)}
	d.preview = p
	canvas := posterScope{canvas: workspace.Canvas}
	d.runOnUI(func() { d.setPosterScopeOnUI(canvas, []canvasPosterKey{key}) })
	work, _, ok := p.nextCanvasPoster()
	if !ok {
		t.Fatal("no first lookup")
	}
	pixels := image.NewRGBA(image.Rect(0, 0, 80, 40))
	d.runOnUI(func() {
		if !d.commitCanvasPosterOnUI(p, work, pixels, scaleCanvasPoster(pixels, canvasPosterOverviewSide), nil, canvasDetailNone) {
			t.Fatal("Canvas rejected current lookup")
		}
	})
	bitmap := d.canvasPosterOnUI(key)

	d.page = assetsPage
	assets := posterScope{assets: d.currentAssetPosterScopeOnUI()}
	unseen := canvasPosterKey{id: 43}
	d.runOnUI(func() { d.setPosterScopeOnUI(assets, []canvasPosterKey{key, unseen}) })
	if bitmap == nil || d.assetPosterOnUI(key) != bitmap {
		t.Fatal("Assets did not reuse the Canvas thumbnail")
	}
	work, _, ok = p.nextCanvasPoster()
	if !ok || work.key != unseen || d.assetPosterOnUI(unseen) != nil {
		t.Fatal("only the newly visible asset must request a thumbnail")
	}

	row.SourceRevision++
	d.runOnUI(func() {
		d.reconcileRetainedPostersOnUI([]service.LibraryRow{row}, nil, nil)
		d.workspace.Assets = []service.LibraryRow{row}
		d.setPosterScopeOnUI(assets, []canvasPosterKey{key})
	})
	work, _, ok = p.nextCanvasPoster()
	if !ok || work.key != key || d.assetPosterOnUI(key) != nil {
		t.Fatal("source change did not invalidate the thumbnail")
	}

	d.runOnUI(func() {
		if !d.commitCanvasPosterOnUI(p, work, pixels, nil, nil, canvasDetailNone) {
			t.Fatal("replacement lookup was not accepted")
		}
		d.clearWorkspaceForRecent()
	})
	if len(d.retainedPosters) != 0 {
		t.Fatal("repository close retained thumbnails")
	}
}

func TestRetainedOverviewRestoresNormalCanvasThumbnail(t *testing.T) {
	path := t.TempDir()
	key := canvasPosterKey{id: 1}
	workspace := &WorkspaceData{Canvas: &service.CanvasData{}}
	workspace.Repository.Path = path
	overview := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, canvasPosterOverviewSide, 24)))
	d := &Desktop{workspace: workspace, page: canvasPage,
		retainedPosters: map[canvasPosterKey]retainedPoster{key: {compact: overview}}}
	p := &desktopPreview{repository: path, repoGen: 1, wake: make(chan struct{}, 1)}
	d.preview = p
	scope := posterScope{canvas: workspace.Canvas}
	d.runOnUI(func() { d.setPosterScopeOnUI(scope, []canvasPosterKey{key}) })
	if d.canvasPosterOnUI(key) != overview {
		t.Fatal("revisit must show the overview before normal thumbnail lookup")
	}
	work, _, ok := p.nextCanvasPoster()
	if !ok || work.key != key || work.compact {
		t.Fatal("sparse Canvas demand did not request a normal thumbnail")
	}
	pixels := image.NewRGBA(image.Rect(0, 0, canvasPosterMaxSide, 80))
	d.runOnUI(func() {
		if !d.commitCanvasPosterOnUI(p, work, pixels, nil, nil, canvasDetailNone) {
			t.Fatal("normal thumbnail was not applied")
		}
		d.setPosterScopeOnUI(scope, nil)
		d.setPosterScopeOnUI(scope, []canvasPosterKey{key})
	})
	if got := d.canvasPosterOnUI(key); got == overview || got == nil {
		t.Fatal("later revisit did not reuse the normal thumbnail")
	}
	if _, _, ok := p.nextCanvasPoster(); ok {
		t.Fatal("later revisit requested an already loaded thumbnail")
	}
}

func TestRetainedPosterUsesOrderedDetailSlotsAcrossSurfaces(t *testing.T) {
	path := t.TempDir()
	workspace := &WorkspaceData{Canvas: &service.CanvasData{}}
	workspace.Repository.Path = path
	compact := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, canvasPosterOverviewSide, 24)))
	normal := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, canvasPosterMaxSide, 80)))
	d := &Desktop{workspace: workspace, page: canvasPage, retainedPosters: make(map[canvasPosterKey]retainedPoster)}
	p := &desktopPreview{repository: path, repoGen: 1, wake: make(chan struct{}, 1)}
	d.preview = p
	keys := make([]canvasPosterKey, canvasPosterLimit+2)
	for i := range keys {
		keys[i] = canvasPosterKey{id: int64(i + 1)}
		d.retainedPosters[keys[i]] = retainedPoster{compact: compact, detail: normal}
	}
	galleryKey := keys[len(keys)-1]
	d.retainedPosters[galleryKey] = retainedPoster{compact: compact}

	scope := posterScope{canvas: workspace.Canvas}
	d.runOnUI(func() { d.setPosterScopeOnUI(scope, keys) })
	if len(p.canvasPosters.detailed) != canvasPosterLimit {
		t.Fatalf("dense Canvas reserved %d detail slots", len(p.canvasPosters.detailed))
	}
	for i, key := range keys {
		want := compact
		if i < canvasPosterLimit {
			want = normal
		}
		if d.canvasPosterOnUI(key) != want {
			t.Fatalf("Canvas slot %d did not reuse its expected thumbnail", i)
		}
	}
	if _, _, ok := p.nextCanvasPoster(); ok {
		t.Fatal("dense Canvas requested thumbnails already cached at the needed size")
	}

	d.page = assetsPage
	assets := posterScope{assets: d.currentAssetPosterScopeOnUI()}
	d.runOnUI(func() { d.setPosterScopeOnUI(assets, []canvasPosterKey{galleryKey}) })
	if d.assetPosterOnUI(galleryKey) != compact {
		t.Fatal("Gallery blanked its available overview while loading")
	}
	work, _, ok := p.nextCanvasPoster()
	if !ok || work.key != galleryKey || work.compact {
		t.Fatal("Gallery did not request a normal thumbnail for a compact-only poster")
	}
}

func TestRetainedPosterLeavesFirstDetailSlotForCompactOnlyCard(t *testing.T) {
	keys := make([]canvasPosterKey, canvasPosterLimit+2)
	hasDetail := make(map[canvasPosterKey]bool, len(keys))
	for i := range keys {
		keys[i] = canvasPosterKey{id: int64(i + 1)}
		hasDetail[keys[i]] = i != 0
	}
	p := &desktopPreview{repository: t.TempDir(), repoGen: 1, wake: make(chan struct{}, 1)}
	p.setPosterDemand(posterScope{canvas: &service.CanvasData{}}, keys, hasDetail, nil)()
	work, _, ok := p.nextCanvasPoster()
	if !ok || work.key != keys[0] || work.compact || len(p.canvasPosters.detailed) != canvasPosterLimit-1 {
		t.Fatal("retained details occupied the first card's pending detail slot")
	}
}

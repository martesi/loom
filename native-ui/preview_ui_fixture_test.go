package nativeui

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	xdraw "golang.org/x/image/draw"

	"loom/internal/service"
	"loom/internal/store"
)

const uiPreviewFixture = "UklGRnYAAABXRUJQVlA4WAoAAAAQAAAADwAABwAAQUxQSBIAAAABDzD/ERFCLJjMX7ozhYj+Rw5WUDggPgAAALABAJ0BKhAACAABIDQnsAJ0R/+CQAAA/vVq//8Fh//rT/+sB7/057AsP/+OewLDNP+nwt7g6B//T4W9vgAA"

// Keep the fixture expectation independent of the production platform gate.
func cachedPreviewFixtureSupported() bool {
	return runtime.GOOS == "linux" || runtime.GOOS == "windows"
}

func seedCachedPreviewRepository(t *testing.T, name string) (string, store.Image, string) {
	t.Helper()
	isolateConfigDir(t)
	return seedCachedPreviewRepositoryAt(t, filepath.Join(t.TempDir(), name))
}

func seedCachedPreviewRepositoryAt(t *testing.T, repoPath string) (string, store.Image, string) {
	t.Helper()
	if err := os.MkdirAll(repoPath, 0o755); err != nil {
		t.Fatal(err)
	}
	writePNG(t, filepath.Join(repoPath, "fixture.png"), color.RGBA{R: 70, G: 130, B: 210, A: 255})
	repo, err := store.Bootstrap(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	repoPath = repo.Path
	if _, err := repo.ScanAndRegisterImages(context.Background()); err != nil {
		_ = repo.Close()
		t.Fatal(err)
	}
	images, err := repo.ListImages()
	if err != nil || len(images) != 1 {
		_ = repo.Close()
		t.Fatalf("registered assets: %d, %v", len(images), err)
	}
	asset := images[0]
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	return repoPath, asset, seedPreviewCache(t, repoPath, asset, previewTier)
}

func seedCachedVideoRepository(t *testing.T, name string) (string, store.Image, string) {
	t.Helper()
	isolateConfigDir(t)
	repoPath := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(repoPath, 0o755); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(repoPath, "fixture.mp4")
	if err := os.WriteFile(source, []byte("synthetic local video source for cache-only UI test"), 0o600); err != nil {
		t.Fatal(err)
	}
	repo, err := store.Bootstrap(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	repoPath = repo.Path
	if _, err := repo.ScanAndRegisterImages(context.Background()); err != nil {
		_ = repo.Close()
		t.Fatal(err)
	}
	images, err := repo.ListImages()
	if err != nil || len(images) != 1 {
		_ = repo.Close()
		t.Fatalf("registered video assets: %d, %v", len(images), err)
	}
	asset := images[0]
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	return repoPath, asset, seedPreviewCache(t, repoPath, asset, 320)
}

func seedPreviewCache(t *testing.T, repoPath string, asset store.Image, tier int) string {
	t.Helper()
	return seedPreviewCacheBytes(t, repoPath, asset, tier, mustPreviewFixture(t))
}

func seedPreviewCacheBytes(t *testing.T, repoPath string, asset store.Image, tier int, webp []byte) string {
	t.Helper()
	info, err := os.Stat(asset.FilePath)
	if err != nil {
		t.Fatal(err)
	}
	version := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%d\x00%d\x00%d\x00%s", asset.FilePath, info.Size(), info.ModTime().UnixNano(), asset.SourceRevision, "webp-v1")))
	token := hex.EncodeToString(version[:8])
	cachePath := filepath.Join(repoPath, ".loom", "thumbs", fmt.Sprintf("%d-%d-%s.webp", asset.ID, tier, token))
	if err := os.MkdirAll(filepath.Dir(cachePath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cachePath, webp, 0o600); err != nil {
		t.Fatal(err)
	}
	return cachePath
}

func mustPreviewFixture(t *testing.T) []byte {
	t.Helper()
	data, err := base64.StdEncoding.DecodeString(uiPreviewFixture)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func hasExpectedPreviewBitmap(bitmap *image.RGBA) bool {
	if bitmap == nil || bitmap.Bounds() != image.Rect(0, 0, previewBitmapSide, previewBitmapSide) {
		return false
	}
	if got := previewBitmapOpaqueBounds(bitmap); got != image.Rect(0, 96, 204, 288) {
		return false
	}
	opaqueSamples := []struct {
		point [2]int
		want  color.RGBA
	}{{point: [2]int{48, 144}, want: color.RGBA{R: 255, A: 255}}, {point: [2]int{144, 144}, want: color.RGBA{G: 255, A: 255}}}
	for _, sample := range opaqueSamples {
		got := bitmap.RGBAAt(sample.point[0], sample.point[1])
		if got.A != 255 || absInt(int(got.R)-int(sample.want.R)) > 24 || absInt(int(got.G)-int(sample.want.G)) > 24 || got.B > 24 {
			return false
		}
	}
	for _, point := range [][2]int{{288, 144}, {48, 48}, {48, 335}} {
		if got := bitmap.RGBAAt(point[0], point[1]); got.A != 0 {
			return false
		}
	}
	return true
}

func previewBitmapOpaqueBounds(bitmap *image.RGBA) image.Rectangle {
	if bitmap == nil {
		return image.Rectangle{}
	}
	minX, minY := bitmap.Bounds().Max.X, bitmap.Bounds().Max.Y
	maxX, maxY := bitmap.Bounds().Min.X, bitmap.Bounds().Min.Y
	for y := bitmap.Bounds().Min.Y; y < bitmap.Bounds().Max.Y; y++ {
		for x := bitmap.Bounds().Min.X; x < bitmap.Bounds().Max.X; x++ {
			if bitmap.RGBAAt(x, y).A == 0 {
				continue
			}
			minX = min(minX, x)
			minY = min(minY, y)
			maxX = max(maxX, x+1)
			maxY = max(maxY, y+1)
		}
	}
	if minX >= maxX || minY >= maxY {
		return image.Rectangle{}
	}
	return image.Rect(minX, minY, maxX, maxY)
}

type previewScreenshotGeometry struct {
	pane    image.Rectangle
	bitmap  image.Rectangle
	content image.Rectangle
}

func locatePreviewScreenshotGeometry(screenshot *image.RGBA, bitmap *image.RGBA) (previewScreenshotGeometry, bool) {
	if screenshot == nil || !hasExpectedPreviewBitmap(bitmap) {
		return previewScreenshotGeometry{}, false
	}
	pane, ok := locatePreviewPane(screenshot)
	if !ok {
		return previewScreenshotGeometry{}, false
	}
	imageArea := pane.Inset(8)
	if imageArea.Empty() {
		return previewScreenshotGeometry{}, false
	}
	side := min(imageArea.Dx(), imageArea.Dy())
	if side != 244 {
		return previewScreenshotGeometry{}, false
	}
	bitmapBounds := image.Rect(
		imageArea.Min.X+(imageArea.Dx()-side)/2,
		imageArea.Min.Y+(imageArea.Dy()-side)/2,
		imageArea.Min.X+(imageArea.Dx()-side)/2+side,
		imageArea.Min.Y+(imageArea.Dy()-side)/2+side,
	)
	if bitmapBounds.Min.X-imageArea.Min.X != (imageArea.Dx()-bitmapBounds.Dx())/2 ||
		bitmapBounds.Min.Y-imageArea.Min.Y != (imageArea.Dy()-bitmapBounds.Dy())/2 {
		return previewScreenshotGeometry{}, false
	}
	content := scalePreviewRect(bitmap.Bounds(), bitmapBounds, previewBitmapOpaqueBounds(bitmap))
	if content.Empty() || !content.In(bitmapBounds) {
		return previewScreenshotGeometry{}, false
	}
	return previewScreenshotGeometry{pane: pane, bitmap: bitmapBounds, content: content}, true
}

func locatePreviewPane(screenshot *image.RGBA) (image.Rectangle, bool) {
	if screenshot == nil {
		return image.Rectangle{}, false
	}
	imageBounds := screenshot.Bounds()
	left := imageBounds.Min.X + 300 // 280px asset list plus 20px detail padding.
	right := imageBounds.Max.X - 20
	if left <= imageBounds.Min.X || right >= imageBounds.Max.X || right-left < 600 {
		return image.Rectangle{}, false
	}
	const previewPaneHeight = 260
	start, found := -1, image.Rectangle{}
	for y := imageBounds.Min.Y; y <= imageBounds.Max.Y; y++ {
		matchesPaneEdge := y < imageBounds.Max.Y &&
			isPreviewSurface(screenshot.RGBAAt(left-1, y)) &&
			isPreviewWhite(screenshot.RGBAAt(left, y)) &&
			isPreviewWhite(screenshot.RGBAAt(right-1, y)) &&
			isPreviewSurface(screenshot.RGBAAt(right, y))
		if matchesPaneEdge {
			if start < 0 {
				start = y
			}
			continue
		}
		if start < 0 {
			continue
		}
		if y-start == previewPaneHeight {
			if !found.Empty() {
				return image.Rectangle{}, false
			}
			found = image.Rect(left, start, right, y)
		}
		start = -1
	}
	if found.Empty() || !isPreviewSurface(screenshot.RGBAAt(left, found.Min.Y-1)) ||
		!isPreviewSurface(screenshot.RGBAAt(left, found.Max.Y)) {
		return image.Rectangle{}, false
	}
	return found, true
}

func scalePreviewRect(source, destination, rect image.Rectangle) image.Rectangle {
	if source.Empty() || destination.Empty() {
		return image.Rectangle{}
	}
	return image.Rect(
		destination.Min.X+scalePreviewFloor(rect.Min.X-source.Min.X, destination.Dx(), source.Dx()),
		destination.Min.Y+scalePreviewFloor(rect.Min.Y-source.Min.Y, destination.Dy(), source.Dy()),
		destination.Min.X+scalePreviewCeil(rect.Max.X-source.Min.X, destination.Dx(), source.Dx()),
		destination.Min.Y+scalePreviewCeil(rect.Max.Y-source.Min.Y, destination.Dy(), source.Dy()),
	)
}

func scalePreviewFloor(offset, destinationSize, sourceSize int) int {
	return offset * destinationSize / sourceSize
}

func scalePreviewCeil(offset, destinationSize, sourceSize int) int {
	return (offset*destinationSize + sourceSize - 1) / sourceSize
}

func isPreviewWhite(pixel color.RGBA) bool {
	return pixel.A == 255 && absInt(int(pixel.R)-255) <= 8 && absInt(int(pixel.G)-255) <= 8 && absInt(int(pixel.B)-255) <= 8
}

func isExactPreviewWhite(pixel color.RGBA) bool {
	return pixel == (color.RGBA{R: 255, G: 255, B: 255, A: 255})
}

func isPreviewSurface(pixel color.RGBA) bool {
	return pixel.A == 255 && absInt(int(pixel.R)-244) <= 8 && absInt(int(pixel.G)-244) <= 8 && absInt(int(pixel.B)-244) <= 8
}

func hasExpectedPreviewPixels(screenshot *image.RGBA, bitmap *image.RGBA) bool {
	geometry, ok := locatePreviewScreenshotGeometry(screenshot, bitmap)
	if !ok {
		return false
	}
	if actual := previewScreenshotOpaqueBounds(screenshot, geometry.bitmap); actual != geometry.content {
		return false
	}
	for _, sourcePoint := range []image.Point{
		{X: 0, Y: 144}, {X: 48, Y: 144}, {X: 95, Y: 144}, {X: 96, Y: 144},
		{X: 144, Y: 144}, {X: 191, Y: 144}, {X: 203, Y: 144}, {X: 204, Y: 144},
		{X: 288, Y: 144}, {X: 48, Y: 95}, {X: 48, Y: 96}, {X: 48, Y: 287}, {X: 48, Y: 288},
	} {
		destinationPoint := scalePreviewPoint(sourcePoint, bitmap.Bounds(), geometry.bitmap)
		want := compositePreviewPixelOnWhite(bitmap.RGBAAt(sourcePoint.X, sourcePoint.Y))
		if !matchesPreviewPixel(screenshot.RGBAAt(destinationPoint.X, destinationPoint.Y), want) {
			return false
		}
	}
	center := scalePreviewPoint(image.Pt(48, 144), bitmap.Bounds(), geometry.bitmap)
	transparentPoint := scalePreviewPoint(image.Pt(288, 144), bitmap.Bounds(), geometry.bitmap)
	transparent := screenshot.RGBAAt(transparentPoint.X, transparentPoint.Y)
	if !isPreviewWhite(transparent) {
		return false
	}
	contentCenterY := geometry.content.Min.Y + geometry.content.Dy()/2
	leftOutside := screenshot.RGBAAt(geometry.content.Min.X-1, contentCenterY)
	leftInside := screenshot.RGBAAt(geometry.content.Min.X, contentCenterY)
	rightInside := screenshot.RGBAAt(geometry.content.Max.X-1, contentCenterY)
	rightOutside := screenshot.RGBAAt(geometry.content.Max.X, contentCenterY)
	topOutside := screenshot.RGBAAt(center.X, geometry.content.Min.Y-1)
	topInside := screenshot.RGBAAt(center.X, geometry.content.Min.Y)
	bottomInside := screenshot.RGBAAt(center.X, geometry.content.Max.Y-1)
	bottomOutside := screenshot.RGBAAt(center.X, geometry.content.Max.Y)
	if !isExactPreviewWhite(leftOutside) || !matchesPreviewPixel(leftInside, color.RGBA{R: 255, A: 255}) ||
		isExactPreviewWhite(rightInside) || !isExactPreviewWhite(rightOutside) ||
		!isExactPreviewWhite(topOutside) || !matchesPreviewPixel(topInside, color.RGBA{R: 255, A: 255}) ||
		isExactPreviewWhite(bottomInside) || !isExactPreviewWhite(bottomOutside) {
		return false
	}
	return previewPaneHasSurfaceMargin(screenshot, geometry.pane)
}

func previewScreenshotOpaqueBounds(screenshot *image.RGBA, region image.Rectangle) image.Rectangle {
	if screenshot == nil {
		return image.Rectangle{}
	}
	region = region.Intersect(screenshot.Bounds())
	minX, minY := region.Max.X, region.Max.Y
	maxX, maxY := region.Min.X, region.Min.Y
	for y := region.Min.Y; y < region.Max.Y; y++ {
		for x := region.Min.X; x < region.Max.X; x++ {
			if isExactPreviewWhite(screenshot.RGBAAt(x, y)) {
				continue
			}
			minX = min(minX, x)
			minY = min(minY, y)
			maxX = max(maxX, x+1)
			maxY = max(maxY, y+1)
		}
	}
	if minX >= maxX || minY >= maxY {
		return image.Rectangle{}
	}
	return image.Rect(minX, minY, maxX, maxY)
}

func scalePreviewPoint(point image.Point, source, destination image.Rectangle) image.Point {
	return image.Pt(
		destination.Min.X+((2*(point.X-source.Min.X)+1)*destination.Dx())/(2*source.Dx()),
		destination.Min.Y+((2*(point.Y-source.Min.Y)+1)*destination.Dy())/(2*source.Dy()),
	)
}

func matchesPreviewPixel(got, want color.RGBA) bool {
	return got.A == want.A && absInt(int(got.R)-int(want.R)) <= 24 &&
		absInt(int(got.G)-int(want.G)) <= 24 && absInt(int(got.B)-int(want.B)) <= 24
}

func compositePreviewPixelOnWhite(pixel color.RGBA) color.RGBA {
	inverseAlpha := 255 - int(pixel.A)
	return color.RGBA{
		R: uint8(min(255, int(pixel.R)+inverseAlpha)),
		G: uint8(min(255, int(pixel.G)+inverseAlpha)),
		B: uint8(min(255, int(pixel.B)+inverseAlpha)),
		A: 255,
	}
}

func previewPaneHasSurfaceMargin(screenshot *image.RGBA, pane image.Rectangle) bool {
	points := []image.Point{
		{X: pane.Min.X - 1, Y: pane.Min.Y + pane.Dy()/2},
		{X: pane.Max.X, Y: pane.Min.Y + pane.Dy()/2},
		{X: pane.Min.X, Y: pane.Min.Y - 1},
		{X: pane.Min.X, Y: pane.Max.Y},
	}
	for _, point := range points {
		if !point.In(screenshot.Bounds()) || !isPreviewSurface(screenshot.RGBAAt(point.X, point.Y)) {
			return false
		}
	}
	return true
}

func assertPreviewScreenshotRejectsShiftAndScale(t *testing.T, screenshot *image.RGBA, bitmap *image.RGBA) {
	t.Helper()
	geometry, ok := locatePreviewScreenshotGeometry(screenshot, bitmap)
	if !ok || !hasExpectedPreviewPixels(screenshot, bitmap) {
		t.Fatal("baseline cached-preview screenshot did not match the rendered preview geometry")
	}
	shifted := image.NewRGBA(screenshot.Bounds())
	draw.Draw(shifted, screenshot.Bounds(), screenshot, screenshot.Bounds().Min, draw.Src)
	delta := image.Pt(0, 8)
	draw.Draw(shifted, geometry.bitmap, image.NewUniform(color.White), image.Point{}, draw.Src)
	source := geometry.bitmap.Sub(delta).Intersect(geometry.bitmap)
	draw.Draw(shifted, source.Add(delta), screenshot, source.Min, draw.Src)
	if hasExpectedPreviewPixels(shifted, bitmap) {
		t.Fatal("screenshot assertions accepted a preview shifted down by 8 pixels")
	}

	scaled := image.NewRGBA(screenshot.Bounds())
	draw.Draw(scaled, screenshot.Bounds(), screenshot, screenshot.Bounds().Min, draw.Src)
	draw.Draw(scaled, geometry.bitmap, image.NewUniform(color.White), image.Point{}, draw.Src)
	scaledBounds := geometry.bitmap.Inset(8)
	xdraw.BiLinear.Scale(scaled, scaledBounds, screenshot, geometry.bitmap, draw.Src, nil)
	if hasExpectedPreviewPixels(scaled, bitmap) {
		t.Fatal("screenshot assertions accepted a deliberately mis-scaled preview bitmap")
	}
}

// Open a real confined reader without enabling generation. Use this in tests
// that isolate cached pixels or test behavior unrelated to the preview writer.
func openCachedOnlyPreviewSession(path string) (desktopPreviewSession, error) {
	session, err := service.OpenPreviewSession(path)
	if err != nil {
		return nil, err
	}
	return struct{ desktopPreviewSession }{session}, nil
}

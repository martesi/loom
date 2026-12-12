//go:build linux && native_window_smoke

package nativeui

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"loom/internal/service"
	"loom/internal/store"
)

type nativeSmokePixelSample struct {
	x, y int // Window-local logical coordinates before multiplying by X11 scale.
	want color.RGBA
}

func seedNativeSmokeCanvasMedia(t *testing.T, path string, zoom float64) []nativeSmokePixelSample {
	t.Helper()
	if err := (&service.SettingsService{}).Set(path, canvasModeSetting, "edit"); err != nil {
		t.Fatal(err)
	}
	fixtures := []struct {
		name  string
		x     float64
		loose bool
		left  color.RGBA
		right color.RGBA
	}{
		{"plain-canvas.png", 52, false, color.RGBA{R: 238, G: 31, B: 27, A: 255}, color.RGBA{R: 214, G: 25, B: 211, A: 255}},
		{"plain-canvas.jpg", 182, false, color.RGBA{R: 30, G: 213, B: 70, A: 255}, color.RGBA{R: 30, G: 103, B: 230, A: 255}},
		{"loose-canvas.png", 0, true, color.RGBA{R: 126, G: 49, B: 210, A: 255}, color.RGBA{R: 233, G: 134, B: 20, A: 255}},
	}
	// Keep the same expected window positions at both saved zoom levels.
	worldScale := nativeSmokeWheelStartZoom / zoom
	const y, width, height = 39.0, 110.0, 90.0
	for _, fixture := range fixtures {
		source := image.NewRGBA(image.Rect(0, 0, 220, 180))
		draw.Draw(source, image.Rect(0, 0, 110, 180), image.NewUniform(fixture.left), image.Point{}, draw.Src)
		draw.Draw(source, image.Rect(110, 0, 220, 180), image.NewUniform(fixture.right), image.Point{}, draw.Src)
		f, err := os.Create(filepath.Join(path, fixture.name))
		if err != nil {
			t.Fatal(err)
		}
		if filepath.Ext(fixture.name) == ".png" {
			err = png.Encode(f, source)
		} else {
			err = jpeg.Encode(f, source, nil)
		}
		if closeErr := f.Close(); err != nil || closeErr != nil {
			t.Fatalf("write genuine Canvas media: %v / %v", err, closeErr)
		}
	}
	repo, err := store.Bootstrap(path)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	if _, err := repo.ScanAndRegisterImages(t.Context()); err != nil {
		t.Fatal(err)
	}
	rows, err := repo.ListImages()
	if err != nil || len(rows) != len(fixtures) {
		t.Fatalf("scan plain sources: found %d / %v", len(rows), err)
	}
	ids := make(map[string]int64, len(rows))
	for _, row := range rows {
		if row.SourceRevision <= 0 || row.SourceFingerprint == "" {
			t.Fatalf("plain source has no revision/fingerprint: %s", row.FilePath)
		}
		ids[filepath.Base(row.FilePath)] = row.ID
	}
	updates := make([]service.GeometryUpdate, 0, len(fixtures))
	samples := make([]nativeSmokePixelSample, 0, 2*len(fixtures))
	for _, fixture := range fixtures {
		x, top, w, h := fixture.x, y, width, height
		worldX, worldY := x*worldScale, top*worldScale
		worldW, worldH := w*worldScale, h*worldScale
		geometry := service.GeometryUpdate{ImageID: ids[fixture.name], X: &worldX, Y: &worldY, W: &worldW, H: &worldH}
		if fixture.loose {
			// Saved Edit restores this unplaced card at the world origin.
			// A small card keeps its samples clear of the other two images.
			top, w, h = 0, 40, 35
			worldW, worldH = w*worldScale, h*worldScale
			geometry.X, geometry.Y = nil, nil
		}
		updates = append(updates, geometry)
		samples = append(samples,
			nativeSmokePixelSample{int((x + w*0.38) * nativeSmokeWheelStartZoom), int((top + h*0.5) * nativeSmokeWheelStartZoom), fixture.left},
			nativeSmokePixelSample{int((x + w*0.62) * nativeSmokeWheelStartZoom), int((top + h*0.5) * nativeSmokeWheelStartZoom), fixture.right})
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	api := &service.ImageService{}
	if err := api.SetGeometry(path, updates); err != nil {
		t.Fatal(err)
	}
	if err := api.LinkSource(path, updates[0].ImageID, updates[1].ImageID); err != nil {
		t.Fatal(err)
	}
	cache, err := os.ReadDir(filepath.Join(path, ".loom", "thumbs"))
	if err != nil || len(cache) != 0 {
		t.Fatalf("expected an empty on-disk preview cache before native launch: %d entries / %v", len(cache), err)
	}
	return samples
}

func verifyNativeSmokeFirstCanvasPixels(t *testing.T, process *nativeSmokeProcess, binaryPath, windowID string, scale int, samples []nativeSmokePixelSample) {
	t.Helper()
	deadline := time.Now().Add(12 * time.Second)
	var missing []nativeSmokePixelSample
	for time.Now().Before(deadline) {
		if err := verifyNativeSmokeWindowProcess(windowID, process.command.Process.Pid, binaryPath); err != nil {
			t.Fatal(err)
		}
		data, err := runNativeSmokeCommand(3*time.Second, "import", "-silent", "-window", windowID, "png:-")
		if err != nil {
			t.Fatal(err)
		}
		frame, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatalf("decode captured app window: %v", err)
		}
		if got := frame.Bounds().Size(); got != image.Pt(1200*scale, 800*scale) {
			t.Fatalf("native screenshot size = %v; wrong window or scale", got)
		}
		missing = missing[:0]
		for _, sample := range samples {
			if !nativeSmokeHasSourceColor(frame, sample, scale) {
				missing = append(missing, sample)
			}
		}
		if len(missing) == 0 {
			t.Log("the initial Canvas presents real PNG and JPEG pixels at the saved positions before Canvas input")
			return
		}
		select {
		case <-process.done:
			t.Fatalf("native app exited without a Canvas image frame: %v", process.err)
		case <-time.After(200 * time.Millisecond):
		}
	}
	t.Fatalf("first repository view lacks source pixels at the full-window Canvas positions before any tab click: missing %+v", missing)
}

func nativeSmokeHasSourceColor(frame image.Image, sample nativeSmokePixelSample, scale int) bool {
	const radius, tolerance = 5, 30
	close := func(a, b uint8) bool {
		return absNativeSmokeChannel(int(a)-int(b)) <= tolerance
	}
	matches := 0
	for dy := -radius; dy <= radius; dy++ {
		for dx := -radius; dx <= radius; dx++ {
			pixel := color.RGBAModel.Convert(frame.At((sample.x+dx)*scale, (sample.y+dy)*scale)).(color.RGBA)
			if close(pixel.R, sample.want.R) && close(pixel.G, sample.want.G) && close(pixel.B, sample.want.B) {
				matches++
			}
		}
	}
	return matches >= 90
}

func absNativeSmokeChannel(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

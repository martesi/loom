//go:build linux && native_window_smoke

package nativeui

import (
	"math"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"loom/internal/service"
)

// Measure the actual mapped X11 window, not an assumed effective scale.
func nativeSmokeWindowScale(t *testing.T, windowID string) int {
	t.Helper()
	expected, err := strconv.Atoi(os.Getenv("GDK_SCALE"))
	if err != nil || expected < 1 {
		t.Fatal("native smoke requires its configured GDK_SCALE")
	}
	raw, err := runNativeSmokeCommand(3*time.Second, "xdotool", "getwindowgeometry", "--shell", windowID)
	if err != nil {
		t.Fatalf("measure native X11 window: %v", err)
	}
	if !strings.Contains(string(raw), "\nWIDTH="+strconv.Itoa(1200*expected)+"\n") ||
		!strings.Contains(string(raw), "\nHEIGHT="+strconv.Itoa(800*expected)+"\n") {
		t.Fatalf("X11 window did not map at %dx its configured logical size: %s", expected, raw)
	}
	return expected
}

func verifyNativeSmokeWheel(t *testing.T, process *nativeSmokeProcess, repoPath, windowID string, scale int) {
	t.Helper()
	move := func(x, y int, input ...string) {
		argv := []string{"mousemove", "--sync", "--window", windowID, strconv.Itoa(x * scale), strconv.Itoa(y * scale)}
		if _, err := runNativeSmokeCommand(3*time.Second, "xdotool", append(argv, input...)...); err != nil {
			t.Fatalf("send X11 native pointer input: %v", err)
		}
	}

	// Open Canvas with its navigation button, then send two opposite native
	// wheel ticks at different points well inside its viewport.
	move(112, 80, "click", "1")
	initial := service.Viewport{Zoom: 1}
	move(410, 340, "keydown", "Control_L", "click", "4", "keyup", "Control_L")
	first := awaitNativeSmokeViewport(t, process, repoPath, initial)
	if first.Zoom <= initial.Zoom {
		t.Fatalf("native Ctrl+wheel-up must zoom in: %#v", first)
	}
	const dx, dy = 140, 70
	move(410+dx, 340+dy, "keydown", "Control_L", "click", "5", "keyup", "Control_L")
	second := awaitNativeSmokeViewport(t, process, repoPath, first)

	// After inverse zooms at distinct points, the anchor-origin terms cancel.
	// A physical-pixel coordinate leak at 2x doubles the resulting translation.
	ratio := second.Zoom / first.Zoom
	wantX, wantY := dx*(1-ratio), dy*(1-ratio)
	if math.Abs(second.Zoom-1) > 1e-6 || math.Abs(second.X-wantX) > 0.05 || math.Abs(second.Y-wantY) > 0.05 {
		t.Fatalf("native X11 wheel did not preserve the logical cursor anchors: first=%+v second=%+v, want x=%f y=%f zoom=1", first, second, wantX, wantY)
	}
	t.Logf("native X11 Ctrl+wheel anchors verified at %dx from persisted camera", scale)
}

func awaitNativeSmokeViewport(t *testing.T, process *nativeSmokeProcess, repoPath string, before service.Viewport) service.Viewport {
	t.Helper()
	api := &service.ImageService{}
	timeout := time.NewTimer(5 * time.Second)
	defer timeout.Stop()
	tick := time.NewTicker(25 * time.Millisecond)
	defer tick.Stop()
	for {
		got, err := api.GetViewport(repoPath)
		if err != nil {
			t.Fatalf("read persisted native Canvas camera: %v", err)
		}
		if got != nil && *got != before {
			return *got
		}
		select {
		case <-process.done:
			t.Fatalf("native app exited while waiting for Canvas wheel: %v", process.err)
		case <-timeout.C:
			t.Fatalf("real wheel did not change persisted native Canvas camera: %+v", before)
		case <-tick.C:
		}
	}
}

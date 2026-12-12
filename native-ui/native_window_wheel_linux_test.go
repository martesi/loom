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

const nativeSmokeWheelStartZoom = 3.8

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

	// The first image frame already came from Canvas without navigating.
	// Use opposite sides of the full-window surface, away from the overlays.
	const ax, ay, bx, by = 15, 115, 1182, 782
	zoomAtLeft := func() { move(ax, ay, "keydown", "Control_L", "click", "4", "keyup", "Control_L") }
	initial := service.Viewport{Zoom: nativeSmokeWheelStartZoom}
	zoomAtLeft()
	first := awaitNativeSmokeViewport(t, process, repoPath, initial, zoomAtLeft)
	if first.Zoom != 4 {
		t.Fatalf("native Ctrl+wheel-up should reach the upper zoom clamp: %#v", first)
	}

	const tolerance = 0.05
	firstFactor := first.Zoom / initial.Zoom
	firstX, firstY := first.X/(1-firstFactor), first.Y/(1-firstFactor)
	// An inset Canvas changes the image-space anchor for the same window position.
	if math.Abs(firstX-ax) > tolerance || math.Abs(firstY-ay) > tolerance {
		t.Fatalf("initial Canvas viewport origin is inset: native anchor=(%.3f,%.3f), window input=(%d,%d)", firstX, firstY, ax, ay)
	}

	move(bx, by, "keydown", "Control_L", "click", "5", "keyup", "Control_L")
	second := awaitNativeSmokeViewport(t, process, repoPath, first, nil)
	if second.Zoom >= first.Zoom {
		t.Fatalf("native Ctrl+wheel-down should zoom out: first=%+v second=%+v", first, second)
	}
	factor := second.Zoom / first.Zoom
	secondX, secondY := (second.X-factor*first.X)/(1-factor), (second.Y-factor*first.Y)/(1-factor)
	// Physical-pixel coordinates accidentally passed as DIPs at 2x
	// double the measured separation between these two wheel positions.
	if math.Abs(secondX-bx) > tolerance || math.Abs(secondY-by) > tolerance {
		t.Fatalf("native Canvas does not reach the opposite window edge: anchor=(%.3f,%.3f), input=(%d,%d)", secondX, secondY, bx, by)
	}
	t.Logf("full-window Canvas Ctrl+wheel anchors verified near opposite edges at %dx", scale)
}

func awaitNativeSmokeViewport(t *testing.T, process *nativeSmokeProcess, repoPath string, before service.Viewport, retry func()) service.Viewport {
	t.Helper()
	api := &service.ImageService{}
	timeout := time.NewTimer(5 * time.Second)
	defer timeout.Stop()
	tick := time.NewTicker(25 * time.Millisecond)
	defer tick.Stop()
	nextRetry := time.Now().Add(250 * time.Millisecond)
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
		case now := <-tick.C:
			if retry != nil && !now.Before(nextRetry) {
				retry()
				nextRetry = time.Now().Add(250 * time.Millisecond)
			}
		}
	}
}

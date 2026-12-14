//go:build linux && native_window_smoke

package nativeui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"loom/internal/repoapp"
	"loom/internal/repoconfig"
	"loom/internal/service"
)

const nativeSmokeWindowTitle = "Loom"

func TestLinuxNativeWindowSmoke(t *testing.T) {
	if os.Getenv("DISPLAY") == "" {
		t.Fatal("native window smoke requires the Xvfb display supplied by its test task")
	}

	moduleRoot, err := os.Getwd()
	if err != nil {
		t.Fatalf("locate native UI module root: %v", err)
	}
	encoder, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Fatalf("MyGo dev-native preview runtime requires real FFmpeg: %v", err)
	}
	t.Logf("entrypoint=./cmd/loom-native-dev; FFmpeg=%s", encoder)
	binaryPath := buildNativeDevBinary(t, moduleRoot)
	closeSenderPath := buildNativeSmokeCloseSender(t, moduleRoot)
	t.Run("cursor-zoom", func(t *testing.T) {
		root := t.TempDir()
		paths := nativeSmokePaths(t, root)
		repoPath, oldOpenedAt := seedNativeSmokeRecent(t, root)
		samples := seedNativeSmokeCanvasMedia(t, repoPath, nativeSmokeWheelStartZoom, true)
		setNativeSmokeViewport(t, repoPath, nativeSmokeWheelStartZoom)
		runNativeSmokeJourney(t, binaryPath, closeSenderPath, paths, repoPath, oldOpenedAt, samples, true)
	})
	t.Run("saved-overview", func(t *testing.T) {
		const zoom = 0.05
		root := t.TempDir()
		paths := nativeSmokePaths(t, root)
		repoPath, oldOpenedAt := seedNativeSmokeRecent(t, root)
		samples := seedNativeSmokeCanvasMedia(t, repoPath, zoom, false)
		setNativeSmokeViewport(t, repoPath, zoom)
		for _, stage := range []string{"cold", "reopen"} {
			if !t.Run(stage, func(t *testing.T) {
				runNativeSmokeJourney(t, binaryPath, closeSenderPath, paths, repoPath, oldOpenedAt, samples, false)
				v, err := (&service.ImageService{}).GetViewport(repoPath)
				if err != nil || v == nil || *v != (service.Viewport{Zoom: zoom}) {
					t.Fatalf("saved overview camera changed: %+v / %v", v, err)
				}
			}) {
				return
			}
			oldOpenedAt = nativeSmokeRecentOpenedAt(t, repoPath)
		}
	})
}

func nativeSmokePaths(t *testing.T, root string) map[string]string {
	t.Helper()
	paths := map[string]string{
		"HOME":            filepath.Join(root, "home"),
		"XDG_CONFIG_HOME": filepath.Join(root, "config"),
		"XDG_CACHE_HOME":  filepath.Join(root, "cache"),
		"XDG_DATA_HOME":   filepath.Join(root, "data"),
		"XDG_STATE_HOME":  filepath.Join(root, "state"),
		"XDG_RUNTIME_DIR": filepath.Join(root, "runtime"),
	}
	for name, path := range paths {
		mode := os.FileMode(0o700)
		if name != "XDG_RUNTIME_DIR" {
			mode = 0o755
		}
		if err := os.MkdirAll(path, mode); err != nil {
			t.Fatalf("create synthetic %s directory: %v", name, err)
		}
	}
	t.Setenv("XDG_CONFIG_HOME", paths["XDG_CONFIG_HOME"])
	return paths
}
func setNativeSmokeViewport(t *testing.T, path string, zoom float64) {
	t.Helper()
	if err := (&service.ImageService{}).SetViewport(path, service.Viewport{Zoom: zoom}); err != nil {
		t.Fatalf("seed native Canvas camera: %v", err)
	}
}
func runNativeSmokeJourney(t *testing.T, binaryPath, closeSenderPath string, paths map[string]string, repoPath string,
	oldOpenedAt time.Time, canvasSamples []nativeSmokePixelSample, checkWheel bool) {
	t.Helper()
	if got := nativeSmokeRecentOpenedAt(t, repoPath); !got.Equal(oldOpenedAt) {
		t.Fatalf("seeded recent timestamp = %s; want %s", got, oldOpenedAt)
	}

	// Startup and the exercised recent-row action use Loom's in-process
	// repository/config APIs; they do not invoke dialogs or helper processes.
	// Launch the binary directly, not through a shell or `go run`, so failure
	// cleanup signals its retained process handle, not a reusable group ID.
	command := exec.Command(binaryPath)
	command.Env = nativeSmokeEnvironment(paths)
	process := &nativeSmokeProcess{command: command, done: make(chan struct{}), output: &lockedOutput{}}
	command.Stdout = process.output
	command.Stderr = process.output
	if err := command.Start(); err != nil {
		t.Fatalf("start synthetic native app: %v", err)
	}
	go func() {
		process.err = command.Wait()
		close(process.done)
	}()
	t.Cleanup(func() {
		process.stopAndReap(t)
		select {
		case <-process.done:
			if !t.Failed() {
				return
			}
			t.Logf("synthetic native app stdout/stderr:\n%s", strings.TrimSpace(process.output.String()))
		default:
			t.Errorf("native app was not reaped; stdout/stderr were not read concurrently")
		}
	})

	windowID := waitForNativeSmokeWindow(t, process)
	if err := verifyNativeSmokeWindowProcess(windowID, command.Process.Pid, binaryPath); err != nil {
		t.Fatal(err)
	}
	if got := nativeSmokeRecentOpenedAt(t, repoPath); !got.Equal(oldOpenedAt) {
		t.Fatalf("recent timestamp changed before input: %s", got)
	}
	if !process.alive() {
		t.Fatal("native app exited before real input")
	}

	// The fixed native landing layout places the first full-width recent row
	// directly below the header (~73px), RECENT label (~36px), and scroll padding
	// (~8px), spanning roughly y=117..185. This sends a real X11 pointer click;
	// the config write below, not a screenshot, proves handling.
	// The pointer can already be on this row after relaunch. Do not wait
	// for motion before clicking.
	scale := nativeSmokeWindowScale(t, windowID)
	if _, err := runNativeSmokeCommand(3*time.Second, "xdotool", "mousemove", "--window", windowID, strconv.Itoa(500*scale), strconv.Itoa(148*scale), "click", "1"); err != nil {
		t.Fatalf("click synthetic recent row: %v", err)
	}
	openedAt := waitForNativeSmokeRecentTouch(t, process, repoPath, oldOpenedAt)
	if !openedAt.After(oldOpenedAt) || openedAt.After(time.Now().Add(time.Second)) {
		t.Fatalf("handled recent click wrote unexpected openedAt timestamp %s", openedAt)
	}
	if !process.alive() {
		t.Fatal("native app exited after recent-row input and before close request")
	}

	verifyNativeSmokeFirstCanvasPixels(t, process, binaryPath, windowID, scale, canvasSamples, checkWheel)
	if checkWheel {
		verifyNativeKeyboardHelp(t, windowID, scale)
		verifyNativeSmokeWheel(t, process, repoPath, windowID, scale)
	}
	title, err := runNativeSmokeCommand(3*time.Second, "xdotool", "getwindowname", windowID)
	if err != nil || strings.TrimSpace(string(title)) != nativeSmokeWindowTitle {
		t.Fatalf("opening a repository must retain the Loom window title: %q, %v", title, err)
	}

	protocols, err := runNativeSmokeCommand(3*time.Second, "xprop", "-id", windowID, "WM_PROTOCOLS")
	if err != nil {
		t.Fatalf("read close protocols from mapped native window: %v", err)
	}
	if !bytes.Contains(protocols, []byte("WM_DELETE_WINDOW")) {
		t.Fatalf("mapped native window does not advertise WM_DELETE_WINDOW: %s", strings.TrimSpace(string(protocols)))
	}
	if err := verifyNativeSmokeWindowProcess(windowID, command.Process.Pid, binaryPath); err != nil {
		t.Fatalf("verify close target: %v", err)
	}

	// The helper sends one ICCCM WM_PROTOCOLS/WM_DELETE_WINDOW ClientMessage
	// directly to this window. It never destroys the X11 window.
	if _, err := runNativeSmokeCommand(3*time.Second, closeSenderPath, windowID); err != nil {
		t.Fatalf("send WM_DELETE_WINDOW to mapped native window: %v", err)
	}
	closeTimeout := time.NewTimer(20 * time.Second)
	defer closeTimeout.Stop()
	select {
	case <-process.done:
		if process.err != nil {
			t.Fatalf("native app failed after normal window close: %v", process.err)
		}
	case <-closeTimeout.C:
		t.Fatal("native app did not exit after WM_DELETE_WINDOW and RunApp shutdown")
	}
}

func buildNativeDevBinary(t *testing.T, moduleRoot string) string {
	t.Helper()
	binaryPath := filepath.Join(t.TempDir(), "loom-native-dev")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, "go", "build", "-mod=readonly", "-tags", "purego", "-o", binaryPath, "./cmd/loom-native-dev")
	command.Dir = moduleRoot
	output, err := command.CombinedOutput()
	if err != nil {
		if ctx.Err() != nil {
			t.Fatalf("build actual purego native command timed out: %v", ctx.Err())
		}
		t.Fatalf("build actual purego native command: %v\n%s", err, strings.TrimSpace(string(output)))
	}
	return binaryPath
}

func buildNativeSmokeCloseSender(t *testing.T, moduleRoot string) string {
	t.Helper()
	sourcePath := filepath.Join(moduleRoot, "testdata", "send_wm_delete.c")
	flags, err := runNativeSmokeCommand(3*time.Second, "pkg-config", "--cflags", "--libs", "x11")
	if err != nil {
		t.Fatalf("read synthetic X11 helper build flags: %v", err)
	}
	helperPath := filepath.Join(t.TempDir(), "send-wm-delete")
	args := append([]string{"-O2", "-Wall", "-Wextra", "-Werror", "-o", helperPath, sourcePath}, strings.Fields(string(flags))...)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, "cc", args...)
	output, err := command.CombinedOutput()
	if err != nil {
		if ctx.Err() != nil {
			t.Fatalf("build WM_DELETE_WINDOW sender timed out: %v", ctx.Err())
		}
		t.Fatalf("build WM_DELETE_WINDOW sender: %v\n%s", err, strings.TrimSpace(string(output)))
	}
	return helperPath
}

func seedNativeSmokeRecent(t *testing.T, root string) (string, time.Time) {
	t.Helper()
	path := filepath.Join(root, "Synthetic Recent Repository")
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatalf("create synthetic repository: %v", err)
	}
	repository, err := repoapp.New(nil).Open(path)
	if err != nil {
		t.Fatalf("seed synthetic repository through repoapp: %v", err)
	}
	config, err := repoconfig.Load()
	if err != nil {
		t.Fatalf("load synthetic recent config: %v", err)
	}
	if len(config.Recent) == 0 || config.Recent[0].Path != repository.Path {
		t.Fatalf("repoapp did not seed canonical synthetic recent path")
	}
	oldOpenedAt := time.Date(2001, time.January, 1, 0, 0, 0, 0, time.UTC)
	config.Recent[0].OpenedAt = oldOpenedAt
	if err := config.Save(); err != nil {
		t.Fatalf("seed synthetic recent timestamp: %v", err)
	}
	return repository.Path, oldOpenedAt
}

func nativeSmokeEnvironment(paths map[string]string) []string {
	environment := make([]string, 0, len(os.Environ())+len(paths)+2)
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if _, replace := paths[name]; replace || name == "GDK_BACKEND" || name == "NO_AT_BRIDGE" {
			continue
		}
		environment = append(environment, entry)
	}
	for _, name := range []string{
		"HOME",
		"XDG_CONFIG_HOME",
		"XDG_CACHE_HOME",
		"XDG_DATA_HOME",
		"XDG_STATE_HOME",
		"XDG_RUNTIME_DIR",
	} {
		environment = append(environment, name+"="+paths[name])
	}
	environment = append(environment, "GDK_BACKEND=x11", "NO_AT_BRIDGE=1")
	return environment
}

func waitForNativeSmokeWindow(t *testing.T, process *nativeSmokeProcess) string {
	t.Helper()
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	timeout := time.NewTimer(20 * time.Second)
	defer timeout.Stop()
	for {
		if !process.alive() {
			t.Fatalf("native app exited before mapping its window: %v", process.err)
		}
		windowID, err := findNativeSmokeWindow(process.command.Process.Pid)
		if err != nil {
			t.Fatalf("find mapped native window: %v", err)
		}
		if windowID != "" {
			return windowID
		}
		select {
		case <-process.done:
			t.Fatalf("native app exited before mapping its window: %v", process.err)
		case <-ticker.C:
		case <-timeout.C:
			t.Fatal("native app did not map a window for its process within the readiness bound")
		}
	}
}

func findNativeSmokeWindow(pid int) (string, error) {
	output, err := runNativeSmokeCommand(3*time.Second, "xdotool", "search", "--onlyvisible", "--pid", strconv.Itoa(pid))
	if err != nil {
		var exitError *exec.ExitError
		if errors.As(err, &exitError) && exitError.ExitCode() == 1 {
			message := strings.ToLower(strings.TrimSpace(string(output)))
			if message == "" || strings.Contains(message, "no windows") {
				return "", nil
			}
		}
		return "", err
	}
	for _, id := range strings.Fields(string(output)) {
		owner, err := runNativeSmokeCommand(3*time.Second, "xdotool", "getwindowpid", id)
		if err != nil {
			return "", err
		}
		windowPID, err := strconv.Atoi(strings.TrimSpace(string(owner)))
		if err != nil || windowPID != pid {
			continue
		}
		name, err := runNativeSmokeCommand(3*time.Second, "xdotool", "getwindowname", id)
		if err != nil {
			return "", err
		}
		if strings.TrimSpace(string(name)) == nativeSmokeWindowTitle {
			return id, nil
		}
	}
	return "", nil
}

func verifyNativeSmokeWindowProcess(windowID string, pid int, binaryPath string) error {
	owner, err := runNativeSmokeCommand(3*time.Second, "xdotool", "getwindowpid", windowID)
	if err != nil {
		return fmt.Errorf("read mapped window PID: %w", err)
	}
	windowPID, err := strconv.Atoi(strings.TrimSpace(string(owner)))
	if err != nil || windowPID != pid {
		return fmt.Errorf("mapped window PID = %q; want native app PID %d", strings.TrimSpace(string(owner)), pid)
	}
	actualExecutable, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid))
	if err != nil {
		return fmt.Errorf("read native process executable: %w", err)
	}
	actualExecutable, err = filepath.EvalSymlinks(actualExecutable)
	if err != nil {
		return fmt.Errorf("resolve native process executable: %w", err)
	}
	expectedExecutable, err := filepath.EvalSymlinks(binaryPath)
	if err != nil {
		return fmt.Errorf("resolve built native executable: %w", err)
	}
	if actualExecutable != expectedExecutable {
		return fmt.Errorf("mapped window belongs to executable %q; want built native command", actualExecutable)
	}
	return nil
}

func waitForNativeSmokeRecentTouch(t *testing.T, process *nativeSmokeProcess, repoPath string, oldOpenedAt time.Time) time.Time {
	t.Helper()
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	timeout := time.NewTimer(15 * time.Second)
	defer timeout.Stop()
	var lastReadErr error
	var lastObservedOpenedAt time.Time
	for {
		if !process.alive() {
			t.Fatalf("native app exited before recent config changed: %v", process.err)
		}
		config, err := repoconfig.Load()
		if err != nil {
			lastReadErr = err
		} else {
			for _, recent := range config.Recent {
				if recent.Path == repoPath {
					lastObservedOpenedAt = recent.OpenedAt
					if recent.OpenedAt.After(oldOpenedAt) {
						return recent.OpenedAt
					}
					break
				}
			}
		}
		select {
		case <-process.done:
			t.Fatalf("native app exited before recent config changed: %v", process.err)
		case <-ticker.C:
		case <-timeout.C:
			if lastReadErr != nil {
				t.Fatalf("recent-row click did not update synthetic openedAt before timeout; last valid openedAt %s; last config read error: %v", lastObservedOpenedAt, lastReadErr)
			}
			t.Fatalf("recent-row click did not update the synthetic canonical recent openedAt value before timeout; last observed openedAt %s", lastObservedOpenedAt)
		}
	}
}

func nativeSmokeRecentOpenedAt(t *testing.T, repoPath string) time.Time {
	t.Helper()
	config, err := repoconfig.Load()
	if err != nil {
		t.Fatalf("read synthetic recent config: %v", err)
	}
	for _, recent := range config.Recent {
		if recent.Path == repoPath {
			return recent.OpenedAt
		}
	}
	t.Fatalf("canonical synthetic repository is absent from recent config")
	return time.Time{}
}

func runNativeSmokeCommand(timeout time.Duration, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	command := exec.CommandContext(ctx, name, args...)
	output, err := command.CombinedOutput()
	if err != nil {
		if ctx.Err() != nil {
			return output, fmt.Errorf("%s timed out: %w", name, ctx.Err())
		}
		return output, fmt.Errorf("%s failed: %w: %s", name, err, strings.TrimSpace(string(output)))
	}
	return output, nil
}

type nativeSmokeProcess struct {
	command *exec.Cmd
	done    chan struct{}
	err     error
	output  *lockedOutput
}

func (p *nativeSmokeProcess) alive() bool {
	select {
	case <-p.done:
		return false
	default:
		return true
	}
}

func (p *nativeSmokeProcess) stopAndReap(t *testing.T) {
	t.Helper()
	if !p.alive() {
		return
	}
	if err := p.command.Process.Signal(syscall.SIGTERM); err != nil && !errors.Is(err, os.ErrProcessDone) && !errors.Is(err, syscall.ESRCH) {
		t.Errorf("stop failed native smoke process: %v", err)
	}
	select {
	case <-p.done:
		return
	case <-time.After(2 * time.Second):
	}
	if err := p.command.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) && !errors.Is(err, syscall.ESRCH) {
		t.Errorf("force-stop failed native smoke process: %v", err)
	}
	select {
	case <-p.done:
	case <-time.After(2 * time.Second):
		t.Error("failed native smoke process was not reaped after bounded cleanup")
	}
}

// Exercise the GTK key path, which Tester's injected layout symbol skips.
// Compare the Settings title with Ctrl+, in the same window so this works
// across fonts and themes, independent of which page is active in the centered 680×480 dialog.
func verifyNativeKeyboardHelp(t *testing.T, windowID string, scale int) {
	t.Helper()
	key := func(chord string) {
		t.Helper()
		if _, err := runNativeSmokeCommand(3*time.Second, "xdotool", "windowfocus", "--sync", windowID, "key", chord); err != nil {
			t.Fatalf("send %s: %v", chord, err)
		}
	}
	crop := fmt.Sprintf("%dx%d+%d+%d", 110*scale, 32*scale, 274*scale, 171*scale)
	title := func() []byte {
		t.Helper()
		pixels, err := runNativeSmokeCommand(3*time.Second, "import", "-silent", "-window", windowID, "-crop", crop, "-depth", "8", "rgb:-")
		if err != nil || len(pixels) != 110*32*scale*scale*3 {
			t.Fatalf("read Settings title pixels: %d bytes, %v", len(pixels), err)
		}
		return pixels
	}
	await := func(chord string, reference []byte, equal bool) []byte {
		t.Helper()
		key(chord)
		for deadline := time.Now().Add(4 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
			if pixels := title(); bytes.Equal(pixels, reference) == equal {
				return pixels
			}
		}
		t.Fatalf("unexpected Settings title after %s", chord)
		return nil
	}
	canvas := title()
	settings := await("ctrl+comma", canvas, false)
	await("Escape", settings, false)
	// The smoke task uses an isolated Xvfb with its default US keymap.
	await("shift+slash", settings, true)
	await("Escape", settings, false)
	t.Log("native Shift+/ and Ctrl+, showed the same Settings title; Escape dismissed it")
}

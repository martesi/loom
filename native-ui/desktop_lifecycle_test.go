package nativeui

import (
	"bytes"
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"loom/internal/repoapp"
	"loom/internal/service"
	"loom/internal/store"
	"modernc.org/sqlite"
)

const lifecycleHelperEnv = "LOOM_NATIVE_DESKTOP_LIFECYCLE_HELPER"

func TestDesktopRunAppPanicSubprocessHelper(t *testing.T) {
	if os.Getenv(lifecycleHelperEnv) != "1" {
		return
	}
	repoPath := os.Getenv("LOOM_NATIVE_DESKTOP_LIFECYCLE_REPO")
	startedPath := os.Getenv("LOOM_NATIVE_DESKTOP_LIFECYCLE_STARTED")
	beginPath := os.Getenv("LOOM_NATIVE_DESKTOP_LIFECYCLE_BEGIN")
	workStartedPath := os.Getenv("LOOM_NATIVE_DESKTOP_LIFECYCLE_WORK_STARTED")
	quitPath := os.Getenv("LOOM_NATIVE_DESKTOP_LIFECYCLE_QUIT")
	dbReleasePath := os.Getenv("LOOM_NATIVE_DESKTOP_LIFECYCLE_DB_RELEASE")
	dbGatePath := os.Getenv("LOOM_NATIVE_DESKTOP_LIFECYCLE_DB_GATE")
	dbFailure := os.Getenv("LOOM_NATIVE_DESKTOP_LIFECYCLE_DB_FAILURE") == "1"
	deadlinePath := os.Getenv("LOOM_NATIVE_DESKTOP_LIFECYCLE_DEADLINE")
	loopReturnedPath := os.Getenv("LOOM_NATIVE_DESKTOP_LIFECYCLE_LOOP_RETURNED")
	panicPreservedPath := os.Getenv("LOOM_NATIVE_DESKTOP_LIFECYCLE_PANIC_PRESERVED")
	trashPath, imageID, err := seedExpiredTrash(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	gateRelease := make(chan struct{})
	var gateOnce sync.Once
	if err := sqlite.RegisterScalarFunction("loom_test_hold_expired_purge", 0, func(_ *sqlite.FunctionContext, _ []driver.Value) (driver.Value, error) {
		var gateErr error
		gateOnce.Do(func() {
			gateErr = os.WriteFile(dbGatePath, []byte("file removed; row delete gated"), 0o600)
		})
		if gateErr != nil {
			return nil, gateErr
		}
		<-gateRelease
		if dbFailure {
			return nil, errors.New("injected purge delete failure")
		}
		return int64(0), nil
	}); err != nil {
		t.Fatal(err)
	}
	repository, err := store.Bootstrap(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	trigger := fmt.Sprintf(`CREATE TRIGGER loom_test_hold_expired_purge BEFORE DELETE ON images WHEN OLD.id = %d BEGIN SELECT loom_test_hold_expired_purge(); END`, imageID)
	if _, err := repository.DB.Exec(trigger); err != nil {
		_ = repository.Close()
		t.Fatal(err)
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
	go func() {
		if err := waitForLifecycleSignal(dbReleasePath); err != nil {
			return
		}
		close(gateRelease)
	}()

	desktop := NewDesktop(nil)
	desktop.attachDispatcher(newQueuedDispatcher())
	if err := os.WriteFile(startedPath, []byte(trashPath), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := waitForLifecycleSignal(beginPath); err != nil {
		t.Fatal(err)
	}
	desktop.startLoad(func(context.Context) (*WorkspaceData, []repoapp.Repository, error) {
		if err := os.WriteFile(workStartedPath, []byte("running"), 0o600); err != nil {
			return nil, nil, err
		}
		repository, err := repoapp.New(nil).Open(repoPath)
		if err != nil {
			return nil, nil, err
		}
		workspace, err := LoadWorkspace(*repository)
		if err != nil {
			return nil, nil, err
		}
		recent, err := repoapp.New(nil).ListRecent()
		return workspace, recent, err
	})

	defer func() {
		recovered := recover()
		if recovered != "native app loop panic sentinel" {
			t.Errorf("RunApp panic = %#v, want original sentinel", recovered)
		}
		if err := os.WriteFile(panicPreservedPath, []byte(fmt.Sprint(recovered)), 0o600); err != nil {
			t.Errorf("record recovered panic: %v", err)
		}
	}()
	_ = desktop.runApp(func() error {
		if err := waitForLifecycleSignal(quitPath); err != nil {
			return err
		}
		if err := os.WriteFile(loopReturnedPath, []byte("returned"), 0o600); err != nil {
			return err
		}
		panic("native app loop panic sentinel")
	}, 100*time.Millisecond, func() {
		_ = os.WriteFile(deadlinePath, []byte("expired"), 0o600)
	})
}

func TestDesktopRunAppSubprocessDrainsMutationAndPreservesPanic(t *testing.T) {
	root := t.TempDir()
	repoPath := filepath.Join(root, "repository")
	if err := os.MkdirAll(repoPath, 0o755); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(root, "config")
	if err := os.MkdirAll(configPath, 0o700); err != nil {
		t.Fatal(err)
	}
	signals := map[string]string{
		"LOOM_NATIVE_DESKTOP_LIFECYCLE_REPO":            repoPath,
		"LOOM_NATIVE_DESKTOP_LIFECYCLE_STARTED":         filepath.Join(root, "started"),
		"LOOM_NATIVE_DESKTOP_LIFECYCLE_BEGIN":           filepath.Join(root, "begin"),
		"LOOM_NATIVE_DESKTOP_LIFECYCLE_WORK_STARTED":    filepath.Join(root, "work-started"),
		"LOOM_NATIVE_DESKTOP_LIFECYCLE_QUIT":            filepath.Join(root, "quit"),
		"LOOM_NATIVE_DESKTOP_LIFECYCLE_DB_RELEASE":      filepath.Join(root, "db-release"),
		"LOOM_NATIVE_DESKTOP_LIFECYCLE_DB_GATE":         filepath.Join(root, "db-gate"),
		"LOOM_NATIVE_DESKTOP_LIFECYCLE_DEADLINE":        filepath.Join(root, "deadline"),
		"LOOM_NATIVE_DESKTOP_LIFECYCLE_LOOP_RETURNED":   filepath.Join(root, "loop-returned"),
		"LOOM_NATIVE_DESKTOP_LIFECYCLE_PANIC_PRESERVED": filepath.Join(root, "panic-preserved"),
	}
	command := exec.Command(os.Args[0], "-test.run=^TestDesktopRunAppPanicSubprocessHelper$")
	command.Env = append(os.Environ(), lifecycleHelperEnv+"=1", "XDG_CONFIG_HOME="+configPath, "APPDATA="+configPath, "LOOM_NATIVE_DESKTOP_LIFECYCLE_DB_FAILURE=1")
	for name, value := range signals {
		command.Env = append(command.Env, name+"="+value)
	}
	var output lockedOutput
	command.Stdout = &output
	command.Stderr = &output
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	waited := make(chan error, 1)
	go func() { waited <- command.Wait() }()
	defer func() {
		// Let the real purge and deferred shutdown finish before terminating the
		// test-owned process if it cannot exit on its own.
		_ = os.WriteFile(signals["LOOM_NATIVE_DESKTOP_LIFECYCLE_BEGIN"], nil, 0o600)
		_ = os.WriteFile(signals["LOOM_NATIVE_DESKTOP_LIFECYCLE_QUIT"], nil, 0o600)
		_ = os.WriteFile(signals["LOOM_NATIVE_DESKTOP_LIFECYCLE_DB_RELEASE"], nil, 0o600)
		select {
		case <-waited:
		case <-time.After(10 * time.Second):
			t.Error("helper did not exit after releasing its event loop and database gates; terminating test-owned subprocess")
			if err := command.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
				t.Errorf("terminate stuck test-owned helper: %v", err)
			}
			select {
			case <-waited:
			case <-time.After(2 * time.Second):
				t.Error("test-owned helper did not report exit after termination")
			}
		}
	}()

	started, err := waitForFileOrExit(signals["LOOM_NATIVE_DESKTOP_LIFECYCLE_STARTED"], waited, 10*time.Second)
	if err != nil {
		t.Fatalf("wait for accepted navigation: %v; child output: %s", err, output.String())
	}
	trashPath := strings.TrimSpace(string(started))
	if _, err := os.Stat(trashPath); err != nil {
		t.Fatalf("expired trash fixture missing before purge: %v", err)
	}
	if err := os.WriteFile(signals["LOOM_NATIVE_DESKTOP_LIFECYCLE_BEGIN"], nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := waitForFileOrExit(signals["LOOM_NATIVE_DESKTOP_LIFECYCLE_WORK_STARTED"], waited, 10*time.Second); err != nil {
		t.Fatalf("wait for accepted navigation to start: %v; child output: %s", err, output.String())
	}
	if err := os.WriteFile(signals["LOOM_NATIVE_DESKTOP_LIFECYCLE_QUIT"], nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := waitForFileOrExit(signals["LOOM_NATIVE_DESKTOP_LIFECYCLE_LOOP_RETURNED"], waited, 10*time.Second); err != nil {
		t.Fatalf("wait for panicking app loop to return: %v; child output: %s", err, output.String())
	}
	if _, err := waitForFileOrExit(signals["LOOM_NATIVE_DESKTOP_LIFECYCLE_DEADLINE"], waited, 10*time.Second); err != nil {
		t.Fatalf("wait for injected shutdown deadline: %v; child output: %s", err, output.String())
	}
	if _, err := waitForFileOrExit(signals["LOOM_NATIVE_DESKTOP_LIFECYCLE_DB_GATE"], waited, 10*time.Second); err != nil {
		t.Fatalf("wait for real purge to pause before deleting its DB row: %v; child output: %s", err, output.String())
	}
	if _, err := os.Stat(trashPath); !os.IsNotExist(err) {
		t.Fatalf("purge gate did not run after the filesystem removal: %v", err)
	}
	select {
	case err := <-waited:
		waited <- err
		t.Fatalf("subprocess exited while purge was blocked after deleting the file: %v; output: %s", err, output.String())
	case <-time.After(50 * time.Millisecond):
	}
	if _, err := os.Stat(signals["LOOM_NATIVE_DESKTOP_LIFECYCLE_PANIC_PRESERVED"]); !os.IsNotExist(err) {
		t.Fatalf("panic escaped before shutdown finished: stat error = %v", err)
	}
	if err := os.WriteFile(signals["LOOM_NATIVE_DESKTOP_LIFECYCLE_DB_RELEASE"], nil, 0o600); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-waited:
		waited <- err
		if err != nil {
			t.Fatalf("subprocess failed after cleanup: %v; output: %s", err, output.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("subprocess did not finish shutdown after releasing DB lock; output: %s", output.String())
	}
	if _, err := os.Stat(signals["LOOM_NATIVE_DESKTOP_LIFECYCLE_PANIC_PRESERVED"]); err != nil {
		t.Fatalf("original app-loop panic was not recovered after shutdown: %v", err)
	}
	if panicValue, err := os.ReadFile(signals["LOOM_NATIVE_DESKTOP_LIFECYCLE_PANIC_PRESERVED"]); err != nil || string(panicValue) != "native app loop panic sentinel" {
		t.Fatalf("recovered panic = %q, %v; want original sentinel", panicValue, err)
	}
	if !strings.Contains(output.String(), "injected purge delete failure") {
		t.Fatalf("shutdown failure missing from panic diagnostics: %s", output.String())
	}
	if _, err := os.Stat(trashPath); !os.IsNotExist(err) {
		t.Fatalf("purged file remains after shutdown: %v", err)
	}
	repository, err := store.Bootstrap(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	var imageCount, trashedCount int
	err = repository.DB.QueryRow(`SELECT COUNT(*), COALESCE(SUM(trashed), 0) FROM images`).Scan(&imageCount, &trashedCount)
	closeErr := repository.Close()
	if err != nil {
		t.Fatal(err)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}
	if imageCount != 1 || trashedCount != 1 {
		t.Fatalf("failed purge DB state after shutdown = %d rows, %d trashed; want the expired trash row retained", imageCount, trashedCount)
	}
}

func TestDesktopRunAppReportsFailureFromInFlightNavigation(t *testing.T) {
	isolateConfigDir(t)
	desktop := NewDesktop(nil)
	desktop.attachDispatcher(newQueuedDispatcher())
	started := make(chan struct{})
	release := make(chan struct{})
	operationErr := errors.New("navigation failed after window close")
	runDone := make(chan error, 1)
	var releaseOnce sync.Once
	releaseOperation := func() { releaseOnce.Do(func() { close(release) }) }
	go func() {
		runDone <- desktop.RunApp(func() error {
			desktop.startLoad(func(context.Context) (*WorkspaceData, []repoapp.Repository, error) {
				close(started)
				<-release
				return nil, nil, operationErr
			})
			<-started
			// Close inside the loop makes the outstanding command part of its
			// shutdown snapshot before RunApp's deferred close runs.
			desktop.Close()
			return nil
		})
	}()
	closeDesktopAndRelease := func() {
		releaseOperation()
		desktop.Close()
	}
	t.Cleanup(closeDesktopAndRelease)

	select {
	case err := <-runDone:
		t.Fatalf("RunApp returned before in-flight operation ended: %v", err)
	case <-time.After(25 * time.Millisecond):
	}
	releaseOperation()
	err := <-runDone
	if !errors.Is(err, operationErr) {
		t.Fatalf("RunApp() error = %v, want in-flight operation error", err)
	}
}

func seedExpiredTrash(repoPath string) (string, int64, error) {
	repository, err := store.Bootstrap(repoPath)
	if err != nil {
		return "", 0, err
	}
	// The purge containment check compares against Repo.Path, so seed the DB
	// with the same canonical root spelling used by repository operations.
	activePath := filepath.Join(repository.Path, "expired.png")
	if err := os.WriteFile(activePath, []byte("synthetic image bytes"), 0o600); err != nil {
		_ = repository.Close()
		return "", 0, err
	}
	result, err := repository.DB.Exec(`INSERT INTO images (file_path) VALUES (?)`, activePath)
	if err != nil {
		_ = repository.Close()
		return "", 0, err
	}
	id, err := result.LastInsertId()
	if err != nil {
		_ = repository.Close()
		return "", 0, err
	}
	if err := repository.Close(); err != nil {
		return "", 0, err
	}
	if err := (&service.ImageService{}).TrashImage(repoPath, id); err != nil {
		return "", 0, err
	}
	repository, err = store.Bootstrap(repoPath)
	if err != nil {
		return "", 0, err
	}
	trashPath, err := repository.GetFilePath(id)
	if err == nil {
		_, err = repository.DB.Exec(`UPDATE images SET trashed_at = ? WHERE id = ?`, "2000-01-01T00:00:00.000Z", id)
	}
	closeErr := repository.Close()
	if err != nil {
		return "", 0, err
	}
	if closeErr != nil {
		return "", 0, closeErr
	}
	return trashPath, id, nil
}

func waitForLifecycleSignal(path string) error {
	for {
		if _, err := os.Stat(path); err == nil {
			return nil
		} else if !os.IsNotExist(err) {
			return err
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func waitForFileOrExit(path string, exited chan error, timeout time.Duration) ([]byte, error) {
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		if data, err := os.ReadFile(path); err == nil && len(data) > 0 {
			return data, nil
		} else if !os.IsNotExist(err) {
			return nil, err
		}
		select {
		case err := <-exited:
			exited <- err
			return nil, fmt.Errorf("helper exited before creating %s: %w", filepath.Base(path), err)
		case <-deadline.C:
			return nil, fmt.Errorf("timed out waiting for %s", filepath.Base(path))
		case <-ticker.C:
		}
	}
}

type lockedOutput struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (o *lockedOutput) Write(data []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.buf.Write(data)
}

func (o *lockedOutput) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.buf.String()
}

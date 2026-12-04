package nativeui

import (
	"bytes"
	"context"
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
)

const lifecycleHelperEnv = "LOOM_NATIVE_DESKTOP_LIFECYCLE_HELPER"

func TestDesktopRunAppSubprocessHelper(t *testing.T) {
	if os.Getenv(lifecycleHelperEnv) != "1" {
		return
	}
	repoPath := os.Getenv("LOOM_NATIVE_DESKTOP_LIFECYCLE_REPO")
	startedPath := os.Getenv("LOOM_NATIVE_DESKTOP_LIFECYCLE_STARTED")
	quitPath := os.Getenv("LOOM_NATIVE_DESKTOP_LIFECYCLE_QUIT")
	releasePath := os.Getenv("LOOM_NATIVE_DESKTOP_LIFECYCLE_RELEASE")
	loopReturnedPath := os.Getenv("LOOM_NATIVE_DESKTOP_LIFECYCLE_LOOP_RETURNED")
	mutationDonePath := os.Getenv("LOOM_NATIVE_DESKTOP_LIFECYCLE_MUTATION_DONE")
	trashPath, err := seedExpiredTrash(repoPath)
	if err != nil {
		t.Fatal(err)
	}

	desktop := NewDesktop(nil)
	desktop.attachDispatcher(newQueuedDispatcher())
	desktop.startLoad(func(context.Context) (*WorkspaceData, []repoapp.Repository, error) {
		if err := os.WriteFile(startedPath, []byte(trashPath), 0o600); err != nil {
			return nil, nil, err
		}
		if err := waitForLifecycleSignal(releasePath); err != nil {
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
		if err != nil {
			return nil, nil, err
		}
		if err := os.WriteFile(mutationDonePath, []byte("complete"), 0o600); err != nil {
			return nil, nil, err
		}
		return workspace, recent, nil
	})

	if err := desktop.RunApp(func() error {
		if err := waitForLifecycleSignal(quitPath); err != nil {
			return err
		}
		return os.WriteFile(loopReturnedPath, []byte("returned"), 0o600)
	}); err != nil {
		t.Fatal(err)
	}
}

func TestDesktopRunAppSubprocessWaitsPastDeadlineForExpiredTrashPurge(t *testing.T) {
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
		"LOOM_NATIVE_DESKTOP_LIFECYCLE_REPO":          repoPath,
		"LOOM_NATIVE_DESKTOP_LIFECYCLE_STARTED":       filepath.Join(root, "started"),
		"LOOM_NATIVE_DESKTOP_LIFECYCLE_QUIT":          filepath.Join(root, "quit"),
		"LOOM_NATIVE_DESKTOP_LIFECYCLE_RELEASE":       filepath.Join(root, "release"),
		"LOOM_NATIVE_DESKTOP_LIFECYCLE_LOOP_RETURNED": filepath.Join(root, "loop-returned"),
		"LOOM_NATIVE_DESKTOP_LIFECYCLE_MUTATION_DONE": filepath.Join(root, "mutation-done"),
	}
	command := exec.Command(os.Args[0], "-test.run=^TestDesktopRunAppSubprocessHelper$")
	command.Env = append(os.Environ(), lifecycleHelperEnv+"=1", "XDG_CONFIG_HOME="+configPath, "APPDATA="+configPath)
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
		// Release both gates on every failure path. This test never kills the
		// helper process; it lets its repository operation and shutdown finish.
		_ = os.WriteFile(signals["LOOM_NATIVE_DESKTOP_LIFECYCLE_QUIT"], nil, 0o600)
		_ = os.WriteFile(signals["LOOM_NATIVE_DESKTOP_LIFECYCLE_RELEASE"], nil, 0o600)
		select {
		case <-waited:
		case <-time.After(10 * time.Second):
			t.Error("helper did not exit after releasing the app loop and operation")
		}
	}()

	started, err := waitForFileOrExit(signals["LOOM_NATIVE_DESKTOP_LIFECYCLE_STARTED"], waited, 10*time.Second)
	if err != nil {
		t.Fatalf("wait for accepted operation: %v; child output: %s", err, output.String())
	}
	trashPath := strings.TrimSpace(string(started))
	if _, err := os.Stat(trashPath); err != nil {
		t.Fatalf("expired trash fixture missing before load: %v", err)
	}
	if err := os.WriteFile(signals["LOOM_NATIVE_DESKTOP_LIFECYCLE_QUIT"], nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := waitForFileOrExit(signals["LOOM_NATIVE_DESKTOP_LIFECYCLE_LOOP_RETURNED"], waited, 10*time.Second); err != nil {
		t.Fatalf("wait for app loop to return: %v; child output: %s", err, output.String())
	}

	// This short test deadline represents the former forced-shutdown window.
	// The app loop has returned, but accepted LoadWorkspace is still blocked.
	select {
	case err := <-waited:
		waited <- err
		t.Fatalf("subprocess exited before accepted work was released: %v; output: %s", err, output.String())
	case <-time.After(150 * time.Millisecond):
	}
	if _, err := os.Stat(trashPath); err != nil {
		t.Fatalf("expired trash was changed before operation release: %v", err)
	}
	if err := os.WriteFile(signals["LOOM_NATIVE_DESKTOP_LIFECYCLE_RELEASE"], nil, 0o600); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-waited:
		waited <- err
		if err != nil {
			t.Fatalf("subprocess exit = %v; output: %s", err, output.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("subprocess did not finish shutdown after release; output: %s", output.String())
	}

	if _, err := os.Stat(signals["LOOM_NATIVE_DESKTOP_LIFECYCLE_MUTATION_DONE"]); err != nil {
		t.Fatalf("accepted operation did not report completion: %v", err)
	}
	if _, err := os.Stat(trashPath); !os.IsNotExist(err) {
		t.Fatalf("expired trash file remains after completed purge: %v", err)
	}
	repository, err := store.Bootstrap(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	images, err := repository.ListImages()
	closeErr := repository.Close()
	if err != nil {
		t.Fatal(err)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}
	if len(images) != 0 {
		t.Fatalf("expired trash row remains after completed purge: %#v", images)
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

func seedExpiredTrash(repoPath string) (string, error) {
	activePath := filepath.Join(repoPath, "expired.png")
	if err := os.WriteFile(activePath, []byte("synthetic image bytes"), 0o600); err != nil {
		return "", err
	}
	repository, err := store.Bootstrap(repoPath)
	if err != nil {
		return "", err
	}
	result, err := repository.DB.Exec(`INSERT INTO images (file_path) VALUES (?)`, activePath)
	if err != nil {
		_ = repository.Close()
		return "", err
	}
	id, err := result.LastInsertId()
	if err != nil {
		_ = repository.Close()
		return "", err
	}
	if err := repository.Close(); err != nil {
		return "", err
	}
	if err := (&service.ImageService{}).TrashImage(repoPath, id); err != nil {
		return "", err
	}
	repository, err = store.Bootstrap(repoPath)
	if err != nil {
		return "", err
	}
	trashPath, err := repository.GetFilePath(id)
	if err == nil {
		_, err = repository.DB.Exec(`UPDATE images SET trashed_at = ? WHERE id = ?`, "2000-01-01T00:00:00.000Z", id)
	}
	closeErr := repository.Close()
	if err != nil {
		return "", err
	}
	if closeErr != nil {
		return "", closeErr
	}
	return trashPath, nil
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

package repoconfig

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const childActionEnv = "LOOM_REPOCONFIG_TEST_ACTION"

func TestConfigProcessHelper(t *testing.T) {
	action := os.Getenv(childActionEnv)
	if action == "" {
		return
	}
	switch action {
	case "touch":
		if err := os.WriteFile(os.Getenv("LOOM_REPOCONFIG_TEST_READY"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		waitForGateFile(t, os.Getenv("LOOM_REPOCONFIG_TEST_GATE"))
		if err := TouchRecent(os.Getenv("LOOM_REPOCONFIG_TEST_REPO")); err != nil {
			t.Fatal(err)
		}
	case "touch-now":
		if ready := os.Getenv("LOOM_REPOCONFIG_TEST_READY"); ready != "" {
			if err := os.WriteFile(ready, nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if err := TouchRecent(os.Getenv("LOOM_REPOCONFIG_TEST_REPO")); err != nil {
			t.Fatal(err)
		}
		if done := os.Getenv("LOOM_REPOCONFIG_TEST_DONE"); done != "" {
			if err := os.WriteFile(done, nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	case "hold-lock":
		unlock, err := acquireConfigLock()
		if err != nil {
			t.Fatal(err)
		}
		defer unlock()
		if err := os.WriteFile(os.Getenv("LOOM_REPOCONFIG_TEST_READY"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, os.Stdin)
	default:
		t.Fatalf("unknown child action %q", action)
	}
}

func TestTouchRecentSerializesConcurrentProcessesAndPreservesConfig(t *testing.T) {
	setConfigHome(t)
	configPath, err := path()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(configPath), 0o755); err != nil {
		t.Fatal(err)
	}
	initial := []byte(`{"language":"fr-CA","recent":[{"path":"kept-path","openedAt":"2026-12-04T00:00:00Z","futureRecent":{"tag":"keep"}}],"future":{"schema":2,"flags":[true,null]}}`)
	if err := os.WriteFile(configPath, initial, 0o600); err != nil {
		t.Fatal(err)
	}

	const writers = 6
	expectedPaths := make(map[string]struct{}, writers+1)
	expectedPaths["kept-path"] = struct{}{}
	gate := filepath.Join(t.TempDir(), "start-writes")
	children := make([]*exec.Cmd, 0, writers)
	readyFiles := make([]string, 0, writers)
	for i := 0; i < writers; i++ {
		ready := filepath.Join(t.TempDir(), fmt.Sprintf("ready-%d", i))
		repoPath := filepath.Join(t.TempDir(), fmt.Sprintf("Repo %d — 東京", i))
		expectedPaths[repoPath] = struct{}{}
		cmd := configChild(t, "touch", map[string]string{
			"LOOM_REPOCONFIG_TEST_READY": ready,
			"LOOM_REPOCONFIG_TEST_GATE":  gate,
			"LOOM_REPOCONFIG_TEST_REPO":  repoPath,
		})
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		children = append(children, cmd)
		readyFiles = append(readyFiles, ready)
	}
	for _, ready := range readyFiles {
		waitForGateFile(t, ready)
	}
	stopReader := make(chan struct{})
	readerExited := make(chan struct{})
	readErrors := make(chan error, 1)
	go func() {
		defer close(readerExited)
		for {
			select {
			case <-stopReader:
				return
			default:
			}
			if _, err := Load(); err != nil {
				select {
				case readErrors <- err:
				default:
				}
				return
			}
		}
	}()
	if err := os.WriteFile(gate, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, child := range children {
		if err := child.Wait(); err != nil {
			t.Fatalf("concurrent writer failed: %v", err)
		}
	}
	close(stopReader)
	<-readerExited
	select {
	case err := <-readErrors:
		t.Fatalf("atomic reader saw an invalid config during writes: %v", err)
	default:
	}

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Language != "fr-CA" {
		t.Fatalf("language = %q, want fr-CA", cfg.Language)
	}
	if len(cfg.Recent) != len(expectedPaths) {
		t.Fatalf("recent entries = %d, want %d: %#v", len(cfg.Recent), len(expectedPaths), cfg.Recent)
	}
	for _, recent := range cfg.Recent {
		if _, ok := expectedPaths[recent.Path]; !ok {
			t.Errorf("unexpected recent path %q", recent.Path)
		}
		delete(expectedPaths, recent.Path)
	}
	if len(expectedPaths) != 0 {
		t.Fatalf("missing recent paths: %#v", expectedPaths)
	}
	var unknown struct {
		Schema int   `json:"schema"`
		Flags  []any `json:"flags"`
	}
	if err := json.Unmarshal(cfg.extra["future"], &unknown); err != nil {
		t.Fatal(err)
	}
	if unknown.Schema != 2 || len(unknown.Flags) != 2 || unknown.Flags[0] != true || unknown.Flags[1] != nil {
		t.Fatalf("unknown config field was not preserved: %#v", unknown)
	}
	var recentUnknown struct {
		Tag string `json:"tag"`
	}
	if err := json.Unmarshal(cfg.Recent[len(cfg.Recent)-1].extra["futureRecent"], &recentUnknown); err != nil {
		t.Fatal(err)
	}
	if recentUnknown.Tag != "keep" {
		t.Fatalf("unknown field on untouched recent entry = %#v", recentUnknown)
	}
	info, err := os.Stat(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got&0o077 != 0 {
		t.Fatalf("new config permissions = %04o, want no group/world access", got)
	}
}

func TestTouchRecentPreservesUnknownFieldsOnTouchedRecentEntry(t *testing.T) {
	setConfigHome(t)
	configPath, err := path()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(configPath), 0o755); err != nil {
		t.Fatal(err)
	}
	initial := []byte(`{"language":"en","recent":[{"path":"target","openedAt":"2026-12-04T00:00:00Z","futureRecent":{"keep":true}}]}`)
	if err := os.WriteFile(configPath, initial, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := TouchRecent("target"); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Recent) != 1 || cfg.Recent[0].Path != "target" {
		t.Fatalf("recent = %#v", cfg.Recent)
	}
	var future map[string]bool
	if err := json.Unmarshal(cfg.Recent[0].extra["futureRecent"], &future); err != nil {
		t.Fatal(err)
	}
	if !future["keep"] {
		t.Fatalf("touched recent unknown fields were lost: %#v", future)
	}
}

func TestNewConfigUsesPrivatePermissions(t *testing.T) {
	setConfigHome(t)
	if err := Update(func(*Config) error { return nil }); err != nil {
		t.Fatal(err)
	}
	configPath, err := path()
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got&0o077 != 0 {
		t.Fatalf("new config permissions = %04o, want no group/world access", got)
	}
}

func TestConfigSymlinkIsRejectedWithoutChangingTarget(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("creating symlinks requires privileges not enabled in the Windows CI job")
	}
	setConfigHome(t)
	configPath, err := path()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(configPath), 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "external-config.json")
	original := []byte(`{"language":"fr","recent":[]}`)
	if err := os.WriteFile(target, original, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, configPath); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(); err == nil {
		t.Fatal("Load() accepted config symlink")
	}
	if err := TouchRecent("must-not-write"); err == nil {
		t.Fatal("TouchRecent() accepted config symlink")
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, original) {
		t.Fatalf("symlink target changed: %q", got)
	}
	info, err := os.Lstat(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("config symlink was replaced")
	}
}

func TestConfigLockIsReleasedWhenOwnerProcessDies(t *testing.T) {
	setConfigHome(t)
	ready := filepath.Join(t.TempDir(), "lock-held")
	holder := configChild(t, "hold-lock", map[string]string{"LOOM_REPOCONFIG_TEST_READY": ready})
	stdin, err := holder.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := holder.Start(); err != nil {
		t.Fatal(err)
	}
	waitForGateFile(t, ready)

	writerReady := filepath.Join(t.TempDir(), "writer-started")
	writerDone := filepath.Join(t.TempDir(), "writer-finished")
	writer := configChild(t, "touch-now", map[string]string{
		"LOOM_REPOCONFIG_TEST_READY": writerReady,
		"LOOM_REPOCONFIG_TEST_REPO":  filepath.Join(t.TempDir(), "after-crash"),
		"LOOM_REPOCONFIG_TEST_DONE":  writerDone,
	})
	if err := writer.Start(); err != nil {
		t.Fatal(err)
	}
	waitForGateFile(t, writerReady)
	blockedUntil := time.Now().Add(150 * time.Millisecond)
	for time.Now().Before(blockedUntil) {
		if _, err := os.Stat(writerDone); err == nil {
			_ = writer.Wait()
			t.Fatal("writer completed while another process held the config lock")
		} else if !os.IsNotExist(err) {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Millisecond)
	}

	if err := holder.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = stdin.Close()
	if err := holder.Wait(); err == nil {
		t.Fatal("lock-holder process exited without being killed")
	}
	waitForGateFile(t, writerDone)
	if err := writer.Wait(); err != nil {
		t.Fatalf("writer after lock-owner crash failed: %v", err)
	}
}

func TestCorruptConfigIsNotOverwritten(t *testing.T) {
	setConfigHome(t)
	configPath, err := path()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(configPath), 0o755); err != nil {
		t.Fatal(err)
	}
	corrupt := []byte(`{"language":`)
	if err := os.WriteFile(configPath, corrupt, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(); err == nil {
		t.Fatal("Load() accepted corrupt JSON")
	}
	mutated := false
	err = Update(func(*Config) error {
		mutated = true
		return nil
	})
	if err == nil || mutated {
		t.Fatalf("Update() error = %v, mutator called = %v; want decode failure before mutation", err, mutated)
	}
	got, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, corrupt) {
		t.Fatalf("corrupt config changed: %q", got)
	}
}

func TestUpdateCallbackErrorDoesNotPersist(t *testing.T) {
	setConfigHome(t)
	if err := Update(func(cfg *Config) error {
		cfg.Language = "de"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	wantErr := errors.New("abort update")
	if err := Update(func(cfg *Config) error {
		cfg.Language = "es"
		return wantErr
	}); !errors.Is(err, wantErr) {
		t.Fatalf("Update() error = %v, want %v", err, wantErr)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Language != "de" {
		t.Fatalf("language = %q after aborted update, want de", cfg.Language)
	}
}

func setConfigHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("APPDATA", home)
	return home
}

func configChild(t *testing.T, action string, values map[string]string) *exec.Cmd {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	cmd := configChildContext(ctx, action, values)
	t.Cleanup(func() {
		cancel()
		if cmd.Process != nil && cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	})
	return cmd
}

func configChildContext(ctx context.Context, action string, values map[string]string) *exec.Cmd {
	executable, err := os.Executable()
	if err != nil {
		panic(err)
	}
	cmd := exec.CommandContext(ctx, executable, "-test.run=^TestConfigProcessHelper$")
	cmd.Env = envWithout(os.Environ(), childActionEnv)
	cmd.Env = append(cmd.Env, childActionEnv+"="+action)
	for name, value := range values {
		cmd.Env = append(cmd.Env, name+"="+value)
	}
	return cmd
}

func envWithout(env []string, name string) []string {
	result := make([]string, 0, len(env))
	for _, entry := range env {
		if !strings.HasPrefix(entry, name+"=") {
			result = append(result, entry)
		}
	}
	return result
}

func waitForGateFile(t *testing.T, filename string) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(filename); err == nil {
			return
		} else if !os.IsNotExist(err) {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", filename)
}

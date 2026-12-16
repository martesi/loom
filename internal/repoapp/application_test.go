package repoapp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"loom/internal/repoconfig"
)

type pickerResult struct {
	path    string
	err     error
	title   string
	started chan struct{}
	release <-chan struct{}
}

func (p *pickerResult) PickDirectory(_ context.Context, title string) (string, error) {
	p.title = title
	if p.started != nil {
		close(p.started)
		<-p.release
	}
	return p.path, p.err
}

func isolateConfig(t *testing.T) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", root)
	t.Setenv("APPDATA", root)
	t.Setenv("HOME", root)
}

func TestOpenFolderUsesInjectedPickerAndPersistsRepository(t *testing.T) {
	isolateConfig(t)
	path := filepath.Join(t.TempDir(), "repo with spaces — 東京")
	picker := &pickerResult{path: path}
	app := New(picker)
	repo, err := app.OpenFolder()
	if err != nil {
		t.Fatal(err)
	}
	if repo == nil || repo.Path != path || repo.Name != filepath.Base(path) || repo.ImageCount != 0 {
		t.Fatalf("OpenFolder() = %#v", repo)
	}
	if picker.title != "Open Folder" {
		t.Fatalf("picker title = %q", picker.title)
	}
	recent, err := repoconfig.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(recent.Recent) != 1 || recent.Recent[0].Path != path {
		t.Fatalf("recent = %#v", recent.Recent)
	}
	listing, err := app.ListRecent()
	if err != nil {
		t.Fatal(err)
	}
	if len(listing) != 1 || listing[0].Path != path || listing[0].Name != filepath.Base(path) {
		t.Fatalf("ListRecent() = %#v", listing)
	}
}

func TestCreateRepoDialogCancellationDoesNotOpenOrPersist(t *testing.T) {
	isolateConfig(t)
	picker := &pickerResult{}
	repo, err := New(picker).CreateRepo()
	if err != nil || repo != nil {
		t.Fatalf("CreateRepo() = %#v, %v; want nil cancellation", repo, err)
	}
	if picker.title != "Create New Repo" {
		t.Fatalf("picker title = %q", picker.title)
	}
	cfg, err := repoconfig.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Recent) != 0 {
		t.Fatalf("cancel changed recents: %#v", cfg.Recent)
	}
}

func TestFolderPickerErrorIsReturnedWithoutChangingRecents(t *testing.T) {
	isolateConfig(t)
	wantErr := errors.New("picker failure")
	picker := &pickerResult{err: wantErr}
	if _, err := New(picker).OpenFolder(); !errors.Is(err, wantErr) {
		t.Fatalf("OpenFolder() error = %v, want %v", err, wantErr)
	}
	cfg, err := repoconfig.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Recent) != 0 {
		t.Fatalf("picker error changed recents: %#v", cfg.Recent)
	}
}

func TestCanceledPickerCannotOpenRepositoryAfterDialogReturns(t *testing.T) {
	isolateConfig(t)
	path := filepath.Join(t.TempDir(), "selected-after-cancel")
	started, release := make(chan struct{}), make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() {
		_, err := New(&pickerResult{path: path, started: started, release: release}).OpenFolderContext(ctx)
		result <- err
	}()
	<-started
	cancel()
	close(release)
	if err := <-result; !errors.Is(err, context.Canceled) {
		t.Fatalf("OpenFolderContext() error = %v, want context canceled", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("canceled dialog bootstrapped repository path: stat err=%v", err)
	}
	cfg, err := repoconfig.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Recent) != 0 {
		t.Fatalf("canceled dialog changed recent list: %#v", cfg.Recent)
	}
}

func TestCanceledCreatePickerCannotOpenRepositoryAfterDialogReturns(t *testing.T) {
	isolateConfig(t)
	path := filepath.Join(t.TempDir(), "created-after-cancel")
	started, release := make(chan struct{}), make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() {
		_, err := New(&pickerResult{path: path, started: started, release: release}).CreateRepoContext(ctx)
		result <- err
	}()
	<-started
	cancel()
	close(release)
	if err := <-result; !errors.Is(err, context.Canceled) {
		t.Fatalf("CreateRepoContext() error = %v, want context canceled", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("canceled create dialog bootstrapped repository path: %v", err)
	}
	cfg, err := repoconfig.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Recent) != 0 {
		t.Fatalf("canceled create dialog changed recent list: %#v", cfg.Recent)
	}
}

func TestPreCanceledOpenContextDoesNotBootstrapOrPersistRepository(t *testing.T) {
	isolateConfig(t)
	path := filepath.Join(t.TempDir(), "pre-canceled-open")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := New(nil).OpenContext(ctx, path); !errors.Is(err, context.Canceled) {
		t.Fatalf("OpenContext() error = %v, want context canceled", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("pre-canceled open created repository path: %v", err)
	}
	cfg, err := repoconfig.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Recent) != 0 {
		t.Fatalf("pre-canceled open changed recent list: %#v", cfg.Recent)
	}
}

func TestOpenFailureDoesNotPersistAndRecentListSkipsMissingRepo(t *testing.T) {
	isolateConfig(t)
	badPath := filepath.Join(t.TempDir(), "not a directory")
	if err := os.WriteFile(badPath, []byte("file"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := New(nil).Open(badPath); err == nil {
		t.Fatal("Open() accepted a file as repository")
	}
	cfg, err := repoconfig.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Recent) != 0 {
		t.Fatalf("failed open changed recents: %#v", cfg.Recent)
	}

	valid := filepath.Join(t.TempDir(), "recent")
	repo, err := New(nil).Open(valid)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(repo.Path); err != nil {
		t.Fatal(err)
	}
	listing, err := New(nil).ListRecent()
	if err != nil {
		t.Fatal(err)
	}
	if len(listing) != 0 {
		t.Fatalf("missing repository remained in recents: %#v", listing)
	}
}

func TestListRecentKeepsAccessibleReposWhenOneRecentRepoIsUnreadable(t *testing.T) {
	isolateConfig(t)
	validPath := filepath.Join(t.TempDir(), "valid")
	if _, err := New(nil).Open(validPath); err != nil {
		t.Fatal(err)
	}
	brokenPath := filepath.Join(t.TempDir(), "broken")
	if err := os.MkdirAll(filepath.Join(brokenPath, ".loom"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(brokenPath, ".loom", "db.sqlite"), []byte("not a sqlite database"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := repoconfig.Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.TouchRecent(brokenPath); err != nil {
		t.Fatal(err)
	}

	listing, err := New(nil).ListRecent()
	if err == nil {
		t.Fatal("ListRecent() did not report the unreadable recent repo")
	}
	if len(listing) != 1 || listing[0].Path != validPath {
		t.Fatalf("ListRecent() = %#v, %v; want accessible repo alongside a partial error", listing, err)
	}
}

func TestListRecentReportsMetadataInspectionErrorAndKeepsHealthyRepo(t *testing.T) {
	isolateConfig(t)
	validPath := filepath.Join(t.TempDir(), "healthy")
	if _, err := New(nil).Open(validPath); err != nil {
		t.Fatal(err)
	}
	brokenPath := filepath.Join(t.TempDir(), "metadata-loop")
	if err := os.MkdirAll(brokenPath, 0o755); err != nil {
		t.Fatal(err)
	}
	metadataPath := filepath.Join(brokenPath, ".loom")
	if err := os.Symlink(metadataPath, metadataPath); err != nil {
		t.Fatal(err)
	}
	cfg, err := repoconfig.Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.TouchRecent(brokenPath); err != nil {
		t.Fatal(err)
	}

	listing, err := New(nil).ListRecent()
	if err == nil || !strings.Contains(err.Error(), "repository metadata") {
		t.Fatalf("ListRecent() error = %v, want metadata inspection warning", err)
	}
	if len(listing) != 1 || listing[0].Path != validPath {
		t.Fatalf("ListRecent() = %#v, %v; want healthy repository with partial warning", listing, err)
	}
}

func TestRelativeTimeRecentBoundary(t *testing.T) {
	if got := relativeTime(time.Now()); got != "Opened just now" {
		t.Fatalf("relativeTime(now) = %q", got)
	}
}

func TestConcurrentRepositoryOpensRetainEveryRecent(t *testing.T) {
	isolateConfig(t)
	root := t.TempDir()
	const count = 8
	results := make(chan error, count)
	for index := range count {
		path := filepath.Join(root, fmt.Sprintf("repo-%d", index))
		go func() {
			_, err := New(nil).Open(path)
			results <- err
		}()
	}
	for range count {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
	config, err := repoconfig.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(config.Recent) != count {
		t.Fatalf("recent repositories = %d; want %d", len(config.Recent), count)
	}
}

func TestOpenAndCreateReturnRepositoryWithBrokenRecentConfig(t *testing.T) {
	for _, action := range []string{"path", "picker", "create"} {
		t.Run(action, func(t *testing.T) {
			isolateConfig(t)
			cfgDir, err := os.UserConfigDir()
			if err != nil {
				t.Fatal(err)
			}
			config := filepath.Join(cfgDir, "Loom", "config.json")
			if err := os.MkdirAll(filepath.Dir(config), 0o700); err != nil {
				t.Fatal(err)
			}
			original := "{unterminated config"
			if err := os.WriteFile(config, []byte(original), 0o600); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), action)
			app := New(&pickerResult{path: path})
			var repo *Repository
			switch action {
			case "path":
				repo, err = app.Open(path)
			case "picker":
				repo, err = app.OpenFolder()
			case "create":
				repo, err = app.CreateRepo()
			}
			if repo == nil || repo.Name != action || err == nil {
				t.Fatalf("want open repository with a Recent warning, got %+v, %v", repo, err)
			}
			if content, err := os.ReadFile(config); err != nil || string(content) != original {
				t.Fatalf("corrupt configuration changed: %q, %v", content, err)
			}
			if recent, err := app.ListRecent(); recent != nil || err == nil {
				t.Fatalf("Recent itself should still report invalid configuration: %v, %v", recent, err)
			}
		})
	}
}

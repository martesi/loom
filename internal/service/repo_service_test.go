package service

import (
	"os"
	"path/filepath"
	"testing"

	"loom/internal/repoconfig"
)

func isolateRepoConfig(t *testing.T) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
}

func TestOpenRecentBootstrapsAndTouches(t *testing.T) {
	isolateRepoConfig(t)
	path := filepath.Join(t.TempDir(), "repo")
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := (&RepoService{}).OpenRecent(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "repo" || got.OpenedElsewhere {
		t.Fatalf("OpenRecent() = %#v", got)
	}
	cfg, err := repoconfig.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Recent) != 1 || cfg.Recent[0].Path != path {
		t.Fatalf("recent = %#v", cfg.Recent)
	}
}

func TestListRecentReposSkipsMissingEntriesWithoutWindowTracking(t *testing.T) {
	isolateRepoConfig(t)
	root := t.TempDir()
	openPath, closedPath, missingPath := filepath.Join(root, "open"), filepath.Join(root, "closed"), filepath.Join(root, "missing")
	for _, path := range []string{openPath, closedPath} {
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := (&RepoService{}).OpenRecent(path); err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := repoconfig.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Recent = []repoconfig.RecentRepo{{Path: openPath}, {Path: closedPath}, {Path: missingPath}}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	got, err := (&RepoService{}).ListRecentRepos()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Path != openPath || got[0].IsOpen || got[1].Path != closedPath || got[1].IsOpen {
		t.Fatalf("ListRecentRepos() = %#v", got)
	}
}

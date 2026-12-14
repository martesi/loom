package service

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"loom/internal/repoconfig"
	"loom/internal/store"
)

type RepoService struct{}

type RepoInfo struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Path       string `json:"path"`
	ImageCount int    `json:"imageCount"`
	OpenedAt   string `json:"openedAt"`

	// Legacy browser response fields. Server mode tracks no native windows.
	IsOpen          bool `json:"isOpen"`
	OpenedElsewhere bool `json:"openedElsewhere"`
}

// ListRecentRepos returns the global recent-repos list, most recently
// opened first. Entries that no longer exist on disk are silently dropped.
func (s *RepoService) ListRecentRepos() ([]RepoInfo, error) {
	// Headless server mode has no native window registry entries. IsOpen is
	// deliberately false there; browser tabs are outside this contract.
	cfg, err := repoconfig.Load()
	if err != nil {
		return nil, err
	}

	infos := make([]RepoInfo, 0, len(cfg.Recent))
	for _, r := range cfg.Recent {
		if !store.IsRepo(r.Path) {
			continue
		}
		repo, err := store.Bootstrap(r.Path)
		if err != nil {
			continue
		}
		count, _ := repo.ImageCount()
		repo.Close()

		infos = append(infos, RepoInfo{
			ID:         r.Path,
			Name:       repo.Name(),
			Path:       r.Path,
			ImageCount: count,
			OpenedAt:   relativeTime(r.OpenedAt),
		})
	}
	return infos, nil
}

// OpenRecent opens a repository for a browser tab. MyGo owns desktop windows.
func (s *RepoService) OpenRecent(path string) (*RepoInfo, error) {
	return bootstrapAndTouch(path)
}

func bootstrapAndTouch(path string) (*RepoInfo, error) {
	repo, err := store.Bootstrap(path)
	if err != nil {
		return nil, fmt.Errorf("open repo at %s: %w", path, err)
	}
	defer repo.Close()

	count, err := repo.ImageCount()
	if err != nil {
		return nil, err
	}

	cfg, err := repoconfig.Load()
	if err != nil {
		return nil, err
	}
	if err := cfg.TouchRecent(path); err != nil {
		return nil, err
	}

	return &RepoInfo{
		ID:         path,
		Name:       repo.Name(),
		Path:       path,
		ImageCount: count,
		OpenedAt:   "Opened just now",
	}, nil
}

// FSDirEntry describes one subdirectory returned by BrowseDirectory.
type FSDirEntry struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	IsRepo bool   `json:"isRepo"` // already has a .loom/ — "open" rather than "create"
}

// FSDirListing is the response to BrowseDirectory: the resolved directory
// itself plus its browsable children.
type FSDirListing struct {
	Path    string       `json:"path"`
	Parent  string       `json:"parent"` // "" if path has no browsable parent
	IsRepo  bool         `json:"isRepo"`
	Entries []FSDirEntry `json:"entries"`
}

// BrowseDirectory lists the subdirectories of path, for the folder-tree
// repo picker that server mode uses in place of the native folder dialog
// in the browser. An empty path resolves to the user's home directory. Dot-directories
// are included in the response; the picker hides them by default behind its
// "Show hidden" toggle. Each entry
// reports whether it's already a Loom repo so the picker can distinguish
// "open" from "create" without a round trip; the actual open/create still
// goes through OpenRecent, which already bootstraps .loom/ if it's missing.
//
// If LOOM_BROWSE_ROOT is set, browsing is confined to that directory and
// its descendants — worth setting on any deployment where you don't want
// remote clients to browse anything the server process can read.
func (s *RepoService) BrowseDirectory(path string) (*FSDirListing, error) {
	resolved := path
	if resolved == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("resolve home directory: %w", err)
		}
		resolved = home
	}

	resolved, err := filepath.Abs(resolved)
	if err != nil {
		return nil, fmt.Errorf("resolve path: %w", err)
	}

	var root string
	if raw := os.Getenv("LOOM_BROWSE_ROOT"); raw != "" {
		root, err = filepath.Abs(raw)
		if err != nil {
			return nil, fmt.Errorf("resolve LOOM_BROWSE_ROOT: %w", err)
		}
		if resolved != root && !strings.HasPrefix(resolved, root+string(filepath.Separator)) {
			resolved = root
		}
	}

	items, err := os.ReadDir(resolved)
	if err != nil {
		return nil, fmt.Errorf("browse %s: %w", resolved, err)
	}

	entries := make([]FSDirEntry, 0, len(items))
	for _, item := range items {
		if !item.IsDir() {
			continue
		}
		entryPath := filepath.Join(resolved, item.Name())
		entries = append(entries, FSDirEntry{
			Name:   item.Name(),
			Path:   entryPath,
			IsRepo: store.IsRepo(entryPath),
		})
	}
	sort.Slice(entries, func(i, j int) bool {
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})

	parent := filepath.Dir(resolved)
	if parent == resolved || (root != "" && resolved == root) {
		parent = ""
	}

	return &FSDirListing{
		Path:    resolved,
		Parent:  parent,
		IsRepo:  store.IsRepo(resolved),
		Entries: entries,
	}, nil
}

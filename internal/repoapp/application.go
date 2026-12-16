// Package repoapp coordinates repository selection and workspace bootstrap
// without depending on a window system or a specific UI framework.
package repoapp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"loom/internal/repoconfig"
	"loom/internal/store"
)

// DirectoryPicker is supplied by the active UI host. An empty path means the
// user canceled the dialog. A host dialog may not support interruption; callers
// still check ctx after it returns before opening the selected repository.
type DirectoryPicker interface {
	PickDirectory(context.Context, string) (string, error)
}

type Repository struct {
	ID         string
	Name       string
	Path       string
	ImageCount int
	OpenedAt   string
}

type Application struct {
	picker DirectoryPicker
}

// Native repository windows can open concurrently. Serialize the shared
// recent-list read-modify-write without locking unrelated workspace loads.
var recentConfigMu sync.Mutex

func New(picker DirectoryPicker) *Application {
	return &Application{picker: picker}
}

// ListRecent returns existing Loom repositories in saved recent order.
// A non-nil list can have a warning for skipped entries. A configuration
// load failure returns a nil list.
func (a *Application) ListRecent() ([]Repository, error) {
	return a.listRecent(Repository{})
}

// ListRecentForMenu reuses the active window's snapshot. Opening File must
// not bootstrap or count images in the active catalog alongside other work.
func (a *Application) ListRecentForMenu(current Repository) ([]Repository, error) {
	return a.listRecent(current)
}

func (a *Application) listRecent(current Repository) ([]Repository, error) {
	recentConfigMu.Lock()
	cfg, err := repoconfig.Load()
	recentConfigMu.Unlock()
	if err != nil {
		return nil, err
	}
	repos := make([]Repository, 0, len(cfg.Recent))
	var failures []error
	for _, recent := range cfg.Recent {
		if current.Path != "" && recent.Path == current.Path {
			current.OpenedAt = relativeTime(recent.OpenedAt)
			repos = append(repos, current)
			continue
		}
		isRepo, err := inspectRecentRepo(recent.Path)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		if !isRepo {
			continue
		}
		repo, err := store.Bootstrap(recent.Path)
		if err != nil {
			failures = append(failures, fmt.Errorf("load recent repo at %s: %w", recent.Path, err))
			continue
		}
		count, err := repo.ImageCount()
		if err != nil {
			_ = repo.Close()
			failures = append(failures, fmt.Errorf("count images in recent repo at %s: %w", recent.Path, err))
			continue
		}
		name, path := repo.Name(), repo.Path
		if err := repo.Close(); err != nil {
			failures = append(failures, fmt.Errorf("close recent repo at %s: %w", recent.Path, err))
			continue
		}
		repos = append(repos, Repository{
			ID:         path,
			Name:       name,
			Path:       path,
			ImageCount: count,
			OpenedAt:   relativeTime(recent.OpenedAt),
		})
	}
	return repos, errors.Join(failures...)
}

// inspectRecentRepo distinguishes a missing path or missing Loom metadata from
// an inspection failure. The former is a stale/offline recent entry; the latter
// must be surfaced so a temporarily inaccessible repository is not silently
// dropped from the landing page.
func inspectRecentRepo(path string) (bool, error) {
	root, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, fmt.Errorf("inspect recent repository at %s: %w", path, err)
	}
	if !root.IsDir() {
		return false, nil
	}

	metadataPath := filepath.Join(path, ".loom")
	metadata, err := os.Stat(metadataPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, fmt.Errorf("inspect recent repository metadata at %s: %w", metadataPath, err)
	}
	if !metadata.IsDir() {
		return false, fmt.Errorf("inspect recent repository metadata at %s: not a directory", metadataPath)
	}
	return true, nil
}

// Open bootstraps path and records the canonical repository path as recent.
func (a *Application) Open(path string) (*Repository, error) {
	return a.OpenContext(context.Background(), path)
}

// OpenContext bootstraps path and records it as recent while honoring
// cancellation at the boundaries of the existing non-context operations. A
// non-nil repository with an error means only its recent entry was not saved.
func (a *Application) OpenContext(ctx context.Context, path string) (*Repository, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	repo, err := store.Bootstrap(path)
	if err != nil {
		return nil, fmt.Errorf("open repo at %s: %w", path, err)
	}
	defer repo.Close()
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	count, err := repo.ImageCountContext(ctx)
	if err != nil {
		return nil, fmt.Errorf("count images in repo at %s: %w", repo.Path, err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	recentErr := touchRecent(ctx, repo.Path)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &Repository{
		ID: repo.Path, Name: repo.Name(), Path: repo.Path,
		ImageCount: count, OpenedAt: "Opened just now",
	}, recentErr
}

func touchRecent(ctx context.Context, path string) error {
	recentConfigMu.Lock()
	defer recentConfigMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	cfg, err := repoconfig.Load()
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return cfg.TouchRecent(path)
}

func (a *Application) OpenFolder() (*Repository, error) {
	return a.OpenFolderContext(context.Background())
}

func (a *Application) CreateRepo() (*Repository, error) {
	return a.CreateRepoContext(context.Background())
}

func (a *Application) OpenFolderContext(ctx context.Context) (*Repository, error) {
	return a.pickAndOpen(ctx, "Open Folder")
}

func (a *Application) CreateRepoContext(ctx context.Context) (*Repository, error) {
	return a.pickAndOpen(ctx, "Create New Repo")
}

func (a *Application) pickAndOpen(ctx context.Context, title string) (*Repository, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if a.picker == nil {
		return nil, fmt.Errorf("directory picker is not available")
	}
	path, err := a.picker.PickDirectory(ctx, title)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if path == "" {
		return nil, nil
	}
	return a.OpenContext(ctx, path)
}

func relativeTime(openedAt time.Time) string {
	d := time.Since(openedAt)
	switch {
	case d < time.Minute:
		return "Opened just now"
	case d < time.Hour:
		minutes := int(d / time.Minute)
		return fmt.Sprintf("Opened %d minute%s ago", minutes, plural(minutes))
	case d < 24*time.Hour:
		hours := int(d / time.Hour)
		return fmt.Sprintf("Opened %d hour%s ago", hours, plural(hours))
	case d < 48*time.Hour:
		return "Opened yesterday"
	case d < 7*24*time.Hour:
		days := int(d / (24 * time.Hour))
		return fmt.Sprintf("Opened %d days ago", days)
	default:
		return "Opened " + openedAt.Format("Jan 2, 2006")
	}
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

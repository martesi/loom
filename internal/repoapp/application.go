// Package repoapp coordinates repository selection and workspace bootstrap
// without depending on a window system or a specific UI framework.
package repoapp

import (
	"context"
	"errors"
	"fmt"
	"os"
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

func New(picker DirectoryPicker) *Application {
	return &Application{picker: picker}
}

// ListRecent returns existing Loom repositories in saved recent order.
func (a *Application) ListRecent() ([]Repository, error) {
	cfg, err := repoconfig.Load()
	if err != nil {
		return nil, err
	}
	repos := make([]Repository, 0, len(cfg.Recent))
	var failures []error
	for _, recent := range cfg.Recent {
		if _, err := os.Stat(recent.Path); err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				failures = append(failures, fmt.Errorf("inspect recent repo at %s: %w", recent.Path, err))
			}
			continue
		}
		if !store.IsRepo(recent.Path) {
			failures = append(failures, fmt.Errorf("recent path %s exists but is not a Loom repository", recent.Path))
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

// Open bootstraps path and records the canonical repository path as recent.
func (a *Application) Open(path string) (*Repository, error) {
	repo, err := store.Bootstrap(path)
	if err != nil {
		return nil, fmt.Errorf("open repo at %s: %w", path, err)
	}
	defer repo.Close()

	count, err := repo.ImageCount()
	if err != nil {
		return nil, fmt.Errorf("count images in repo at %s: %w", repo.Path, err)
	}
	cfg, err := repoconfig.Load()
	if err != nil {
		return nil, err
	}
	if err := cfg.TouchRecent(repo.Path); err != nil {
		return nil, err
	}
	return &Repository{
		ID: repo.Path, Name: repo.Name(), Path: repo.Path,
		ImageCount: count, OpenedAt: "Opened just now",
	}, nil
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
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err != nil || path == "" {
		return nil, err
	}
	return a.Open(path)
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

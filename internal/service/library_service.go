package service

import (
	"context"
	"os"
	"path/filepath"

	"loom/internal/store"
)

// LibraryService backs the Assets list over the same image rows as the canvas.
type LibraryService struct{}

type LibraryRow struct {
	ID          int64             `json:"id"`
	FileName    string            `json:"fileName"`
	FilePath    string            `json:"filePath"`
	ThumbURL    string            `json:"thumbUrl"`
	Width       int               `json:"width"`
	Height      int               `json:"height"`
	PromptText  string            `json:"promptText"`
	Tags        []string          `json:"tags"`
	Placed      bool              `json:"placed"`
	Paired      bool              `json:"paired"`
	CreatedAt   string            `json:"createdAt"`
	Archived    bool              `json:"archived"`
	Trashed     bool              `json:"trashed"`
	Missing     bool              `json:"missing"`
	GroupID     int64             `json:"groupId"`
	PurgeTarget *TrashPurgeTarget `json:"-"`

	SourceFingerprint string `json:"-"`
	SourceRevision    int64  `json:"-"`
	TrashedAt         string `json:"-"`
}

type LibraryQuery struct {
	Search                   string `json:"search"`
	Placement                string `json:"placement"`
	Status                   string `json:"status"` // "" / "active" / "archived" / "trashed" / "all"
	TagID                    int64  `json:"tagId"`
	IncludeTrashPurgeTargets bool   `json:"-"`
}

// ListImages queries repository assets by prompt text, filename, tag, placement, and status.
func (s *LibraryService) ListImages(repoPath string, query LibraryQuery) ([]LibraryRow, error) {
	return ListImagesContext(context.Background(), repoPath, query)
}

// ListImagesContext is the package-level context-aware Assets query. The
// Wails-bound method above remains a Background-context compatibility wrapper.
func ListImagesContext(ctx context.Context, repoPath string, query LibraryQuery) ([]LibraryRow, error) {
	return listImagesContext(ctx, repoPath, query, nil)
}

// ListImagesContextWithAfterStat is a per-call test seam. It observes the
// result of the real os.Stat call before cancellation is checked again.
func ListImagesContextWithAfterStat(
	ctx context.Context,
	repoPath string,
	query LibraryQuery,
	afterStat func(context.Context, string, os.FileInfo, error),
) ([]LibraryRow, error) {
	return listImagesContext(ctx, repoPath, query, afterStat)
}

func listImagesContext(
	ctx context.Context,
	repoPath string,
	query LibraryQuery,
	afterStat func(context.Context, string, os.FileInfo, error),
) ([]LibraryRow, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	repo, err := store.Bootstrap(repoPath)
	if err != nil {
		return nil, err
	}
	defer repo.Close()
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	return listLibraryRows(ctx, repoPath, repo, query, afterStat)
}

// ReadLibraryImagesContext lists existing rows without bootstrapping the catalog.
func ReadLibraryImagesContext(ctx context.Context, repoPath string, query LibraryQuery) ([]LibraryRow, error) {
	repo, err := store.OpenReadOnly(ctx, repoPath)
	if err != nil {
		return nil, err
	}
	defer repo.Close()
	return listLibraryRows(ctx, repoPath, repo, query, nil)
}

func listLibraryRows(
	ctx context.Context, repoPath string, repo *store.Repo, query LibraryQuery,
	afterStat func(context.Context, string, os.FileInfo, error),
) ([]LibraryRow, error) {
	storeQuery := store.LibraryQuery{
		Search: query.Search, Placement: query.Placement, Status: query.Status, TagID: query.TagID,
	}
	var images []store.Image
	var purgeTokens map[int64]string
	var err error
	if query.Status == "trashed" && query.IncludeTrashPurgeTargets {
		images, purgeTokens, err = repo.ListTrashImagesWithPurgeTokensContext(ctx, storeQuery)
	} else {
		images, err = repo.ListImagesFilteredContext(ctx, storeQuery)
	}
	if err != nil {
		return nil, err
	}

	return libraryRowsForImages(ctx, repoPath, repo, images, purgeTokens, func(path string) error {
		info, err := os.Stat(path)
		if afterStat != nil {
			afterStat(ctx, path, info, err)
		}
		return err
	})
}

func libraryRowsForImages(ctx context.Context, repoPath string, repo *store.Repo, images []store.Image,
	purgeTokens map[int64]string, stat func(string) error,
) ([]LibraryRow, error) {
	ids := make([]int64, len(images))
	for i, img := range images {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		ids[i] = img.ID
	}
	tagsByImage, err := repo.TagsForImagesContext(ctx, ids)
	if err != nil {
		return nil, err
	}

	relationships, err := repo.ListStoredRelationshipsContext(ctx)
	if err != nil {
		return nil, err
	}
	paired := make(map[int64]bool, len(relationships)*2)
	for _, relationship := range relationships {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		paired[relationship.SourceImageID] = true
		paired[relationship.DerivedImageID] = true
	}

	rows := make([]LibraryRow, len(images))
	for i, img := range images {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		tagNames := make([]string, 0, len(tagsByImage[img.ID]))
		for _, t := range tagsByImage[img.ID] {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			tagNames = append(tagNames, t.Name)
		}

		if err := ctx.Err(); err != nil {
			return nil, err
		}
		statErr := stat(img.FilePath)
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		rows[i] = LibraryRow{
			ID:         img.ID,
			FileName:   filepath.Base(img.FilePath),
			FilePath:   img.FilePath,
			ThumbURL:   thumbURL(repoPath, img.ID, img.FilePath),
			Width:      img.Width,
			Height:     img.Height,
			PromptText: img.PromptText,
			Tags:       tagNames,
			Placed:     img.HasCanvasPos,
			Paired:     paired[img.ID],
			CreatedAt:  img.CreatedAt,
			Archived:   img.Archived,
			Trashed:    img.Trashed,
			Missing:    statErr != nil,
			GroupID:    img.GroupID,

			SourceFingerprint: img.SourceFingerprint,
			SourceRevision:    img.SourceRevision,
			TrashedAt:         img.TrashedAt,
		}
		if token, eligible := purgeTokens[img.ID]; eligible {
			rows[i].PurgeTarget, _ = observeTrashPurgeTarget(repo.Path, img.ID, img.FilePath, token)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return rows, nil
}

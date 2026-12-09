package service

import (
	"cmp"
	"context"
	"os"
	"slices"

	"loom/internal/store"
)

type AssetFolderListing struct {
	RelPath string
	Dirs    []string
	Rows    []LibraryRow
	Deck    []int64
}

// DiscoverAssetFolder registers direct media children and returns only their
// library details. Rows retain the Library's newest-first order; deck IDs
// retain the folder's filename order.
func DiscoverAssetFolder(ctx context.Context, repoPath, relPath string) (AssetFolderListing, error) {
	return discoverAssetFolder(ctx, repoPath, relPath, func(path string) error {
		_, err := os.Stat(path)
		return err
	})
}

func discoverAssetFolder(ctx context.Context, repoPath, relPath string, stat func(string) error) (AssetFolderListing, error) {
	repo, unlock, err := openOperationRepoContext(ctx, repoPath)
	if err != nil {
		return AssetFolderListing{}, err
	}
	defer unlock()
	defer repo.Close()

	listing, err := repo.ListDirectoryContext(ctx, relPath)
	if err != nil {
		return AssetFolderListing{}, err
	}
	images := slices.DeleteFunc(listing.Files, func(img store.Image) bool {
		return img.Trashed || img.ImportUndone
	})
	rows, err := libraryRowsForImages(ctx, repoPath, repo, images, nil, stat)
	if err != nil {
		return AssetFolderListing{}, err
	}
	deck := make([]int64, len(rows))
	for i, row := range rows {
		deck[i] = row.ID
	}
	slices.SortFunc(rows, func(a, b LibraryRow) int {
		if date := cmp.Compare(b.CreatedAt, a.CreatedAt); date != 0 {
			return date
		}
		return cmp.Compare(b.ID, a.ID)
	})
	if err := ctx.Err(); err != nil {
		return AssetFolderListing{}, err
	}
	return AssetFolderListing{RelPath: listing.RelPath, Dirs: listing.Dirs, Rows: rows, Deck: deck}, nil
}

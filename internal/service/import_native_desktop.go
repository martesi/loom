//go:build !server

package service

import (
	"loom/internal/nativeclipboard"
	"loom/internal/store"
	"path/filepath"
)

func (s *ImageService) PasteNativeFiles(repoPath string, place bool, x, y float64) ([]int64, error) {
	paths, move, err := nativeclipboard.ReadIntent()
	if err != nil {
		return nil, err
	}
	var selected []string
	for _, path := range paths {
		if store.IsMediaFile(filepath.Base(path)) {
			selected = append(selected, path)
		}
	}
	mode := importCopy
	if move {
		mode = importMove
	}
	return importNativePaths(repoPath, selected, mode, place, x, y)
}

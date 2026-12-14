//go:build server

package service

import "errors"

// Retain the browser binding signatures without linking a desktop window manager.
// The web UI uses BrowseDirectory and OpenRecent instead of native dialogs.
func (s *RepoService) OpenFolder() (*RepoInfo, error) {
	return nil, errors.New("native folder picker is unavailable in browser mode")
}

func (s *RepoService) CreateRepo() (*RepoInfo, error) {
	return s.OpenFolder()
}

func (s *RepoService) SwitchTo(path string) (*RepoInfo, error) {
	if _, err := bootstrapAndTouch(path); err != nil {
		return nil, err
	}
	return &RepoInfo{ID: path, Path: path, OpenedElsewhere: true}, nil
}

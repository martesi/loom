package nativeui

import (
	"context"

	"loom/internal/repoapp"
)

func (d *Desktop) loadWorkspaceForNavigation(ctx context.Context, repository repoapp.Repository) (*WorkspaceData, error) {
	if d.workspaceLoader != nil {
		return d.workspaceLoader(ctx, repository)
	}
	return LoadWorkspaceContext(ctx, repository)
}

func (d *Desktop) openRepository(path string) {
	d.runOnUI(func() { d.openRepositoryOnUI(path) })
}

func (d *Desktop) openRepositoryOnUI(path string) {
	d.openRepositoryWithTransitionOnUI(path, navigationReplace)
}

func (d *Desktop) openRepositoryForSwitch(path string) {
	d.runOnUI(func() { d.openRepositoryForSwitchOnUI(path) })
}

func (d *Desktop) openRepositoryForSwitchOnUI(path string) {
	d.openRepositoryWithTransitionOnUI(path, navigationSwitch)
}

func (d *Desktop) openRepositoryWithTransition(path string, kind navigationKind) {
	d.runOnUI(func() { d.openRepositoryWithTransitionOnUI(path, kind) })
}

func (d *Desktop) openRepositoryWithTransitionOnUI(path string, kind navigationKind) {
	transition := navigationTransition{kind: kind}
	d.startNavigationOnUI(func(ctx context.Context) (*WorkspaceData, []repoapp.Repository, error) {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		if claim := d.claimRepositoryWindow; claim != nil {
			if proceed, err := claim(ctx, path); err != nil || !proceed {
				return nil, nil, err
			}
		}
		repository, err := d.repositories.OpenContext(ctx, path)
		if err != nil {
			return nil, nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		workspace, err := d.loadWorkspaceForNavigation(ctx, *repository)
		if err != nil {
			return nil, nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		recent, err := d.repositories.ListRecent()
		if err == nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return nil, nil, ctxErr
			}
		}
		return workspace, recent, err
	}, transition)
}

func (d *Desktop) openFolder() {
	d.runOnUI(d.openFolderOnUI)
}

func (d *Desktop) openFolderOnUI() {
	d.startLoadOnUI(func(ctx context.Context) (*WorkspaceData, []repoapp.Repository, error) {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		repository, err := d.repositories.OpenFolderContext(ctx)
		if err != nil || repository == nil {
			return nil, nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		workspace, err := d.loadWorkspaceForNavigation(ctx, *repository)
		if err != nil {
			return nil, nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		recent, err := d.repositories.ListRecent()
		if err == nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return nil, nil, ctxErr
			}
		}
		return workspace, recent, err
	})
}

func (d *Desktop) createRepo() {
	d.runOnUI(d.createRepoOnUI)
}

func (d *Desktop) createRepoOnUI() {
	d.startLoadOnUI(func(ctx context.Context) (*WorkspaceData, []repoapp.Repository, error) {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		repository, err := d.repositories.CreateRepoContext(ctx)
		if err != nil || repository == nil {
			return nil, nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		workspace, err := d.loadWorkspaceForNavigation(ctx, *repository)
		if err != nil {
			return nil, nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		recent, err := d.repositories.ListRecent()
		if err == nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return nil, nil, ctxErr
			}
		}
		return workspace, recent, err
	})
}

// Refresh the header's recent choices without navigating or blocking its frame.
func (d *Desktop) refreshRepoSwitcherOnUI() {
	if !d.repoSwitcherOpen || d.closed || d.loading || d.workspace == nil || d.dispatcher == nil {
		return
	}
	done := d.trackNoOwnerWork()
	if done == nil {
		return
	}
	d.repoSwitcherRefresh++
	current := d.workspace.Repository
	request, generation, dispatcher := d.repoSwitcherRefresh, d.generation, d.dispatcher
	go func() {
		defer done()
		recent, err := d.repositories.ListRecentForMenu(current)
		dispatcher.Dispatch(func() {
			d.runOnUI(func() {
				if d.closed || d.generation != generation || d.repoSwitcherRefresh != request {
					return
				}
				if recent != nil {
					d.recent = recent
				}
				d.setRecentWarning(err)
				d.deferUIEffect(dispatcher.Invalidate)
			})
		})
	}()
}

// Open and Create use the same directory selection as the launcher, but leave
// the source window mounted and let the host route the selected directory.
func (d *Desktop) pickWorkspaceRepository(title string) {
	d.runOnUI(func() {
		if d.repositoryPickerPending || d.workspacePicker == nil || d.workspace == nil || d.loading || d.closed || d.dispatcher == nil {
			return
		}
		picker, session := d.workspacePicker, d.repositorySessionID
		d.repositoryPickerPending = true
		d.deferUIEffect(func() {
			path, err := picker.PickDirectory(context.Background(), title)
			d.runOnUI(func() {
				d.repositoryPickerPending = false
				if d.closed || d.loading || d.workspace == nil || d.repositorySessionID != session {
					return
				}
				d.repositoryActionsFocus.Focus()
				if err != nil {
					d.setError(err)
					d.deferUIEffect(d.dispatcher.Invalidate)
					return
				}
				d.switchRecentRepositoryOnUI(path)
			})
		})
	})
}

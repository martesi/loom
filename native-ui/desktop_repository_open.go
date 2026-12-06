package nativeui

import (
	"context"

	"loom/internal/repoapp"
)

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
		repository, err := d.repositories.Open(path)
		if err != nil {
			return nil, nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		workspace, err := LoadWorkspace(*repository)
		if err != nil {
			return nil, nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		recent, err := d.repositories.ListRecent()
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
		workspace, err := LoadWorkspace(*repository)
		if err != nil {
			return nil, nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		recent, err := d.repositories.ListRecent()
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
		workspace, err := LoadWorkspace(*repository)
		if err != nil {
			return nil, nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		recent, err := d.repositories.ListRecent()
		return workspace, recent, err
	})
}

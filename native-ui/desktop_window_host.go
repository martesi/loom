package nativeui

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
)

type windowDirectoryPicker struct{ parent *mygo.Window }

func (p *windowDirectoryPicker) PickDirectory(_ context.Context, title string) (string, error) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent: p.parent, Title: title, Directory: true, CreateDirectories: true,
	})
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return paths[0], nil
}

const nativeWorkspaceTitle = "Loom — Native Workspace (Development)"

type desktopWindow struct {
	desktop *Desktop
	path    string // Reserve a repository while its window loads.
}

// The app thread owns the live windows. Only shutdown reporting runs off it.
type desktopWindows struct {
	open     map[*mygo.Window]desktopWindow
	draining sync.WaitGroup
	errMu    sync.Mutex
	err      error
}

// RunDesktop launches the MyGo workspace and waits for accepted work from
// every repository window to finish after the event loop stops.
func RunDesktop() (err error) {
	windows := desktopWindows{open: make(map[*mygo.Window]desktopWindow)}
	picker := &windowDirectoryPicker{}
	desktop := NewDesktop(picker)
	mygo.App.WhenReady(func() {
		windows.add(desktop, picker, "")
	})
	defer func() {
		panicked := recover()
		for window := range windows.open {
			windows.remove(window)
		}
		windows.draining.Wait()
		err = errors.Join(err, windows.err)
		if panicked != nil {
			if windows.err != nil {
				log.Printf("native desktop shutdown failed during application panic: %v", windows.err)
			}
			panic(panicked)
		}
	}()
	return mygo.App.Run()
}

func (windows *desktopWindows) openRepository(path string) {
	if path == "" {
		return
	}
	if window := windows.findRepository(path); window != nil {
		if window.IsMinimized() {
			window.Restore()
		}
		window.Focus()
		return
	}
	picker := &windowDirectoryPicker{}
	// The requested repo loads in the new window through the existing
	// background navigation path. It also refreshes that window's recents.
	desktop := newDesktop(picker)
	windows.add(desktop, picker, path)
	desktop.openRepository(path)
}

func (windows *desktopWindows) add(desktop *Desktop, picker *windowDirectoryPicker, path string) {
	window := mygo.NewWindow(mygo.WindowOptions{
		Title: nativeWorkspaceTitle,
		Width: 1200, Height: 800, MinWidth: 680, MinHeight: 480,
		Content: ui.View(desktop.View),
	})
	windows.open[window] = desktopWindow{desktop: desktop, path: path}
	desktop.openRepositoryWindow = windows.openRepository
	desktop.repositoryWindowChanged = func(repository repoapp.Repository) {
		if entry, exists := windows.open[window]; exists {
			entry.path = repository.Path
			windows.open[window] = entry
			title := nativeWorkspaceTitle
			if repository.Name != "" {
				title = repository.Name + " — Loom"
			}
			window.SetTitle(title)
		}
	}
	picker.parent = window
	desktop.AttachWindow(window)
	window.OnClosed(func() { windows.remove(window) })
}

func (windows *desktopWindows) findRepository(path string) *mygo.Window {
	path = filepath.Clean(path)
	for window, entry := range windows.open {
		if entry.path != "" && filepath.Clean(entry.path) == path {
			return window
		}
	}
	// Different path spellings can refer to the same directory.
	info, err := os.Stat(path)
	if err != nil {
		return nil
	}
	for window, entry := range windows.open {
		if entry.path == "" {
			continue
		}
		existing, err := os.Stat(entry.path)
		if err == nil && os.SameFile(info, existing) {
			return window
		}
	}
	return nil
}

func (windows *desktopWindows) remove(window *mygo.Window) {
	entry, exists := windows.open[window]
	if !exists {
		return
	}
	delete(windows.open, window)
	entry.desktop.Close()
	windows.draining.Go(func() {
		if err := entry.desktop.WaitForShutdown(context.Background()); err != nil {
			windows.errMu.Lock()
			windows.err = errors.Join(windows.err, err)
			windows.errMu.Unlock()
		}
	})
}

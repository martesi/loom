package nativeui

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
)

type windowDirectoryPicker struct {
	parent *mygo.Window
	claim  func(context.Context, string) (bool, error)
}

func (p *windowDirectoryPicker) PickDirectory(ctx context.Context, title string) (string, error) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent: p.parent, Title: title, Directory: true, CreateDirectories: true,
	})
	if err != nil || len(paths) == 0 {
		return "", err
	}
	if p.claim != nil {
		if proceed, err := p.claim(ctx, paths[0]); err != nil || !proceed {
			return "", err
		}
	}
	return paths[0], nil
}

const nativeWorkspaceTitle = "Loom"

var errRepositoryWindowClosing = errors.New("Repository is still closing. Try again.")

type desktopWindow struct {
	desktop     *Desktop
	path        string
	loadingPath string
}

// The app thread owns the live windows. Only shutdown reporting runs off it.
type desktopWindows struct {
	open              map[*mygo.Window]desktopWindow
	shortcuts         *desktopShortcuts
	appearance        *desktopAppearance
	preferenceWindows map[*Desktop]struct{}
	draining          sync.WaitGroup
	shutdownMu        sync.Mutex
	closing           map[*mygo.Window]desktopWindow
	err               error
}

// RunDesktop launches the MyGo workspace and waits for accepted work from
// every repository window to finish after the event loop stops.
func RunDesktop() (err error) {
	windows := desktopWindows{
		open: make(map[*mygo.Window]desktopWindow), closing: make(map[*mygo.Window]desktopWindow),
	}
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

func (windows *desktopWindows) openRepository(path string, confirmed func()) error {
	if path == "" {
		return nil
	}
	if window := windows.findRepository(path, nil); window != nil {
		entry := windows.open[window]
		if confirmed == nil {
			focusRepositoryWindow(window)
		} else {
			entry.activate(window, func() { focusRepositoryWindow(window) }, func() {
				if current := windows.open[window]; current.path == entry.path && current.loadingPath == "" {
					confirmed()
				}
			})
		}
		return nil
	}
	if windows.repositoryClosing(path) {
		return errRepositoryWindowClosing
	}
	picker := &windowDirectoryPicker{}
	// The requested repo loads in the new window through the existing
	// background navigation path. It also refreshes that window's recents.
	desktop := newDesktop(picker)
	windows.add(desktop, picker, path)
	desktop.openRepository(path)
	return nil
}

const repositoryFocusConfirmationWindow = time.Second

type repositoryFocusObserver interface {
	IsFocused() bool
	OnFocus(func()) func()
}

func (entry desktopWindow) activate(window repositoryFocusObserver, focus, confirmed func()) {
	if entry.path == "" || entry.loadingPath != "" {
		focus()
		return
	}
	checkFocus := observeRepositoryWindowFocus(window, confirmed)
	focus()
	checkFocus()
}

func observeRepositoryWindowFocus(window repositoryFocusObserver, confirmed func()) func() {
	until := time.Now().Add(repositoryFocusConfirmationWindow)
	var once sync.Once
	var stopListening func()
	acknowledge := func() {
		if time.Now().Before(until) {
			once.Do(func() {
				stopListening()
				confirmed()
			})
		}
	}
	stopListening = window.OnFocus(acknowledge)
	time.AfterFunc(time.Until(until), func() { once.Do(stopListening) })
	return func() {
		if window.IsFocused() {
			acknowledge()
		}
	}
}

func focusRepositoryWindow(window *mygo.Window) {
	if window.IsMinimized() {
		window.Restore()
	}
	window.Focus()
}

// claimRepository runs before repoapp starts working on the repository,
// for both known paths and selections returned from an OS picker.
func (windows *desktopWindows) claimRepository(ctx context.Context, window *mygo.Window, path string) (bool, error) {
	proceed, err := false, error(context.Canceled)
	mygo.RunOnMain(func() {
		if ctx.Err() != nil {
			err = ctx.Err()
			return
		}
		entry, live := windows.open[window]
		if !live {
			return
		}
		if existing := windows.findRepository(path, window); existing != nil {
			focusRepositoryWindow(existing)
			err = nil
			return
		}
		if windows.repositoryClosing(path) {
			err = errRepositoryWindowClosing
			return
		}
		entry.loadingPath = path
		windows.open[window] = entry
		proceed, err = true, nil
	})
	return proceed, err
}

func (windows *desktopWindows) invalidatePreferences() {
	for desktop := range windows.preferenceWindows {
		desktop.runOnUI(func() {})
	}
	for window := range windows.open {
		window.Invalidate()
	}
}

func (windows *desktopWindows) registerPreferences(desktop *Desktop) {
	if windows.preferenceWindows == nil {
		windows.preferenceWindows = make(map[*Desktop]struct{})
	}
	windows.preferenceWindows[desktop] = struct{}{}
}

// The native main thread owns preference edits for all windows in this app.
func (windows *desktopWindows) shareAppearance(desktop *Desktop) {
	windows.registerPreferences(desktop)
	if windows.appearance == nil {
		appearance := desktop.appearance
		appearance.invalidateWindows = windows.invalidatePreferences
		windows.appearance = &appearance
	}
	desktop.sharedAppearance = windows.appearance
}

func (windows *desktopWindows) shareShortcuts(desktop *Desktop) {
	windows.registerPreferences(desktop)
	if windows.shortcuts == nil {
		state := desktop.shortcuts
		windows.shortcuts = &state
		windows.shortcuts.invalidateWindows = windows.invalidatePreferences
	}
	desktop.sharedShortcuts = windows.shortcuts
}

func (windows *desktopWindows) add(desktop *Desktop, picker *windowDirectoryPicker, path string) {
	windows.shareShortcuts(desktop)
	windows.shareAppearance(desktop)
	window := mygo.NewWindow(mygo.WindowOptions{
		Title: nativeWorkspaceTitle,
		Width: 1200, Height: 800, MinWidth: 680, MinHeight: 480,
		Content: ui.View(desktop.View),
	})
	windows.open[window] = desktopWindow{desktop: desktop, loadingPath: path}
	desktop.openRepositoryWindow = windows.openRepository
	desktop.repoWindowIsOpen = windows.repositoryIsOpen
	desktop.claimRepositoryWindow = func(ctx context.Context, path string) (bool, error) {
		return windows.claimRepository(ctx, window, path)
	}
	picker.claim = desktop.claimRepositoryWindow
	desktop.repositoryWindowChanged = func(repository repoapp.Repository) {
		if entry, exists := windows.open[window]; exists {
			entry.path, entry.loadingPath = repository.Path, ""
			windows.open[window] = entry
		}
	}
	picker.parent = window
	// Picking from a workspace must not claim the selected path for the source window.
	desktop.workspacePicker = &windowDirectoryPicker{parent: window}
	desktop.AttachWindow(window)
	window.OnFocus(func() { desktop.runOnUI(desktop.refreshRepoSwitcherOnUI) })
	window.OnClosed(func() { windows.remove(window) })
}

// The recent list and mounted windows share canonical repository paths.
// This check runs while building the menu, so it does not inspect the disk.
func (windows *desktopWindows) repositoryIsOpen(path string) bool {
	for _, entry := range windows.open {
		if entry.path == path {
			return true
		}
	}
	return false
}

func (windows *desktopWindows) findRepository(path string, exclude *mygo.Window) *mygo.Window {
	info, _ := os.Stat(path)
	for window, entry := range windows.open {
		if window != exclude && entry.matches(path, info) {
			return window
		}
	}
	return nil
}

func (windows *desktopWindows) repositoryClosing(path string) bool {
	info, _ := os.Stat(path)
	windows.shutdownMu.Lock()
	defer windows.shutdownMu.Unlock()
	for _, entry := range windows.closing {
		if entry.matches(path, info) {
			return true
		}
	}
	return false
}

func (entry desktopWindow) matches(path string, info os.FileInfo) bool {
	for _, candidate := range []string{entry.path, entry.loadingPath} {
		if candidate == "" {
			continue
		}
		if filepath.Clean(candidate) == filepath.Clean(path) {
			return true
		}
		// Different path spellings can refer to the same directory.
		if info != nil {
			existing, err := os.Stat(candidate)
			if err == nil && os.SameFile(info, existing) {
				return true
			}
		}
	}
	return false
}

func (windows *desktopWindows) remove(window *mygo.Window) {
	entry, exists := windows.open[window]
	if !exists {
		return
	}
	delete(windows.open, window)
	delete(windows.preferenceWindows, entry.desktop)
	windows.shutdownMu.Lock()
	windows.closing[window] = entry
	windows.shutdownMu.Unlock()
	entry.desktop.Close()
	windows.draining.Go(func() {
		err := entry.desktop.WaitForShutdown(context.Background())
		windows.shutdownMu.Lock()
		defer windows.shutdownMu.Unlock()
		delete(windows.closing, window)
		windows.err = errors.Join(windows.err, err)
	})
}

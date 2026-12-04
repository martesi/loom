package desktop

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"loom/internal/service"
)

const (
	windowWidth  = 1200
	windowHeight = 800
)

type Options struct {
	// InitialRepo opens this repo in the first Wails window when non-empty.
	InitialRepo string
	// SingleInstance enables the process handoff used by the optional MyGo mode.
	SingleInstance bool
	// Handoff acknowledges the RepoService.OpenRecent result for the selected
	// repository.
	Handoff *Handoff
}

type Handoff struct {
	Address string
	Token   string
}

type desktopHost struct {
	app             *application.App
	mu              sync.Mutex
	pending         map[string]pendingWindow
	pendingHandoffs map[string][]*Handoff
	ready           chan struct{}
	newWindow       func(string) pendingWindow
}

type pendingWindow interface {
	Focus()
	OnWindowEvent(events.WindowEventType, func(*application.WindowEvent)) func()
}

func Run(assets fs.FS, options Options) error {
	distFS, err := fs.Sub(assets, "dist")
	if err != nil {
		return fmt.Errorf("open embedded frontend: %w", err)
	}
	host := &desktopHost{
		pending:         make(map[string]pendingWindow),
		pendingHandoffs: make(map[string][]*Handoff),
		ready:           make(chan struct{}),
	}

	assetMiddleware := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case service.IsPreviewRequest(r.URL.Path):
				service.ServePreview(w, r)
			case service.IsThumbRequest(r.URL.Path):
				service.ServeThumb(w, r)
			case service.IsFullRequest(r.URL.Path):
				service.ServeFull(w, r)
			default:
				if strings.TrimSpace(os.Getenv("FRONTEND_DEVSERVER_URL")) != "" {
					next.ServeHTTP(w, r)
				} else {
					next.ServeHTTP(w, spaFallback(r, distFS))
				}
			}
		})
	}

	appOptions := application.Options{
		Name:        "Loom",
		Description: "Local-first image derivation manager",
		Services: []application.Service{
			application.NewService(service.NewRepoService(host.completeOpen)),
			application.NewService(&service.ImageService{}),
			application.NewService(&service.MediaService{}),
			application.NewService(&service.TagService{}),
			application.NewService(&service.PromptService{}),
			application.NewService(&service.LibraryService{}),
			application.NewService(&service.UndoService{}),
			application.NewService(&service.SystemService{}),
			application.NewService(&service.SettingsService{}),
		},
		Assets: application.AssetOptions{
			Handler:    application.AssetFileServerFS(distFS),
			Middleware: assetMiddleware,
		},
		Mac: application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
	}
	if options.SingleInstance {
		appOptions.SingleInstance = &application.SingleInstanceOptions{
			UniqueID: "com.loom.app",
			OnSecondInstanceLaunch: func(data application.SecondInstanceData) {
				<-host.ready
				path, handoff := ParseLaunchArgs(data.Args)
				if path == "" {
					host.focusCurrent()
					handoff.Acknowledge("accepted")
					return
				}
				if host.openRepoWindow(path, handoff) {
					handoff.Acknowledge("opened")
				}
			},
		}
	}
	app := application.New(appOptions)
	host.app = app
	if app.Env.Info().PlatformInfo["mode"] == "server" {
		close(host.ready)
		if options.InitialRepo != "" || options.Handoff != nil {
			return errors.New("native landing handoff requires desktop mode; server mode was left unchanged")
		}
		return app.Run()
	}

	initial := newWindowOptions(options.InitialRepo)
	window := app.Window.NewWithOptions(initial)
	if options.InitialRepo != "" {
		host.trackPending(options.InitialRepo, window, options.Handoff)
	}
	close(host.ready)
	return app.Run()
}

func (h *desktopHost) focusCurrent() {
	if window := h.app.Window.Current(); window != nil {
		window.Focus()
	}
}

func (h *desktopHost) openRepoWindow(repoPath string, handoff *Handoff) bool {
	if service.FocusOpenRepo(repoPath) {
		return true
	}
	h.mu.Lock()
	if window := h.pending[repoPath]; window != nil {
		if handoff != nil {
			h.pendingHandoffs[repoPath] = append(h.pendingHandoffs[repoPath], handoff)
		}
		h.mu.Unlock()
		window.Focus()
		return false
	}
	window := h.createWindow(repoPath)
	h.pending[repoPath] = window
	if handoff != nil {
		h.pendingHandoffs[repoPath] = append(h.pendingHandoffs[repoPath], handoff)
	}
	h.mu.Unlock()
	window.OnWindowEvent(events.Common.WindowClosing, func(_ *application.WindowEvent) {
		h.removePending(repoPath, window)
	})
	return false
}

func (h *desktopHost) createWindow(repoPath string) pendingWindow {
	if h.newWindow != nil {
		return h.newWindow(repoPath)
	}
	return h.app.Window.NewWithOptions(newWindowOptions(repoPath))
}

func (h *desktopHost) trackPending(repoPath string, window pendingWindow, handoff *Handoff) {
	h.mu.Lock()
	h.pending[repoPath] = window
	if handoff != nil {
		h.pendingHandoffs[repoPath] = append(h.pendingHandoffs[repoPath], handoff)
	}
	h.mu.Unlock()
	window.OnWindowEvent(events.Common.WindowClosing, func(_ *application.WindowEvent) {
		h.removePending(repoPath, window)
	})
}

func (h *desktopHost) completeOpen(repoPath string, _ *service.RepoInfo, err error) {
	h.mu.Lock()
	handoffs := h.pendingHandoffs[repoPath]
	delete(h.pendingHandoffs, repoPath)
	if err != nil && len(handoffs) > 0 {
		delete(h.pending, repoPath)
	}
	h.mu.Unlock()
	status := "opened"
	if err != nil {
		status = "failed"
	}
	for _, handoff := range handoffs {
		handoff.Acknowledge(status)
	}
}

func (h *desktopHost) removePending(repoPath string, window pendingWindow) {
	h.mu.Lock()
	if h.pending[repoPath] != window {
		h.mu.Unlock()
		return
	}
	delete(h.pending, repoPath)
	handoffs := h.pendingHandoffs[repoPath]
	delete(h.pendingHandoffs, repoPath)
	h.mu.Unlock()
	for _, handoff := range handoffs {
		handoff.Acknowledge("failed")
	}
}

func newWindowOptions(repoPath string) application.WebviewWindowOptions {
	windowURL := "/"
	if repoPath != "" {
		windowURL += "?openRepo=" + url.QueryEscape(repoPath)
	}
	return application.WebviewWindowOptions{
		Title:                      "Loom",
		Width:                      windowWidth,
		Height:                     windowHeight,
		BackgroundColour:           application.NewRGB(243, 242, 241),
		URL:                        windowURL,
		DefaultContextMenuDisabled: true,
	}
}

func ParseLaunchArgs(args []string) (string, *Handoff) {
	var repoPath string
	handoff := &Handoff{}
	for i := 0; i < len(args); i++ {
		value := func() string {
			if strings.Contains(args[i], "=") {
				parts := strings.SplitN(args[i], "=", 2)
				return parts[1]
			}
			if i+1 < len(args) {
				i++
				return args[i]
			}
			return ""
		}
		switch {
		case args[i] == "--open-repo" || strings.HasPrefix(args[i], "--open-repo="):
			repoPath = value()
		case args[i] == "--handoff-addr" || strings.HasPrefix(args[i], "--handoff-addr="):
			handoff.Address = value()
		case args[i] == "--handoff-token" || strings.HasPrefix(args[i], "--handoff-token="):
			handoff.Token = value()
		}
	}
	return repoPath, handoff
}

func (h *Handoff) Acknowledge(status string) {
	if h == nil || h.Address == "" || h.Token == "" {
		return
	}
	conn, err := net.DialTimeout("tcp", h.Address, 2*time.Second)
	if err != nil {
		return
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	_, _ = fmt.Fprintf(conn, "%s\n%s\n", h.Token, status)
}

func spaFallback(r *http.Request, dist fs.FS) *http.Request {
	if r.Method != http.MethodGet || strings.HasPrefix(r.URL.Path, "/wails/") {
		return r
	}
	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if name == "" || name == "." {
		return r
	}
	if _, err := fs.Stat(dist, name); err == nil {
		return r
	}
	rewritten := new(http.Request)
	*rewritten = *r
	rewrittenURL := *r.URL
	rewrittenURL.Path = "/"
	rewritten.URL = &rewrittenURL
	return rewritten
}

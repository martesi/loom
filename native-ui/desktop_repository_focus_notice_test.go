package nativeui

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type focusObserverFixture struct {
	focused   bool
	onFocus   func()
	listening chan struct{}
}

func (f *focusObserverFixture) IsFocused() bool { return f.focused }

func (f *focusObserverFixture) OnFocus(onFocus func()) func() {
	f.onFocus = onFocus
	return func() { close(f.listening) }
}

func TestRepositoryWindowFocusRequiresNativeObservation(t *testing.T) {
	t.Run("already focused or native focus event", func(t *testing.T) {
		for _, initiallyFocused := range []bool{false, true} {
			target := &focusObserverFixture{focused: initiallyFocused, listening: make(chan struct{})}
			confirmed := 0
			checkFocus := observeRepositoryWindowFocus(target, func() { confirmed++ })
			checkFocus()
			if !initiallyFocused && confirmed != 0 {
				t.Fatal("the attempted activation reported focus before native confirmation")
			}
			target.onFocus()
			checkFocus()
			if confirmed != 1 {
				t.Fatalf("focus confirmation was sent %d times", confirmed)
			}
		}
	})
	t.Run("unconfirmed focus expires", func(t *testing.T) {
		target := &focusObserverFixture{listening: make(chan struct{})}
		confirmed := 0
		checkFocus := observeRepositoryWindowFocus(target, func() { confirmed++ })
		checkFocus()
		select {
		case <-target.listening:
		case <-time.After(2 * repositoryFocusConfirmationWindow):
			t.Fatal("the focus observer stayed attached after the request expired")
		}
		target.focused = true
		target.onFocus()
		checkFocus()
		if confirmed != 0 {
			t.Fatal("an unrelated later focus reported the expired request successful")
		}
	})
}

func TestUnloadedRepositoryWindowNeverConfirmsFocus(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Beta")
	target := &mygo.Window{}
	host := desktopWindows{open: map[*mygo.Window]desktopWindow{target: {loadingPath: path}}}
	confirmed := func() { t.Fatal("the target had not loaded successfully") }
	reserved := host.findRepository(path, nil)
	if reserved != target {
		t.Fatal("a second request during load did not resolve the existing reservation")
	}
	observer := &focusObserverFixture{focused: true, listening: make(chan struct{})}
	requested := false
	host.open[reserved].activate(observer, func() { requested = true }, confirmed)
	if !requested || observer.onFocus != nil {
		t.Fatal("the load reservation did not request focus without subscribing for confirmation")
	}
	delete(host.open, target)
	host.closing = map[*mygo.Window]desktopWindow{target: {loadingPath: path}}
	if err := host.openRepository(path, confirmed); !errors.Is(err, errRepositoryWindowClosing) {
		t.Fatalf("the closing reservation did not retain its existing error: %v", err)
	}
}

func TestRepositoryWindowFocusNoticeDoesNotBlockPointer(t *testing.T) {
	clicks := 0
	tester := ui.NewTester(func() {
		c := ui.Current()
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			// TODO(mygo 1.0): this handler changes clicks, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			ui.Button("Behind notice").Style(s.Position(s.Absolute), s.Right(16), s.Bottom(16), s.Width(320), s.Height(64)).OnClick(func() {
				clicks++
			})
			renderRepositoryFocusNotice(&repositoryFocusNotice{name: "Beta"}, c.Theme())
		})
	}, float32(680), float32(480))
	status, ok := tester.AccessByRole(ui.RoleStatus, repositoryFocusNoticeTitle)
	if !ok || status.Description != `Focused the window showing "Beta".` {
		t.Fatalf("the compact notice lost accessible feedback: %+v", status)
	}
	tester.ClickAt(ui.Point{X: status.Bounds.X + status.Bounds.W/2, Y: status.Bounds.Y + status.Bounds.H/2})
	if clicks != 1 {
		t.Fatal("the notice intercepted a click on the control behind its title")
	}
}

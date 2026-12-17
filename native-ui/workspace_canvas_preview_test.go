package nativeui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
	"loom/native-ui/chronolayout"
)

func TestCanvasPreviewOnCard(t *testing.T) {
	for _, size := range [][2]int{{680, 480}, {1200, 800}} {
		for _, mode := range []string{"edit", "view"} {
			t.Run(fmt.Sprintf("%s-%d", mode, size[0]), func(t *testing.T) {
				fixture := seedNativeArrangeFixture(t, "Preview", chronolayout.Input{Nodes: []chronolayout.Node{{ID: "a", Width: 112, Height: 100}, {ID: "b", Width: 112, Height: 100}}, Edges: []chronolayout.Edge{{Source: "a", Target: "b", PairingOrder: 1}}}, nativeArrangeFixtureOptions{})
				if err := (&service.SettingsService{}).Set(fixture.path, canvasModeSetting, mode); err != nil {
					t.Fatal(err)
				}
				if err := (&service.ImageService{}).SetViewport(fixture.path, service.Viewport{Zoom: .9, X: 26, Y: 84}); err != nil {
					t.Fatal(err)
				}
				d, q, tt := openNativeArrangeJourney(t, fixture.path, size[0], size[1])
				a, b := fixture.ids["a.png"], fixture.ids["b.png"]
				card := canvasPointerCard(t, tt, fixture, "a.png", false)
				other := canvasPointerCard(t, tt, fixture, "b.png", false)
				tt.ClickAt(other.Center())
				tt.Frame()
				if d.selectedID != b {
					t.Fatalf("selection %d, want %d: %v", d.selectedID, b, other)
				}
				camera := d.workspace.Viewport
				label := fmt.Sprintf("Open image preview · %d", a)
				button := func(want bool) ui.Rect {
					t.Helper()
					tt.Frame()
					n, ok := tt.AccessByRole(ui.RoleButton, label)
					if ok != want {
						t.Fatalf("preview present=%t want=%t card=%v", ok, want, card)
					}
					return n.Bounds
				}
				tt.MoveTo(card.Center())
				target := button(true)
				if _, shown := tt.AccessByRole(ui.RoleButton, fmt.Sprintf("Open image preview · %d", b)); shown {
					t.Fatal("retained mouse focus shows Preview on the previously selected card")
				}
				if target.W < 27.99 || target.H < 27.99 {
					t.Fatalf("preview size %v", target)
				}
				tt.MoveTo(target.Center())
				tt.Frame()
				glyph := tt.Image()
				center := target.Center()
				for _, corner := range [][2]int{{-1, -1}, {1, -1}, {-1, 1}, {1, 1}} {
					visible := false
					for x := 4; x <= 6; x++ {
						for y := 4; y <= 6; y++ {
							pixel := glyph.RGBAAt(int(center.X)+corner[0]*x, int(center.Y)+corner[1]*y)
							visible = visible || pixel.R > 150 && pixel.G > 150 && pixel.B > 150
						}
					}
					if !visible {
						t.Errorf("Preview glyph is missing its corner at %v around %v", corner, center)
					}
				}
				tt.ClickAt(target.Center())
				tt.Frame()
				verify := func() {
					t.Helper()
					if d.lightbox == nil || d.lightbox.position.id != a || d.selectedID != b || d.workspace.Viewport != camera {
						t.Fatalf("preview=%v selected=%v camera=%v", d.lightbox != nil, d.selectedID, d.workspace.Viewport)
					}
				}
				verify()
				if err := tt.Click("Copy file path"); err != nil {
					t.Fatal(err)
				}
				awaitRepositoryPhase(t, q, func() bool { return d.lightbox.fileCheck != nil }, tt.Frame, "copy path")
				asset, _ := d.lightbox.asset(a)
				if tt.Clipboard() != asset.FilePath || asset.FilePath == "" {
					t.Fatalf("clipboard %q want %q: %v", tt.Clipboard(), asset.FilePath, tt.Texts())
				}
				closePreview := func() {
					t.Helper()
					tt.Key(0, ui.KeyEscape)
					tt.Advance(100 * time.Millisecond)
					tt.Frame()
					if d.lightbox != nil || d.selectedID != b || d.workspace.Viewport != camera || !tt.Focused(label) {
						t.Fatalf("return focus=%v selected=%v camera=%v", tt.Focused(label), d.selectedID, d.workspace.Viewport)
					}
				}
				closePreview()
				tt.MoveTo(ui.Point{X: 10, Y: 300})
				tt.Frame()
				if err := tt.Focus(canvasAssetLabel(a, "a.png")); err != nil {
					t.Fatal(err)
				}
				button(true)
				tt.Key(0, ui.KeyTab)
				tt.Frame()
				if !tt.Focused(label) {
					t.Fatal("Tab did not reach the card Preview button")
				}
				tt.Key(0, ui.KeyEnter)
				tt.Frame()
				verify()
				tt.Key(0, ui.KeyI)
				tt.Frame()
				if err := tt.Focus("Details"); err != nil {
					t.Fatal(err)
				}
				tt.Key(0, ui.KeyRight)
				tt.Frame()
				if !tt.Checked("Related · 1") || d.lightbox.position.id != a {
					t.Fatal("tab navigation advanced the photo")
				}
				closePreview()
				if mode == "edit" {
					d.runOnUI(func() { d.startCanvasConnectOnUI(connectCanvasDerivative) })
					tt.MoveTo(card.Center())
					button(false)
					if d.canvasConnect.tool != connectCanvasDerivative {
						t.Fatal("link tool not armed")
					}
					tt.Key(0, ui.KeyEscape)
					tt.Frame()
					tt.Press(card.Center(), 0)
					tt.MoveTo(ui.Point{X: card.Center().X + 20, Y: card.Center().Y + 10})
					button(false)
					tt.CancelPress()
				}
			})
		}
	}
}

func TestCanvasPreviewRejectsStalePathAndCancelsOnStep(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Preview path", chronolayout.Input{Nodes: []chronolayout.Node{{ID: "a", Width: 112, Height: 100}, {ID: "b", Width: 112, Height: 100}}, Edges: []chronolayout.Edge{{Source: "a", Target: "b", PairingOrder: 1}}}, nativeArrangeFixtureOptions{})
	d, q, tt := openNativeArrangeJourney(t, fixture.path, 680, 480)
	tt.ClickCount(canvasPointerCard(t, tt, fixture, "a.png", false).Center(), 2)
	tt.Frame()
	if d.lightbox == nil {
		t.Fatal("missing Preview")
	}
	s := d.lightbox
	asset, _ := s.asset(s.position.id)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	if runtime.GOOS == "linux" {
		// Capture the desktop handoff without launching a real file manager.
		dir := t.TempDir()
		log := filepath.Join(dir, "handoff")
		t.Setenv("LOOM_REVEAL_TEST", log)
		t.Setenv("PATH", dir)
		if err := os.WriteFile(filepath.Join(dir, "xdg-open"), []byte("#!/bin/sh\nprintf '%s' \"$1\" > \"$LOOM_REVEAL_TEST\"\n"), 0700); err != nil {
			t.Fatal(err)
		}
		click("Reveal in File Manager")
		awaitRepositoryPhase(t, q, func() bool { return s.fileCheck != nil }, tt.Frame, "reveal")
		if got, err := os.ReadFile(log); err != nil || string(got) != filepath.Dir(asset.FilePath) {
			t.Fatalf("folder handoff %q: %v", got, err)
		}
		launcher := filepath.Join(dir, "xdg-open")
		if err := os.WriteFile(launcher, []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		click("Reveal in File Manager")
		awaitRepositoryPhase(t, q, func() bool { return s.fileCheck != nil }, tt.Frame, "failed reveal")
		assertUnifiedActionFailure(t, d, tt, revealErrorTitle, "The file manager couldn’t open the folder.")
		click("Copy file path")
		awaitRepositoryPhase(t, q, func() bool { return s.fileCheck != nil }, tt.Frame, "copy alongside Reveal failure")
		if tt.Clipboard() != asset.FilePath || s.copyStatus != "" || !s.revealNotice.visible() {
			t.Fatal("Copy cleared or duplicated the unrelated Reveal failure")
		}
		if err := os.WriteFile(launcher, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		click("Reveal in File Manager")
		awaitRepositoryPhase(t, q, func() bool { return s.fileCheck != nil }, tt.Frame, "successful Reveal retry")
		if s.revealNotice.visible() {
			t.Fatal("a successful Reveal retry retained its failure")
		}
	}
	tt.SetClipboard("original")
	unlock := sync.OnceFunc(store.LockRepoOperations(fixture.path))
	t.Cleanup(unlock)
	click("Copy file path")
	if s.fileCheck == nil {
		t.Fatal("file check not started")
	}
	click("Next image")
	if s.position.id == asset.ID || s.fileCheck != nil {
		t.Fatal("navigation kept a stale file action")
	}
	unlock()
	click("Previous image")
	tt.FailClipboard(errors.New("fixture source path write failed"))
	click("Copy file path")
	awaitRepositoryPhase(t, q, func() bool { return s.fileCheck != nil }, tt.Frame, "failed path write")
	assertUnifiedActionFailure(t, d, tt, copyPathErrorTitle, copyPathWriteReason)
	click("Dismiss notification")
	if !tt.Focused("Copy file path") || s.revealNotice.visible() {
		t.Fatal("dismissing the path failure did not restore Copy file path focus")
	}
	click("Copy file path")
	awaitRepositoryPhase(t, q, func() bool { return s.fileCheck != nil }, tt.Frame, "second failed path write")
	assertUnifiedActionFailure(t, d, tt, copyPathErrorTitle, copyPathWriteReason)
	tt.FailClipboard(nil)
	click("Copy file path")
	awaitRepositoryPhase(t, q, func() bool { return s.fileCheck != nil }, tt.Frame, "successful Copy retry")
	if tt.Clipboard() != asset.FilePath || s.copyStatus != "File path copied." || s.revealNotice.visible() {
		t.Fatal("a successful Copy retry retained its failure")
	}
	tt.SetClipboard("original")
	if err := os.Remove(asset.FilePath); err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"Copy file path", "Reveal in File Manager"} {
		click(action)
		awaitRepositoryPhase(t, q, func() bool { return s.fileCheck != nil }, tt.Frame, action)
		title, reason := copyPathErrorTitle, copyPathSourceReason
		if action == "Reveal in File Manager" {
			title, reason = revealErrorTitle, "The source file is no longer available."
		}
		assertUnifiedActionFailure(t, d, tt, title, reason)
		if tt.Clipboard() != "original" {
			t.Fatalf("%s accepted stale media: %q / %q", action, tt.Clipboard(), tt.Texts())
		}
	}
}

func TestRevealFailureNotificationKeepsPreviewFocusAndEscapeOwnership(t *testing.T) {
	for _, width := range []int{680, 1200} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			fixture := seedNativeArrangeFixture(t, "Reveal error", chronolayout.Input{
				Nodes: []chronolayout.Node{{ID: "a", Width: 112, Height: 100}, {ID: "b", Width: 112, Height: 100}},
				Edges: []chronolayout.Edge{{Source: "a", Target: "b", PairingOrder: 1}},
			}, nativeArrangeFixtureOptions{})
			height := 480
			if width == 1200 {
				height = 800
			}
			d, q, tt := openNativeArrangeJourney(t, fixture.path, width, height)
			tt.ClickCount(canvasPointerCard(t, tt, fixture, "a.png", false).Center(), 2)
			tt.Frame()
			state := d.lightbox
			if state == nil {
				t.Fatal("missing Preview")
			}
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
			}
			click("Show info panel")
			asset, _ := state.asset(state.position.id)
			if err := os.Remove(asset.FilePath); err != nil {
				t.Fatal(err)
			}
			fail := func() {
				t.Helper()
				unlock := sync.OnceFunc(store.LockRepoOperations(fixture.path))
				defer unlock()
				if !tt.Focused("Reveal in File Manager") {
					if err := tt.Focus("Reveal in File Manager"); err != nil {
						t.Fatal(err)
					}
				}
				tt.Key(0, ui.KeyEnter)
				tt.Frame()
				if state.fileCheck == nil {
					t.Fatal("keyboard Reveal did not start validation")
				}
				// The existing busy-disabled action can give up focus. Put
				// focus on another usable control before the held result
				// arrives; showing the alert must not move it.
				if err := tt.Focus("Hide info panel"); err != nil {
					t.Fatal(err)
				}
				unlock()
				awaitRepositoryPhase(t, q, func() bool { return state.fileCheck != nil }, tt.Frame, "failed Reveal")
				if _, ok := tt.AccessByRole(ui.RoleAlert, revealErrorTitle); !ok {
					t.Fatal("no accessible alert")
				}
				if !tt.Focused("Hide info panel") {
					t.Fatal("notification stole focus from another control")
				}
			}
			fail()
			if err := tt.Focus("Dismiss notification"); err != nil {
				t.Fatal(err)
			}
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if state.revealNotice.visible() || d.lightbox != state || !tt.Focused("Reveal in File Manager") {
				t.Fatal("focused Escape must dismiss only the notice and restore its trigger")
			}
			fail()
			click("Dismiss notification")
			if state.revealNotice.visible() || !tt.Focused("Reveal in File Manager") {
				t.Fatal("pointer dismissal did not restore Reveal")
			}
			fail()
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if d.lightbox != state || state.revealNotice.visible() || !tt.Focused("Hide info panel") {
				t.Fatal("Escape must dismiss the active notice without stealing focus")
			}
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if d.lightbox != nil {
				t.Fatal("Escape without a notice must close Preview")
			}
		})
	}
}

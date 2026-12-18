package nativeui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestActionNoticeAutoHide(t *testing.T) {
	for _, preview := range []bool{false, true} {
		name := "workspace"
		if preview {
			name = "Lightbox"
		}
		t.Run(name, func(t *testing.T) {
			notice := ui.NewSignal(errorNoticeContent{title: "First failure", reason: "Try again."})
			var dismissals []bool
			view := ui.NewTester(func() {
				ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
					ui.Button("Outside")
					errorNotice(notice.Get, func() float32 { return 1200 }, func() bool { return false }, preview, func(restore bool) {
						dismissals = append(dismissals, restore)
						notice.Set(errorNoticeContent{})
					})
				})
			}, 1200, 800)
			t.Cleanup(view.Close)
			view.Frame()
			view.Advance(9700 * time.Millisecond)
			if err := view.Hover("Action failure"); err != nil {
				t.Fatal(err)
			}
			view.Advance(time.Minute)
			if len(dismissals) != 0 {
				t.Fatal("notice dismissed while hovered")
			}
			view.MoveTo(ui.Point{X: 2, Y: 2})
			view.Advance(100 * time.Millisecond)
			if len(dismissals) != 0 {
				t.Fatal("notice lost its remaining time after hover")
			}
			view.Advance(250 * time.Millisecond)
			if len(dismissals) != 1 || dismissals[0] {
				t.Fatalf("auto-hide must dismiss once without restoring focus: %v", dismissals)
			}

			const repeatedTitle, repeatedReason = "Second failure", "Try again."
			repeated := revealErrorNotice{title: repeatedTitle, reason: repeatedReason}
			notice.Set(repeated.newOccurrence().content())
			view.Frame()
			view.Advance(7 * time.Second)
			notice.Set(repeated.newOccurrence().content())
			view.Frame()
			view.Advance(9 * time.Second)
			if len(dismissals) != 1 {
				t.Fatal("an older deadline dismissed its replacement")
			}
			view.Advance(time.Second)
			if len(dismissals) != 2 || dismissals[1] {
				t.Fatalf("replacement did not auto-hide after its own timeout: %v", dismissals)
			}

			notice.Set(errorNoticeContent{title: "Accessible failure", reason: "Try again."})
			view.Frame()
			if err := view.Focus("Dismiss notification"); err != nil {
				t.Fatal(err)
			}
			view.Advance(time.Minute)
			if len(dismissals) != 2 {
				t.Fatal("notice dismissed while its close control had keyboard focus")
			}
			view.Key(0, ui.KeyEscape)
			view.Advance(time.Minute)
			if len(dismissals) != 3 || !dismissals[2] {
				t.Fatalf("Escape must dismiss once and request focus restoration: %v", dismissals)
			}
		})
	}
}

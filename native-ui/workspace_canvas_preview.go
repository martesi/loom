package nativeui

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var canvasPreviewIcon = lightboxIcon(`<path d="M8 4H4v4m12-4h4v4M4 16v4h4M16 20h4v-4"/>`)

// The card remains hovered while the pointer crosses onto its button.
// ButtonBase owns the press, so the card's gesture handler never starts.
func renderCanvasPreviewButton(card, imageNode ui.Element, row *ui.Store[displayedCanvasBox], frame *ui.Memo[canvasFrame], actions workspaceActions) {
	hover := ui.NewSignal(false)
	// DialogBase restores the exact opener by identity. Keep it mounted
	// while focus and hover both belong to the modal.
	restoring := ui.NewSignal(false)
	card.OnHover(hover.Set)
	available := func() bool {
		tool := actions.CanvasConnect
		if actions.CanvasFrame != nil {
			tool = actions.CanvasFrame().dock.tool
		}
		g := frame.Get().gesture
		return tool == noCanvasConnect && !g.dragged && !g.pan && !g.link && g.move == nil && g.resize == nil
	}
	id := row.Peek().item.ID
	ui.Show(func() bool {
		// Keep the Preview button focused after closing its dialog, but a
		// pointer-selected card is not keyboard focus and must not reveal it.
		previewFocused := card.FocusWithin() && !imageNode.Focused()
		return (hover.Get() || imageNode.FocusVisible() || previewFocused || restoring.Get()) && available()
	}, func() {
		size := func() float32 { b := row.Get().bounds; return min(28, b.W, b.H) }
		button := ui.ButtonBase().Label(fmt.Sprintf("Open image preview · %d", id)).
			Style(s.Position(s.Absolute), s.ZIndex(canvasSelectedCardZ+1),
				s.Right(func() float32 { return max(0, min(6, row.Get().bounds.W-size())) }),
				s.Top(func() float32 { b := row.Get().bounds; return max(0, min(6, b.H-size())) }),
				s.Width(size), s.Height(size), s.Radius(14), s.Cursor(s.CursorPointer), s.Align(s.Center), s.Justify(s.Center), s.Overflow(s.Clip),
				s.Background(s.RGBA(0, 0, 0, .7)), s.BorderWidth(1), s.BorderColor(s.RGBA(255, 255, 255, .2)), s.Hover(s.Background(s.RGBA(0, 0, 0, .9)))).
			FocusRingColor(lightboxWhite).OnFocus(func(got bool) {
			if got {
				restoring.Set(false)
			}
		}).
			OnClick(func() {
				if available() {
					restoring.Set(true)
					actions.OpenLightbox(id)
				}
			})
		button.Children(func() {
			ui.Icon(canvasPreviewIcon).Style(s.Width(16), s.Height(16), s.TextColor(lightboxWhite)).IgnoreInput(true)
		})
		lightboxTooltip(button, "Preview", "")
	})
}

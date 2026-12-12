package nativeui

import (
	"github.com/egoist/mygo/ui"
)

// Inspector fields remain in one scrollable drawer. Scroll the mounted
// control into view without bypassing its click handler.
func exposeInspectorControl(tester *ui.Tester, name string) {
	if _, modal := tester.AccessByRole(ui.RoleDialog, "Prompt library"); modal {
		return
	}
	exposeMetadataJourneyControl(tester, "Inspector details", name)
}

func exposeMetadataJourneyControl(tester *ui.Tester, owner, name string) {
	panel, ok := tester.AccessNamed(owner)
	if !ok {
		return
	}
	for range 3 {
		target, found := tester.AccessNamed(name)
		if !found || !target.Offscreen && rectContainedBy(target.Bounds, panel.Bounds) {
			return
		}
		delta := target.Bounds.Y + target.Bounds.H/2 - panel.Bounds.Y - panel.Bounds.H/2
		if delta == 0 {
			return
		}
		tester.Scroll(ui.Point{X: panel.Bounds.X + panel.Bounds.W/2, Y: panel.Bounds.Y + panel.Bounds.H/2}, 0, delta)
		tester.Frame()
	}
}

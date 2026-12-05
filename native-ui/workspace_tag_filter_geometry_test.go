package nativeui

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

const (
	workspaceTagFilterTestWidth  = 1200
	workspaceTagFilterTestHeight = 800
)

// neutralOutsidePopupPoint chooses an in-viewport point outside the measured
// listbox and every accessible interactive control. This keeps the dismissal
// check independent of the Select's placement and prevents the click from
// activating another control in the persisted UI journey.
func neutralOutsidePopupPoint(t *testing.T, tester *ui.Tester, popup ui.Rect, width, height float32) (float32, float32) {
	t.Helper()
	interactive := func(role ui.Role) bool {
		switch role {
		case ui.RoleButton, ui.RoleLink, ui.RoleCheckBox, ui.RoleRadio, ui.RoleSwitch,
			ui.RoleSlider, ui.RoleTextField, ui.RolePopUpButton, ui.RoleTab,
			ui.RoleMenuButton, ui.RoleToggleButton, ui.RoleComboBox, ui.RoleDisclosure,
			ui.RoleStepper, ui.RoleColorWell, ui.RoleOption, ui.RoleListItem, ui.RoleRow,
			ui.RoleMenuItem, ui.RoleMenuItemCheckBox, ui.RoleMenuItemRadio:
			return true
		default:
			return false
		}
	}
	access := tester.AccessAll()
	for y := float32(4); y < height-4; y += 8 {
		for x := float32(4); x < width-4; x += 8 {
			if pointInRect(x, y, popup) {
				continue
			}
			hitsControl := false
			for _, element := range access {
				if (element.Focusable || interactive(element.Role)) && pointInRect(x, y, element.Bounds) {
					hitsControl = true
					break
				}
			}
			if !hitsControl {
				return x, y
			}
		}
	}
	t.Fatalf("no neutral in-viewport point outside tag listbox %#v; viewport=%gx%g", popup, width, height)
	return 0, 0
}

func pointInRect(x, y float32, bounds ui.Rect) bool {
	return x >= bounds.X && x < bounds.X+bounds.W && y >= bounds.Y && y < bounds.Y+bounds.H
}

package nativeui

import "github.com/egoist/mygo/ui"

func testerClickAtWith(tester *ui.Tester, mods ui.Modifiers, point ui.Point) {
	tester.HoldModifiers(mods)
	defer tester.HoldModifiers(0)
	tester.ClickAt(point)
}

func testerClickWith(tester *ui.Tester, mods ui.Modifiers, label string) error {
	tester.HoldModifiers(mods)
	defer tester.HoldModifiers(0)
	return tester.Click(label)
}

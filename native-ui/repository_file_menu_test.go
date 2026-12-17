package nativeui

import (
	"fmt"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestRepositorySettingsMenuHasNoScopeCaption(t *testing.T) {
	for _, scale := range []float32{1.25, 1.5, 2} {
		t.Run(fmt.Sprint(scale), func(t *testing.T) {
			opened := false
			tester := ui.NewTester(func() {
				ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center)).Children(func() {
					repositoryFileMenu(&WorkspaceData{}, workspaceActions{
						SelectRepository: func(string) {},
						OpenSettings:     func() { opened = true },
					})
				})
			}, float32(184), float32(240))
			tester.SetScale(scale)
			if err := tester.Click("Repository actions"); err != nil {
				t.Fatal(err)
			}
			tester.Frame()
			row, ok := tester.AccessByRole(ui.RoleMenuItem, "Settings…")
			if !ok || row.Description != "" || tester.HasText("Repo · App") {
				t.Fatalf("expected a plain Settings item without scope: %+v", row)
			}
			tester.MoveTo(ui.Point{X: row.Bounds.X + 20, Y: row.Bounds.Y + 16})
			tester.Frame()
			tester.Key(0, ui.KeyEnter)
			tester.Frame()
			if !opened {
				t.Fatal("Enter did not activate the selected Settings item")
			}
		})
	}
}

package nativeui

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

type promptCreateDraft struct {
	name, text, negative string
	errorText            string
}

func (d *Desktop) inspectorPromptCreateActionOnUI(owner *inspectorState, draft *promptCreateDraft) func() {
	session := d.promptLibrary.session
	return func() {
		if draft == nil || d.promptLibrary.createDraft != draft || draft.text == "" ||
			!d.inspectorPromptPickerReadyOnUI(owner, session) {
			return
		}
		name, text, negative := strings.TrimSpace(draft.name), draft.text, draft.negative
		draft.errorText = ""
		d.writeInspectorPromptOnUI(owner, session, func(path string, original service.ImageInfo) error {
			return service.CreateAndAttachPromptIfCurrent(path, original, name, text, negative)
		})
	}
}

func (d *Desktop) renderPromptCreate(owner *inspectorState, draft *promptCreateDraft, saving bool, height float32) {
	ui.ScrollView().Style(s.Width(s.Fill), s.Height(min(height, 375))).Label("Create prompt form").Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(20), s.Gap(10)).Children(func() {
			ui.Text("Create and attach prompt").Role(ui.RoleHeading).Level(2).Style(s.FontSize(18))
			name := ui.NewSignal(draft.name)
			ui.TextInput(name).Style(s.Width(s.Fill)).Label("Prompt name (optional)").Disabled(saving).AutoFocus().
				OnChange(func() { draft.name = name.Get() })
			text := ui.NewSignal(draft.text)
			ui.TextArea(text).Style(s.Width(s.Fill), s.Height(80)).Label("Prompt text").Disabled(saving).
				OnChange(func() { draft.text = text.Get() })
			negative := ui.NewSignal(draft.negative)
			ui.TextArea(negative).Style(s.Width(s.Fill), s.Height(64)).Label("Negative prompt (optional)").Disabled(saving).
				OnChange(func() { draft.negative = negative.Get() })
			if draft.errorText != "" {
				ui.Text(draft.errorText).Role(ui.RoleAlert).Style(s.TextColor(s.Palette.Danger))
			}
			if saving {
				ui.Text("Attaching prompt…")
				return
			}
			submit := d.inspectorPromptCreateActionOnUI(owner, draft)
			ui.Row().Style(s.Gap(8)).Children(func() {
				ui.Button("Back to prompt library").OnClick(func() {
					d.runOnUI(func() {
						if d.promptLibrary.createDraft == draft {
							d.promptLibrary.createDraft = nil
						}
					})
				})
				ui.Button("Create and attach").Disabled(func() bool { return strings.TrimSpace(text.Get()) == "" }).OnClick(func() {
					d.runOnUI(submit)
				})
			})
		})
	})
}

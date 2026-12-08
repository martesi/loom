package nativeui

import (
	"strings"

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

func (d *Desktop) renderPromptCreate(c *ui.Context, owner *inspectorState, draft *promptCreateDraft, saving bool, height float32) {
	ui.Scroll(c).FillWidth().Height(min(height, 375)).Label("Create prompt form").Children(func() {
		ui.Column(c).FillWidth().Padding(20).Gap(10).Children(func() {
			ui.Text(c, "Create and attach prompt").Role(ui.RoleHeading).Level(2).FontSize(18)
			ui.TextInput(c, &draft.name).FillWidth().Label("Prompt name (optional)").Disabled(saving).AutoFocus()
			ui.TextArea(c, &draft.text).FillWidth().Height(80).Label("Prompt text").Disabled(saving)
			ui.TextArea(c, &draft.negative).FillWidth().Height(64).Label("Negative prompt (optional)").Disabled(saving)
			if draft.errorText != "" {
				ui.Text(c, draft.errorText).Role(ui.RoleAlert).TextColor(c.Theme().Danger).Wrap()
			}
			if saving {
				ui.Text(c, "Attaching prompt…")
				return
			}
			submit := d.inspectorPromptCreateActionOnUI(owner, draft)
			ui.Row(c).Gap(8).Children(func() {
				if ui.Button(c, "Back to prompt library").Clicked() && d.promptLibrary.createDraft == draft {
					d.promptLibrary.createDraft = nil
				}
				if ui.Button(c, "Create and attach").Disabled(draft.text == "").Clicked() {
					submit()
				}
			})
		})
	})
}

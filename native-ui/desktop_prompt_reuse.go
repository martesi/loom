package nativeui

import (
	"errors"
	"log"

	"loom/internal/service"
)

func (d *Desktop) inspectorPromptReuseReadyOnUI(s *inspectorState) bool {
	return s != nil && d.inspector == s && len(s.records) == 1 && len(s.scope.ids) == 1 &&
		s.records[0].image.ID == s.scope.ids[0] && d.inspectorScopeCurrentOnUI(s.scope) && d.inspectorFileSelectionReadyOnUI()
}

func (d *Desktop) inspectorPromptUseActionOnUI(locale string) func(int64) {
	owner, session := d.promptLibrary.attachment, d.promptLibrary.session
	if !d.inspectorPromptPickerReadyOnUI(owner, session) || d.promptLibrary.createDraft != nil {
		return nil
	}
	return func(id int64) {
		// This callback belongs to one mounted picker and Inspector selection.
		if !d.inspectorPromptPickerReadyOnUI(owner, session) || d.promptLibrary.createDraft != nil ||
			id <= 0 || id != d.promptLibrary.selectedID {
			return
		}
		visible := filterLibraryPromptsLocale(d.promptLibrary.items, d.promptLibrary.query, locale)
		if _, found := findLibraryPrompt(visible, id); !found {
			return
		}
		d.writeInspectorPromptOnUI(owner, session, func(path string, original service.ImageInfo) error {
			return service.AttachPromptIfCurrent(path, original, id)
		})
	}
}

func (d *Desktop) inspectorPromptPickerReadyOnUI(owner *inspectorState, session uint64) bool {
	return d.promptLibrary.open && d.promptLibrary.session == session && d.promptLibrary.attachment == owner &&
		d.inspectorPromptReuseReadyOnUI(owner) && !owner.busy && !d.promptLibrary.loading
}

func (d *Desktop) writeInspectorPromptOnUI(owner *inspectorState, session uint64, write func(string, service.ImageInfo) error) {
	done := d.trackNoOwnerWork()
	if done == nil {
		return
	}
	owner.busy = true
	scope, original := owner.scope, owner.records[0].image
	go func() {
		defer done()
		writeErr := write(scope.path, original)
		records, readErr := readInspectorRecords(scope)
		d.dispatch(scope.generation, func() {
			d.finishInspectorPromptAttachOnUI(owner, session, records, errors.Join(writeErr, readErr))
		})
	}()
}

func (d *Desktop) finishInspectorPromptAttachOnUI(owner *inspectorState, session uint64, records []inspectorRecord, err error) {
	if d.workspace != nil && d.workspace.Repository.Path == owner.scope.path && len(records) == 1 {
		d.refreshInspectorMetadataOnUI(records)
	}
	owner.busy = false
	if !d.promptLibrary.open || d.promptLibrary.session != session || d.promptLibrary.attachment != owner ||
		!d.inspectorPromptReuseReadyOnUI(owner) {
		return
	}
	if err != nil {
		log.Printf("native prompt library failure operation=attach_prompt cause_type=%T", err)
		if errors.Is(err, service.ErrPromptAttachScopeChanged) {
			d.dismissPromptLibraryOnUI()
			d.closeInspectorOnUI()
			d.errorText = "The selected asset changed. Reopen Inspector."
		} else if draft := d.promptLibrary.createDraft; draft != nil {
			draft.errorText = "Could not create and attach the prompt. Try again."
		} else {
			d.promptLibrary.errorText = "Could not attach the prompt. Reload the library before retrying."
		}
		return
	}
	owner.records = records
	owner.resetPrompt()
	owner.message = "Prompt attached."
	d.dismissPromptLibraryOnUI()
}

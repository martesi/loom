package nativeui

import (
	"log"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

type promptLibraryState struct {
	open          bool
	repository    string
	query         string
	items         []LibraryPrompt
	selectedID    int64
	loading       bool
	errorText     string
	session       uint64
	revision      uint64
	nextRequestID uint64
	active        *promptLibraryRequest
	pending       *promptLibraryRequest
	attachment    *inspectorState
	createDraft   *promptCreateDraft
}

type promptLibraryRequest struct {
	id         uint64
	repository string
	generation uint64
	session    uint64
	revision   uint64
}

func (d *Desktop) openPromptLibrary() {
	d.runOnUI(d.openPromptLibraryOnUI)
}

func (d *Desktop) openPromptLibraryOnUI() {
	d.openPromptLibraryModeOnUI(nil)
}

func (d *Desktop) openPromptLibraryModeOnUI(attachment *inspectorState) {
	if d.closed || d.loading || d.workspace == nil || d.dispatcher == nil || d.promptLibrary.open ||
		attachment != nil && (!d.inspectorPromptReuseReadyOnUI(attachment) || attachment.busy || attachment.confirm) {
		return
	}
	d.promptLibrary.session++
	d.bumpPaletteContextOnUI()
	d.promptLibrary.open = true
	d.promptLibrary.attachment = attachment
	d.promptLibrary.repository = d.workspace.Repository.Path
	d.promptLibrary.query = ""
	d.promptLibrary.items = nil
	d.promptLibrary.selectedID = 0
	d.promptLibrary.loading = true
	d.promptLibrary.errorText = ""
	d.promptLibrary.pending = nil
	d.queuePromptLibraryLoadOnUI()
	d.deferUIEffect(d.dispatcher.Invalidate)
}

func (d *Desktop) queuePromptLibraryLoadOnUI() {
	if d.closed || !d.promptLibrary.open || d.workspace == nil || d.dispatcher == nil {
		return
	}
	d.stateMu.Lock()
	closed, generation := d.closed, d.generation
	d.stateMu.Unlock()
	if closed {
		return
	}

	d.promptLibrary.nextRequestID++
	d.promptLibrary.revision++
	d.promptLibrary.loading = true
	d.promptLibrary.errorText = ""
	request := &promptLibraryRequest{
		id:         d.promptLibrary.nextRequestID,
		repository: d.promptLibrary.repository,
		generation: generation,
		session:    d.promptLibrary.session,
		revision:   d.promptLibrary.revision,
	}
	if d.promptLibrary.active != nil {
		// The service cannot be canceled. Keep one active call and at most one
		// latest-wins pending request while an older dialog session drains.
		d.promptLibrary.pending = request
		return
	}
	d.startPromptLibraryLoadOnUI(request)
}

func (d *Desktop) startPromptLibraryLoadOnUI(request *promptLibraryRequest) {
	if request == nil || d.promptLibrary.active != nil || !d.promptLibraryRequestCurrentOnUI(request) {
		return
	}
	workDone := d.trackNoOwnerWork()
	if workDone == nil {
		return
	}
	dispatcher := d.dispatcher
	if dispatcher == nil {
		workDone()
		d.promptLibrary.loading = false
		d.promptLibrary.errorText = "Prompt library is unavailable in this window."
		return
	}
	d.promptLibrary.active = request
	d.deferUIEffect(dispatcher.Invalidate)

	go func() {
		defer workDone()
		prompts, err := d.listPromptLibrary(request.repository)
		if err != nil {
			log.Printf("native prompt library failure operation=list_prompts cause_type=%T: %v", err, err)
		}

		d.stateMu.Lock()
		closed, currentDispatcher := d.closed, d.dispatcher
		d.stateMu.Unlock()
		if closed || currentDispatcher == nil {
			return
		}
		currentDispatcher.Dispatch(func() {
			d.runOnUI(func() {
				d.finishPromptLibraryLoadOnUI(request, prompts, err)
			})
		})
	}()
}

func (d *Desktop) listPromptLibrary(repository string) ([]service.PromptInfo, error) {
	if d.promptLibraryList != nil {
		return d.promptLibraryList(repository)
	}
	return (&service.PromptService{}).ListPrompts(repository)
}

func (d *Desktop) finishPromptLibraryLoadOnUI(request *promptLibraryRequest, prompts []service.PromptInfo, err error) {
	if d.promptLibrary.active == nil || request == nil || d.promptLibrary.active.id != request.id {
		return
	}
	d.promptLibrary.active = nil

	pending := d.promptLibrary.pending
	d.promptLibrary.pending = nil
	if d.promptLibraryRequestCurrentOnUI(pending) {
		d.startPromptLibraryLoadOnUI(pending)
		return
	}
	if !d.promptLibraryRequestCurrentOnUI(request) {
		return
	}

	d.promptLibrary.loading = false
	if err != nil {
		d.promptLibrary.errorText = err.Error()
	} else {
		items := make([]LibraryPrompt, len(prompts))
		for i, prompt := range prompts {
			items[i] = LibraryPrompt{
				ID:         prompt.ID,
				Name:       prompt.Name,
				Text:       prompt.Text,
				Negative:   prompt.Negative,
				UsageCount: prompt.UsageCount,
			}
		}
		d.promptLibrary.items = items
		d.promptLibrary.errorText = ""
		if d.palettePendingPromptRecent {
			d.recordPaletteRecentOnUI("open-prompt-library")
			d.palettePendingPromptRecent = false
		}
		if _, selected := findLibraryPrompt(items, d.promptLibrary.selectedID); !selected {
			d.promptLibrary.selectedID = 0
		}
	}
	if d.dispatcher != nil {
		d.deferUIEffect(d.dispatcher.Invalidate)
	}
}

func (d *Desktop) promptLibraryRequestCurrentOnUI(request *promptLibraryRequest) bool {
	if request == nil || !d.promptLibrary.open || d.workspace == nil || d.closed ||
		request.repository != d.promptLibrary.repository ||
		request.repository != d.workspace.Repository.Path ||
		request.session != d.promptLibrary.session || request.revision != d.promptLibrary.revision {
		return false
	}
	d.stateMu.Lock()
	current := !d.closed && d.generation == request.generation
	d.stateMu.Unlock()
	return current
}

func (d *Desktop) retryPromptLibraryOnUI() {
	if !d.promptLibrary.open || d.closed {
		return
	}
	d.queuePromptLibraryLoadOnUI()
	if d.dispatcher != nil {
		d.deferUIEffect(d.dispatcher.Invalidate)
	}
}

func (d *Desktop) dismissPromptLibraryOnUI() {
	if !d.promptLibrary.open {
		return
	}
	d.promptLibrary.open = false
	d.promptLibrary.attachment = nil
	d.promptLibrary.createDraft = nil
	d.bumpPaletteContextOnUI()
	d.palettePendingPromptRecent = false
	d.promptLibrary.repository = ""
	d.promptLibrary.query = ""
	d.promptLibrary.items = nil
	d.promptLibrary.selectedID = 0
	d.promptLibrary.loading = false
	d.promptLibrary.errorText = ""
	d.promptLibrary.session++
	d.promptLibrary.revision++
	d.promptLibrary.pending = nil
	if !d.closed && d.dispatcher != nil {
		d.deferUIEffect(d.dispatcher.Invalidate)
	}
}

func (d *Desktop) renderPromptLibrary() {
	c := ui.Current()
	attachment := d.promptLibrary.attachment
	if attachment != nil && !d.inspectorPromptReuseReadyOnUI(attachment) {
		d.dismissPromptLibraryOnUI()
	}
	open := ui.NewSignal(d.promptLibrary.open)
	saving := d.promptLibrary.open && attachment != nil && attachment.busy
	// TODO(mygo 1.0): ui.Modal takes a signal in 1.0, not a pointer: keep open in a *ui.Signal and pass it
	// TODO(mygo 1.0): ui.Modal is gone: use ui.Dialog(open, func(panel ui.Element) { … })
	ui.Dialog(open, func(panel ui.Element) {
		panel.Label("Prompt library")
		// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
		size := c.Size().Get()
		width, height := size.Width, size.Height
		contentWidth := min(float32(700), max(float32(0), width-32))
		contentHeight := min(float32(640), max(float32(0), height-32))
		// TODO(mygo 1.0): .Width(contentWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .MaxWidth(contentWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MaxWidth(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .MaxHeight(contentHeight) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MaxHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(s.Width(contentWidth), s.MaxWidth(contentWidth), s.MaxHeight(contentHeight), s.Background(s.Palette.
			Surface)).Children(func() {
			if draft := d.promptLibrary.createDraft; draft != nil {
				d.renderPromptCreate(attachment, draft, saving, contentHeight)
				return
			}
			actions := PromptLibraryActions{
				Search: func(query string) { d.promptLibrary.query = query },
				Select: func(id int64) { d.promptLibrary.selectedID = id },
				Retry:  d.retryPromptLibraryOnUI,
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if saving {
				ui.Text("Attaching prompt…").Style(s.Padding(8, 20))
			} else {
				actions.Use = d.inspectorPromptUseActionOnUI(c.Locale())
				owner, session := attachment, d.promptLibrary.session
				if d.inspectorPromptPickerReadyOnUI(owner, session) {
					actions.Create = func() {
						if d.inspectorPromptPickerReadyOnUI(owner, session) && d.promptLibrary.createDraft == nil {
							d.promptLibrary.createDraft = &promptCreateDraft{}
						}
					}
				}
				actions.Close = func() {
					open.Set(false)
				}
			}
			PromptLibrary(PromptLibraryData{
				Items:           d.promptLibrary.items,
				Query:           d.promptLibrary.query,
				SelectedID:      d.promptLibrary.selectedID,
				Loading:         d.promptLibrary.loading,
				Error:           d.promptLibrary.errorText,
				AutoFocusSearch: true,
			}, actions)()
		})
	})
	// TODO(mygo 1.0): Dismissed() is gone: overlays close by their open signal
	d.watchDialogClose(open, func() bool { return attachment == nil || !attachment.busy }, func() {
		if d.promptLibrary.open {
			d.dismissPromptLibraryOnUI()
			if attachment == nil {
				d.restorePromptLibraryFocusOnUI()
			}
		}
	})
}

func (d *Desktop) restorePromptLibraryFocusOnUI() {
	if d.promptLibraryReturnToCommand {
		d.commandButtonFocus.Focus()
	} else {
		d.pageFocus.Focus()
	}
	d.promptLibraryReturnToCommand = false
}

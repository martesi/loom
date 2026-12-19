package nativeui

import (
	"context"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/service"
)

type nativeFileBatch struct {
	service.FileBatchProgress
	cancel    context.CancelFunc
	canceling bool
}

func (d *Desktop) beginNativeFileBatchOnUI(phase string, total int) (context.Context, *nativeFileBatch) {
	ctx, cancel := context.WithCancel(context.Background())
	job := &nativeFileBatch{FileBatchProgress: service.FileBatchProgress{Phase: phase, Total: total}, cancel: cancel}
	d.nativeFileBatch = job
	if d.dispatcher != nil {
		d.deferUIEffect(d.dispatcher.Invalidate)
	}
	return ctx, job
}

func (d *Desktop) finishNativeFileBatchOnUI(job *nativeFileBatch) {
	job.cancel()
	if d.nativeFileBatch == job {
		d.nativeFileBatch = nil
	}
	if d.dispatcher != nil {
		d.deferUIEffect(d.dispatcher.Invalidate)
	}
}

func (d *Desktop) fileBatchReporter(job *nativeFileBatch) func(service.FileBatchProgress) {
	dispatcher := d.dispatcher
	if dispatcher == nil {
		return nil
	}
	return func(progress service.FileBatchProgress) {
		// Do not enqueue one native event per path on a large selection.
		if progress.Done%32 != 0 && progress.Done != progress.Total {
			return
		}
		dispatcher.Dispatch(func() {
			d.runOnUI(func() {
				if !d.closed && d.nativeFileBatch == job && !job.canceling {
					job.FileBatchProgress = progress
					d.deferUIEffect(dispatcher.Invalidate)
				}
			})
		})
	}
}

func (d *Desktop) startFileBatchImportOnUI(repository repoapp.Repository, result nativeMediaImportResult, total int, run func(context.Context, func(service.FileBatchProgress)) ([]int64, error)) {
	if d.closed || d.nativeFileBatch != nil || d.modeCommandID != 0 || d.workspace == nil || d.workspace.Canvas == nil {
		return
	}
	ctx, job := d.beginNativeFileBatchOnUI("Checking", total)
	dispatcher := d.dispatcher
	report := d.fileBatchReporter(job)
	generation := d.generation
	d.startNativeMediaImportToOnUI(repository, result, func(navigation context.Context) ([]int64, error) {
		stop := context.AfterFunc(navigation, job.cancel)
		defer stop()
		defer func() {
			if dispatcher != nil {
				dispatcher.Dispatch(func() { d.runOnUI(func() { d.finishNativeFileBatchOnUI(job) }) })
			}
		}()
		if err := navigation.Err(); err != nil {
			return nil, err
		}
		return run(ctx, report)
	})
	if dispatcher == nil || d.generation == generation {
		d.finishNativeFileBatchOnUI(job)
	}
}

type nativeFileBatchView struct {
	job       *nativeFileBatch
	progress  service.FileBatchProgress
	canceling bool
}

func (d *Desktop) nativeFileBatchViewOnUI() nativeFileBatchView {
	if job := d.nativeFileBatch; job != nil {
		return nativeFileBatchView{job, job.FileBatchProgress, job.canceling}
	}
	return nativeFileBatchView{}
}

func (d *Desktop) renderNativeFileBatch(view nativeFileBatchView) {
	if view.job == nil {
		return
	}
	ui.Row().Key("native-file-batch").Style(s.Position(s.Absolute), s.Right(16), s.Top(84), s.ZIndex(31), s.Gap(12), s.Padding(10, 12), s.Align(s.Center), s.Radius(6), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.TextMuted)).Children(func() {
		if view.canceling {
			ui.Text("Cancelling…").Role(ui.RoleStatus)
		} else {
			ui.Textf("%s %d / %d files", view.progress.Phase, view.progress.Done, view.progress.Total).Role(ui.RoleStatus)
		}
		ui.Button("Cancel").Label("Cancel file operation").Disabled(view.canceling).OnClick(func() {
			d.runOnUI(func() {
				job := view.job
				if d.nativeFileBatch != job {
					return
				}
				job.canceling = true
				d.deferUIEffect(job.cancel)
				if d.dispatcher != nil {
					d.deferUIEffect(d.dispatcher.Invalidate)
				}
			})
		})
	})
}

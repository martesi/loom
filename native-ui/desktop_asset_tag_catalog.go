package nativeui

import (
	"context"
	"time"

	"loom/internal/service"
)

const assetTagSlowDelay = 350 * time.Millisecond

type assetTagCatalogRequest struct {
	active, current []service.LibraryRow
	separate        bool
	ctx             context.Context
	cancel          context.CancelFunc
	timer           *time.Timer
	slow            bool
}

// These checks choose a fast path, not an admission limit: larger snapshots
// use the worker and still produce every choice.
func smallAssetTagSnapshot(rows []service.LibraryRow) bool {
	if len(rows) > 128 {
		return false
	}
	tags, bytes := 0, 0
	for _, row := range rows {
		tags += len(row.Tags)
		if tags > 128 {
			return false
		}
		for _, name := range row.Tags {
			if len(name) > 16*1024-bytes {
				return false
			}
			bytes += len(name)
		}
	}
	return true
}

func (d *Desktop) cancelAssetTagCatalogOnUI() {
	if req := d.assetTagCatalogRequest; req != nil {
		req.cancel()
		req.timer.Stop()
		d.assetTagCatalogRequest = nil
	}
}

func (d *Desktop) requestAssetTagCatalogOnUI() {
	d.cancelAssetTagCatalogOnUI()
	if d.workspace == nil || d.closed {
		return
	}
	active := d.workspace.Assets
	current := d.workspace.assetSnapshot(d.assetStatus)
	separate := d.assetStatus != assetStatusActive
	if smallAssetTagSnapshot(active) && (!separate || smallAssetTagSnapshot(current)) {
		a := buildAssetTagFilterCatalog(active)
		b := a
		if separate {
			b = buildAssetTagFilterCatalog(current)
		}
		d.installAssetTagCatalogOnUI(a, b)
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	req := &assetTagCatalogRequest{active: active, current: current, separate: separate, ctx: ctx, cancel: cancel}
	req.timer = time.AfterFunc(assetTagSlowDelay, func() {
		d.runOnUI(func() {
			if !d.closed && d.assetTagCatalogRequest == req {
				req.slow = true
			}
		})
	})
	d.assetTagCatalogRequest = req
	d.startAssetTagCatalogOnUI()
}

func (d *Desktop) startAssetTagCatalogOnUI() {
	req := d.assetTagCatalogRequest
	if req == nil || d.assetTagCatalogWorker {
		return
	}
	done := d.trackNoOwnerWork()
	if done == nil {
		return
	}
	d.assetTagCatalogWorker = true
	dispatcher := d.dispatcher
	go func() {
		defer done()
		active := collectAssetTagFilterCatalog(req.ctx, req.active)
		current := active
		if req.separate && req.ctx.Err() == nil {
			current = collectAssetTagFilterCatalog(req.ctx, req.current)
		}
		finish := func() {
			d.runOnUI(func() {
				d.assetTagCatalogWorker = false
				if d.closed {
					return
				}
				if d.assetTagCatalogRequest == req {
					d.cancelAssetTagCatalogOnUI()
					d.installAssetTagCatalogOnUI(active, current)
				}
				d.startAssetTagCatalogOnUI()
			})
		}
		if dispatcher != nil {
			dispatcher.Dispatch(finish)
		} else {
			finish()
		}
	}()
}

func (d *Desktop) installAssetTagCatalogOnUI(active, current assetTagFilterCatalog) {
	d.tagFilterKey = carryArchiveTagFilterKey(d.tagFilterCatalog, active, d.tagFilterKey)
	d.assetTagFilterKey = carryArchiveTagFilterKey(d.assetTagFilterCatalog, current, d.assetTagFilterKey)
	d.tagFilterCatalog, d.assetTagFilterCatalog = active, current
	d.assetTagCatalogRevision++
}

var assetTagSlowNotice = repositoryFocusNotice{title: "Loading tag filters", detail: "This can take a moment. You can keep using Assets."}

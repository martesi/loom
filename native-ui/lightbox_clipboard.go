package nativeui

import (
	"bytes"
	"image/png"
	"log"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
)

type lightboxClipboard struct {
	writePNG func([]byte) error
	pending  bool
}

func writeLightboxPNG(data []byte) error {
	return mygo.Clipboard.Write(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, data))))
}

func (d *Desktop) canCopyLightboxPreviewOnUI(s *lightboxState) bool {
	return !d.closed && !d.loading && d.lightbox == s && d.workspace == s.repository &&
		d.dispatcher != nil && d.lightboxClipboard.writePNG != nil && !d.lightboxClipboard.pending &&
		s.bitmap != nil && s.copySource != nil
}

func (d *Desktop) copyLightboxPreviewOnUI(s *lightboxState) {
	if !d.canCopyLightboxPreviewOnUI(s) {
		return
	}
	done := d.trackNoOwnerWork()
	if done == nil {
		return
	}

	bitmap, source := s.bitmap, s.copySource
	generation, version := d.generation, d.assetStatusVersion
	dispatcher, writePNG := d.dispatcher, d.lightboxClipboard.writePNG
	d.lightboxClipboard.pending = true
	s.copyStatus = "Copying preview…"

	current := func() bool {
		return d.isCurrent(generation) && !d.loading && d.lightbox == s && d.workspace == s.repository &&
			d.assetStatusVersion == version && s.bitmap == bitmap
	}
	go func() {
		defer done()
		var data bytes.Buffer
		err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&data, source)
		dispatcher.Dispatch(func() {
			var ready bool
			d.runOnUI(func() { ready = current() })
			if ready && err == nil {
				// Native clipboard ownership can re-enter Desktop. Publish only
				// after checking the slide and outside the UI boundary.
				err = writePNG(data.Bytes())
			}
			d.runOnUI(func() {
				d.lightboxClipboard.pending = false
				if current() {
					if err == nil {
						s.copyStatus = "Preview copied."
					} else {
						log.Printf("native lightbox clipboard stage=copy cause_type=%T", err)
						s.copyStatus = "Could not copy the preview. Try saving the original."
					}
				} else if d.lightbox == s {
					s.copyStatus = ""
				}
				if !d.closed {
					d.deferUIEffect(dispatcher.Invalidate)
				}
			})
		})
	}()
}

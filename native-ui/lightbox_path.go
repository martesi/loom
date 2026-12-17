package nativeui

import (
	"context"
	"fmt"
	"log"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

type lightboxFileCheck struct{ cancel context.CancelFunc }

func (s *lightboxState) stopFileCheck() {
	if s.fileCheck != nil {
		s.fileCheck.cancel()
		s.fileCheck = nil
	}
}

func validNativeAssetFilePath(a service.LibraryRow) bool {
	return a.ID > 0 && !a.Missing && !a.Trashed && filepath.IsAbs(a.FilePath)
}

// Both actions use the same registered, non-symlink path as Inspector,
// never a thumbnail, URI or web-export destination.
func (d *Desktop) lightboxFileOnUI(s *lightboxState, c *ui.Context, reveal bool) {
	if d.lightbox != s || s.viewOnly || d.closed || d.loading || d.workspace != s.repository || s.fileCheck != nil || d.dispatcher == nil {
		return
	}
	asset, ok := s.asset(s.position.id)
	if !ok || !validNativeAssetFilePath(asset) {
		return
	}
	done := d.trackNoOwnerWork()
	if done == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	req := &lightboxFileCheck{cancel}
	s.fileCheck = req
	repo, gen, version := s.repository.Repository.Path, d.generation, d.assetStatusVersion
	s.copyStatus = ""
	finish := func(err error, copyFailureReason string) {
		if s.fileCheck != req {
			return
		}
		s.stopFileCheck()
		switch {
		case err != nil && reveal:
			s.originalNotice = ""
			s.revealFailed = true
			s.revealNotice = (revealErrorNotice{reason: revealFailureReason(err), trigger: s.revealTrigger}).newOccurrence()
			log.Printf("native lightbox reveal failed image_id=%d cause=%T category=%s", asset.ID, err, classifyPreviewError(err))
		case err != nil:
			s.originalNotice = ""
			s.revealNotice = (revealErrorNotice{
				title: copyPathErrorTitle, reason: copyFailureReason, trigger: s.copyTrigger,
			}).newOccurrence()
			log.Printf("native lightbox copy path failed image_id=%d cause=%T category=%s", asset.ID, err, classifyPreviewError(err))
		default:
			if reveal {
				if s.revealNotice.content().title == revealErrorTitle {
					s.revealNotice = revealErrorNotice{}
					s.revealFailed = false
				}
				return
			}
			if s.revealNotice.title == copyPathErrorTitle {
				s.revealNotice = revealErrorNotice{}
			}
			if !s.revealNotice.visible() {
				s.copyStatus = "File path copied."
			}
		}
	}
	go func() {
		defer done()
		err := service.CheckAssetFileLocation(ctx, repo, asset.ID, asset.FilePath)
		d.dispatch(gen, func() {
			if d.lightbox != s || s.fileCheck != req {
				return
			}
			if d.loading || d.workspace != s.repository || version != d.assetStatusVersion {
				s.stopFileCheck()
				return
			}
			if err != nil {
				finish(err, copyPathSourceReason)
				return
			}
			if !reveal {
				d.deferUIEffect(func() {
					c.WriteClipboardThen(asset.FilePath, func(e error) { d.runOnUI(func() { finish(e, copyPathWriteReason) }) })
				})
				return
			}
			next := d.trackNoOwnerWork()
			if next == nil {
				s.stopFileCheck()
				return
			}
			go func() {
				defer next()
				if ctx.Err() != nil {
					return
				}
				e := service.RevealInFileManager(asset.FilePath)
				d.dispatch(gen, func() { finish(e, "") })
			}()
		})
	}()
}

func lightboxSubtitle(asset service.LibraryRow) string {
	var parts []string
	if asset.Width > 0 && asset.Height > 0 {
		parts = append(parts, fmt.Sprintf("%d × %d", asset.Width, asset.Height))
	}
	if ext := strings.TrimPrefix(filepath.Ext(asset.FileName), "."); ext != "" {
		parts = append(parts, strings.ToUpper(ext))
	}
	if n := asset.FileSize; n > 0 {
		switch {
		case n >= 1e6:
			parts = append(parts, fmt.Sprintf("%.1f MB", float64(n)/1e6))
		case n >= 1000:
			parts = append(parts, fmt.Sprintf("%.1f kB", float64(n)/1000))
		default:
			parts = append(parts, fmt.Sprintf("%d B", n))
		}
	}
	return strings.Join(parts, " · ")
}

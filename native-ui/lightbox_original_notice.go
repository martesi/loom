package nativeui

import (
	"log"
	"time"

	"loom/internal/service"
)

const (
	lightboxOriginalErrorTitle = "Couldn’t load original"
	lightboxOpenErrorTitle     = "Couldn’t open preview"
	lightboxOriginalNoticeGap  = 3 * time.Second
)

type lightboxFailureNotice struct {
	key  lightboxFailureNoticeKey
	when time.Time
}

type lightboxFailureNoticeKey struct {
	source     lightboxPreviewSource
	generation uint64
	imageID    int64
	reason     string
	fallback   bool
}

func (d *Desktop) reportLightboxOriginalFailure(s *lightboxState, identity previewIdentity, result service.PreviewResult, err error, state previewViewKind) {
	if identity.isVideo || identity.lightboxSource.path == "" {
		return
	}
	fallback := state == previewViewReady && result.Image != nil
	s.originalUnavailable = !fallback
	reason := string(result.OriginalIssue)
	if result.ThumbnailOnly && reason == "" {
		reason = string(service.LightboxOriginalRead)
	}
	if fallback && reason == "" {
		// A newly successful original permits a later failure to surface,
		// even if both requests used the same catalog snapshot.
		if d.lastLightboxFailure.key.source == identity.lightboxSource {
			d.lastLightboxFailure = lightboxFailureNotice{}
		}
		s.originalNotice = ""
		return
	}
	if reason == "" {
		switch state {
		case previewViewUnsupported:
			reason = "platform_unsupported"
		case previewViewBusy:
			reason = "busy"
		default:
			switch classifyPreviewError(err) {
			case previewErrorMissing:
				reason = string(service.LightboxOriginalMissing)
			case previewErrorPermission:
				reason = string(service.LightboxOriginalPermission)
			case previewErrorDeadline:
				reason = string(service.LightboxOriginalDeadline)
			default:
				reason = string(service.LightboxOriginalRead)
			}
		}
	}
	if s.reportedRequest == identity.requestID {
		return
	}
	s.reportedRequest = identity.requestID
	key := lightboxFailureNoticeKey{identity.lightboxSource, d.generation, identity.imageID, reason, fallback}
	now := time.Now()
	if key == d.lastLightboxFailure.key && now.Sub(d.lastLightboxFailure.when) < lightboxOriginalNoticeGap {
		return
	}
	d.lastLightboxFailure = lightboxFailureNotice{key, now}
	// Reveal is a later explicit action; its error supersedes any still-opening
	// original notice, even if the user already dismissed the Reveal alert.
	if !s.revealFailed {
		s.originalNotice = lightboxOriginalFailureMessage(reason, fallback)
	}
	log.Printf("native lightbox original failed request_id=%d version=%d image_id=%d reason=%s fallback=%t linked_thumbnail=%t cleanup=%t category=%s",
		identity.requestID, identity.version, identity.imageID, reason, fallback, result.ThumbnailOnly, result.CleanupFailed, classifyPreviewError(err))
}

func lightboxOriginalFailureMessage(reason string, fallback bool) string {
	var detail string
	switch reason {
	case string(service.LightboxOriginalFormat):
		detail = "Full-size viewing is unavailable for this image format."
	case string(service.LightboxOriginalByteLimit):
		detail = "The original exceeds the file-size limit."
	case string(service.LightboxOriginalDecode):
		detail = "The original couldn’t be decoded."
	case string(service.LightboxOriginalChanged):
		detail = "The original changed or could not be verified. Rescan the repository and reopen it."
	case string(service.LightboxOriginalMissing):
		detail = "Check that the original file is still available, then reopen it."
	case string(service.LightboxOriginalPermission):
		detail = "Loom can’t read the original file. Check its permissions."
	case string(service.LightboxOriginalDeadline), "busy":
		detail = "Loom could not finish reading the original. Close and reopen to retry."
	case "platform_unsupported":
		detail = "Full-size viewing is unavailable on this platform."
	default:
		detail = "The original could not be read. Check the file and reopen it."
	}
	if fallback {
		return "Showing a thumbnail. " + detail
	}
	return detail
}

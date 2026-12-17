package nativeui

import (
	"log"

	"loom/internal/service"
)

const (
	lightboxOriginalErrorTitle = "Couldn’t load original"
	lightboxOpenErrorTitle     = "Couldn’t open preview"
)

func (s *lightboxState) reportOriginalFailure(identity previewIdentity, result service.PreviewResult, err error, state previewViewKind) {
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
	// Deduplicate callbacks, never distinct user attempts for this slide.
	if s.reportedRequest == identity.requestID {
		return
	}
	s.reportedRequest = identity.requestID
	// Reveal is a later explicit action; its error supersedes any still-opening
	// original notice, even if the user already dismissed the Reveal alert.
	if !s.revealFailed {
		s.originalNotice = lightboxOriginalFailureMessage(reason, fallback)
	}
	log.Printf("native lightbox original failed request_id=%d version=%d image_id=%d reason=%s fallback=%t linked_thumbnail=%t cleanup=%t category=%s %s returned_error=%s",
		identity.requestID, identity.version, identity.imageID, reason, fallback, result.ThumbnailOnly, result.CleanupFailed, classifyPreviewError(err), result.Diagnostic, previewDiagnosticError(err))
}

func lightboxOriginalFailureMessage(reason string, fallback bool) string {
	var detail string
	switch reason {
	case string(service.LightboxOriginalFormat):
		detail = "Full-size viewing is unavailable for this image format."
	case string(service.LightboxOriginalByteLimit):
		detail = "The original exceeds the file-size limit."
	case string(service.LightboxOriginalMemoryLimit):
		detail = "Full-resolution decoding exceeds the available image memory budget."
	case string(service.LightboxOriginalAVIFLayout):
		detail = "This AVIF layout cannot use the larger full-resolution decoder."
	case string(service.LightboxOriginalColorProfile):
		detail = "Full-resolution viewing cannot preserve this color profile."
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

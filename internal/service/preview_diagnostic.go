package service

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"path/filepath"
	"strings"

	"github.com/gen2brain/gav1d/avif"
	"golang.org/x/image/webp"

	"loom/internal/media"
)

// PreviewDiagnostic carries only fixed vocabulary. It is for developer logs,
// not a user-facing message or a substitute for PreviewOutcome.
type PreviewDiagnostic struct {
	stage, decoder, cause     string
	width, height, pixelLimit int
}

func (d PreviewDiagnostic) Present() bool { return d.stage != "" }

func (d PreviewDiagnostic) String() string {
	if d.stage == "" {
		return "stage=lookup decoder=none cause=unspecified"
	}
	text := "stage=" + d.stage + " decoder=" + d.decoder + " cause=" + d.cause
	if d.width > 0 && d.height > 0 {
		text += fmt.Sprintf(" width=%d height=%d pixel_limit=%d", d.width, d.height, d.pixelLimit)
	}
	return text
}

func previewDiagnosticCodec(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg":
		return "jpeg"
	case ".png":
		return "png"
	case ".avif":
		return "avif"
	case ".webp":
		return "webp"
	case ".gif":
		return "gif"
	default:
		return "none"
	}
}

func originalPreviewDiagnostic(issue LightboxOriginalIssue, path string) PreviewDiagnostic {
	d := PreviewDiagnostic{stage: "original_source", decoder: "none", cause: "read"}
	switch issue {
	case LightboxOriginalDecode:
		d = PreviewDiagnostic{stage: "original_decode", decoder: previewDiagnosticCodec(path), cause: "decoder_rejected"}
	case LightboxOriginalFormat, LightboxOriginalByteLimit, LightboxOriginalMemoryLimit:
		d = PreviewDiagnostic{stage: "original_admission", decoder: "none", cause: string(issue)}
	case LightboxOriginalChanged, LightboxOriginalMissing, LightboxOriginalPermission, LightboxOriginalDeadline:
		d.cause = string(issue)
	}
	return d
}

// A selected decode failure carries its fixed diagnostic through a successful
// fallback without changing the user-visible issue or keeping source bytes.
type previewOriginalDecodeError struct{ detail PreviewDiagnostic }

func (e previewOriginalDecodeError) Error() string { return string(LightboxOriginalDecode) }
func (e previewOriginalDecodeError) Unwrap() error { return LightboxOriginalDecode }

func previewOriginalFailureDetail(issue LightboxOriginalIssue, err error, path string) PreviewDiagnostic {
	var decoded previewOriginalDecodeError
	if errors.As(err, &decoded) {
		return decoded.detail
	}
	return originalPreviewDiagnostic(issue, path)
}

func selectedOriginalDecodeFailure(path string, data []byte) error {
	d := PreviewDiagnostic{stage: "original_decode", decoder: previewDiagnosticCodec(path), cause: "decoder_rejected"}
	reader := bytes.NewReader(data)
	limit := lightboxOriginalPixelBudget(data)
	var config func(io.Reader) (image.Config, error)
	switch d.decoder {
	case "avif":
		config = avif.DecodeConfig
	case "gif":
		config = gif.DecodeConfig
	case "jpeg":
		config = jpeg.DecodeConfig
	case "png":
		config = png.DecodeConfig
	case "webp":
		config = webp.DecodeConfig
	}
	if config != nil {
		c, err := config(reader)
		if err == nil && c.Width > 0 && c.Height > 0 {
			fits := c.Width <= limit/c.Height
			if d.decoder == "jpeg" {
				fits = jpegFrameWithinSelectedBudget(c.Width, c.Height, limit)
			}
			if !fits {
				d.cause = string(LightboxOriginalMemoryLimit)
				d.width, d.height, d.pixelLimit = c.Width, c.Height, limit
				return errors.Join(LightboxOriginalMemoryLimit, previewOriginalDecodeError{d})
			}
			if d.decoder == "avif" && !media.SelectedAVIFSupportsExpandedBudget(data, c.Width, c.Height) {
				d.cause = string(LightboxOriginalAVIFLayout)
				return errors.Join(LightboxOriginalAVIFLayout, previewOriginalDecodeError{d})
			}
			if d.decoder == "jpeg" {
				if _, rejectedProfile := selectedPortableJPEGColor(data, c.Width, c.Height); rejectedProfile {
					d.cause = string(LightboxOriginalColorProfile)
					return errors.Join(LightboxOriginalColorProfile, previewOriginalDecodeError{d})
				}
			}
		}
	}
	return previewOriginalDecodeError{d}
}

func nativeDecodeFailure(stage, path string, data []byte) PreviewDiagnostic {
	d := PreviewDiagnostic{stage: stage, decoder: previewDiagnosticCodec(path), cause: "decoder_rejected"}
	switch d.decoder {
	case "jpeg":
		c, err := jpeg.DecodeConfig(bytes.NewReader(data))
		if err == nil && c.Width > 0 && c.Height > 0 {
			d.width, d.height, d.pixelLimit = c.Width, c.Height, maxPreviewAxis*maxPreviewAxis
			switch {
			case c.Width > maxPreviewAxis || c.Height > maxPreviewAxis:
				d.cause = "portable_axis_limit"
			case (stage == "linked_decode" || c.Width > lightboxSelectedStillPixelLimit/c.Height) && !unprofiledJPEG(data):
				d.cause = "jpeg_marker_or_profile"
			}
		}
	case "webp":
		if len(data) > 20 && string(data[12:16]) == "VP8X" && data[20]&0x20 != 0 && stage == "linked_decode" && !webpHasKnownSRGBProfile(data) {
			d.cause = "icc_profile"
		}
	}
	return d
}

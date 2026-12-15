//go:build !linux && !windows

package nativeui

import "loom/internal/service"

func lightboxPlatformJPEG() service.OriginalJPEGDecoder { return nil }

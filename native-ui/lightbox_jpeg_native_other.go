//go:build !windows

package nativeui

import "loom/internal/service"

func lightboxPlatformJPEG() service.OriginalJPEGDecoder { return nil }

//go:build !windows && !linux

package nativeui

import "loom/internal/service"

func lightboxPlatformJPEG() service.OriginalJPEGDecoder { return nil }

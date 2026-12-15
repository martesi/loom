//go:build !linux

package nativeui

import "loom/internal/service"

func lightboxPlatformJPEG() service.OriginalJPEGDecoder { return nil }

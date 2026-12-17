//go:build !linux && !windows

package nativeui

import "loom/internal/service"

func canvasPlatformJPEG() service.CanvasJPEGDecoder { return nil }

func canvasPlatformJPEGTiles() service.CanvasJPEGTilesDecoder { return nil }

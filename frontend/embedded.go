package frontend

import "embed"

// Assets is the built frontend shipped with desktop binaries.
//
//go:embed all:dist
var Assets embed.FS

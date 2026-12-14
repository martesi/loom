package nativeui

import (
	_ "embed"

	"github.com/egoist/mygo/ui"
)

// landingMarkSVG is a byte-for-byte mirror of build/appicon.icon/Assets/loom-mark.svg.
// TestLandingMarkEmbeddingTracksPackageSVG guards against source drift.
//
//go:embed assets/loom-mark.svg
var landingMarkSVG []byte

var landingMark = ui.MustParseSVG(landingMarkSVG)

const (
	landingWelcomeMarkSize  = 56
	landingHeaderMarkSize   = 26
	landingRepoMarkSize     = 38
	landingHeaderBrandGap   = 10
	landingHeaderActionGap  = 8
	landingRecentMarkRadius = 7
)

package media

import (
	"slices"
	"testing"
)

func TestPreviewPNGRemovesFFReportEnvironment(t *testing.T) {
	env := []string{"PATH=ffmpeg-bin", "ffreport=file=first.log", "FFREPORT=file=second.log", "FfRePoRt=file=third.log", "FFREPORT_OTHER=keep"}
	if got, want := previewPNGEnv(env), []string{"PATH=ffmpeg-bin", "FFREPORT_OTHER=keep"}; !slices.Equal(got, want) {
		t.Fatalf("preview child environment: %q, want %q", got, want)
	}
}

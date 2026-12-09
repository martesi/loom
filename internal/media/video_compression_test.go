package media

import (
	"errors"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestVideoReplacementRejectsExtraAudioTracks(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("FFmpeg is needed for a real multi-track fixture")
	}
	path := filepath.Join(t.TempDir(), "multiple-tracks.mp4")
	cmd := exec.CommandContext(t.Context(), "ffmpeg", "-v", "error", "-f", "lavfi",
		"-i", "color=c=red:s=32x24:d=0.25", "-f", "lavfi", "-i", "sine=duration=0.25",
		"-map", "0:v", "-map", "1:a", "-map", "1:a", "-c:v", "mpeg4", "-c:a", "aac", path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("seed video: %v %s", err, out)
	}
	if err := CheckVideoReplacement(t.Context(), path); !errors.Is(err, ErrNonPrimaryVideoStreams) {
		t.Fatalf("replacement did not reject the additional audio stream: %v", err)
	}
}

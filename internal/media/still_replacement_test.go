package media

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestStillReplacementRejectsAnimationByContent(t *testing.T) {
	for _, tc := range []struct{ name, contents string }{
		{"PNG animation chunk", "\x89PNG\r\n\x1a\n\x00\x00\x00\x00acTL\x00\x00\x00\x00"},
		{"WebP animation flag", "RIFF\x0e\x00\x00\x00WEBPVP8X\x01\x00\x00\x00\x02\x00"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Misleading extensions must not skip the container check.
			path := filepath.Join(t.TempDir(), "image.jpg")
			if err := os.WriteFile(path, []byte(tc.contents), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := CheckStillReplacement(t.Context(), path); !errors.Is(err, ErrAnimatedStillReplacement) {
				t.Fatalf("animation guard error = %v", err)
			}
		})
	}
}

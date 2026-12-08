package service

import (
	"path/filepath"
	"testing"
)

func TestResolveDroppedMediaRejectsRedirectedAuthority(t *testing.T) {
	local := filepath.Join(t.TempDir(), "local media.png")
	if err := validateDroppedMediaPath(local); err != nil {
		t.Fatalf("local-looking drop did not pass intake: %v", err)
	}
	resolver := func(target string) func(string) (string, error) {
		return func(got string) (string, error) {
			if got != local {
				t.Fatalf("resolver got %q, want %q", got, local)
			}
			// Simulate a redirected ancestor; never resolve or open a share.
			return target, nil
		}
	}
	for _, path := range []string{"//remote.invalid/share/media.png", `\\remote.invalid\share\media.png`, `\\?\UNC\remote.invalid\share\media.png`} {
		if got, err := resolveDroppedMediaPath(local, resolver(path)); err == nil || got != "" {
			t.Errorf("resolution accepted a network authority: %q (%v)", got, err)
		}
	}
	if got, err := resolveDroppedMediaPath(local, resolver(local)); err != nil || got != local {
		t.Fatalf("resolution rejected a local target: %q (%v)", got, err)
	}
}

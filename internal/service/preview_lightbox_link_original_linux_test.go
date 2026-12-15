package service

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestLightboxLinksRejectCyclicBrokenAndSpecialTargets(t *testing.T) {
	for _, test := range []string{"cycle", "broken", "directory", "fifo"} {
		t.Run(test, func(t *testing.T) {
			session, row, link, target := linkedLightboxTestSource(t)
			other := filepath.Join(filepath.Dir(target), "other")
			switch test {
			case "cycle":
				other = link
			case "directory":
				if err := os.Mkdir(other, 0700); err != nil {
					_ = session.CloseError()
					t.Fatal(err)
				}
			case "fifo":
				if err := unix.Mkfifo(other, 0600); err != nil {
					_ = session.CloseError()
					t.Fatal(err)
				}
			}
			if err := os.Remove(link); err != nil {
				_ = session.CloseError()
				t.Fatal(err)
			}
			if err := os.Symlink(other, link); err != nil {
				_ = session.CloseError()
				t.Fatal(err)
			}
			done := make(chan PreviewResult, 1)
			ctx := t.Context()
			go func() {
				result, _ := session.LookupLightboxRendition(ctx, PreviewRequest{ImageID: row.ID, Tier: 640},
					link, row.SourceRevision, row.SourceFingerprint)
				done <- result
			}()
			select {
			case result := <-done:
				if err := session.CloseError(); err != nil {
					t.Fatal(err)
				}
				if result.Image != nil || result.ViewOnly {
					t.Fatalf("%s yielded original display pixels", test)
				}
			case <-time.After(2 * time.Second):
				t.Fatalf("%s blocked a selected Lightbox read", test)
			}
		})
	}
}

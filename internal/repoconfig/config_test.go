package repoconfig

import (
	"fmt"
	"path/filepath"
	"sync"
	"testing"
)

func TestTouchRecentSerializesConcurrentUpdates(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	repoRoot := t.TempDir()
	const writers = 12
	var wg sync.WaitGroup
	errs := make(chan error, writers)
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			path := filepath.Join(repoRoot, fmt.Sprintf("Loom Repo %02d — 東京", i))
			if err := TouchRecent(path); err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Recent) != writers {
		t.Fatalf("recent count = %d, want %d", len(cfg.Recent), writers)
	}
}

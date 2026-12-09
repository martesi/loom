package service

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"loom/internal/media"
	"loom/internal/store"
)

func TestDimensionProbeCancellationPreservesRegisteredAssets(t *testing.T) {
	cases := []struct {
		name string
		load func(context.Context, *ImageService, string) (int, error)
	}{
		{"Canvas", func(ctx context.Context, images *ImageService, path string) (int, error) {
			_, err := images.loadCanvasContext(ctx, path)
			return -1, err
		}},
		{"Rescan", func(ctx context.Context, images *ImageService, path string) (int, error) {
			return images.RescanRepositoryContext(ctx, path)
		}},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			path := t.TempDir()
			writePNGDimensions(t, filepath.Join(path, "first.png"), 2, 3)
			writePNGDimensions(t, filepath.Join(path, "second.png"), 5, 7)

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			forceRelease := make(chan struct{})
			started := make(chan struct{})
			calls := 0
			images := &ImageService{dimensionProbe: func(probeCtx context.Context, _ string) (media.Dimensions, error) {
				calls++
				if calls != 1 {
					return media.Dimensions{}, errors.New("unexpected second probe")
				}
				close(started)
				select {
				case <-probeCtx.Done():
				case <-forceRelease:
				}
				// A probe may finish concurrently with cancellation. Do not
				// write its result or run another probe after cancellation.
				return media.Dimensions{Width: 2, Height: 3}, nil
			}}
			type result struct {
				changed int
				err     error
			}
			done := make(chan result, 1)
			go func() {
				changed, err := tt.load(ctx, images, path)
				done <- result{changed, err}
			}()
			select {
			case <-started:
			case got := <-done:
				t.Fatalf("load returned before probe: %v", got.err)
			case <-time.After(3 * time.Second):
				cancel()
				close(forceRelease)
				<-done
				t.Fatal("dimension probe did not start")
			}
			cancel()
			var got result
			select {
			case got = <-done:
				close(forceRelease)
			case <-time.After(time.Second):
				close(forceRelease)
				<-done
				t.Fatal("dimension probe did not stop after cancellation")
			}
			if !errors.Is(got.err, context.Canceled) || calls != 1 || (tt.name == "Rescan" && got.changed != 2) {
				t.Fatalf("load result: changed %d, probes %d, error %v", got.changed, calls, got.err)
			}
			repo, err := store.Bootstrap(path)
			if err != nil {
				t.Fatal(err)
			}
			defer repo.Close()
			rows, err := repo.ListImages()
			if err != nil || len(rows) != 2 {
				t.Fatalf("registration not preserved: %d rows, error %v", len(rows), err)
			}
			for _, row := range rows {
				if row.Width != 0 || row.Height != 0 {
					t.Fatalf("canceled probe stored dimensions for %s: %dx%d", row.FilePath, row.Width, row.Height)
				}
			}
		})
	}
}

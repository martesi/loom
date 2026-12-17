package nativeui

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/draw"
	"image/jpeg"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestCanvasPosterBatchesOnlyVisibleEightKTiles(t *testing.T) {
	source := image.Pt(8192, 4500)
	card := ui.Rect{X: -101, Y: -31, W: 4098, H: 2252}
	for _, tc := range []struct {
		window  ui.Rect
		output  image.Point
		batches int
	}{{ui.Rect{W: 2560, H: 1440}, image.Pt(5120, 2880), 1}, {ui.Rect{W: 3840, H: 2160}, image.Pt(7680, 4320), 3}} {
		crop, ok := canvasPosterCropForView(card, tc.window, source, 2)
		if !ok || crop.output != tc.output {
			t.Fatalf("visible output at %v = %+v", tc.window, crop)
		}
		batches := crop.tileBatches()
		if len(batches) != tc.batches {
			t.Fatalf("output %v uses %d batches, want %d", tc.output, len(batches), tc.batches)
		}
		total := 0
		for _, batch := range batches {
			pixels := 0
			for _, tile := range batch {
				pixels += tile.Dx() * tile.Dy()
			}
			if len(batch) == 0 || len(batch) > canvasPosterBatchTileLimit || pixels > canvasPosterBatchPixelLimit {
				t.Fatalf("batch exceeds lookup budget: %d tiles / %d pixels", len(batch), pixels)
			}
			total += pixels
		}
		if total != tc.output.X*tc.output.Y {
			t.Fatalf("planned %d pixels for physical view %v", total, tc.output)
		}
	}
}

func TestCanvasPosterSixKJPEGBatchesBoundTheDecodedRegion(t *testing.T) {
	size := image.Pt(6000, 4000)
	crop := canvasPosterCrop{source: size, pixels: image.Rectangle{Max: size}, output: size}
	batches := crop.tileBatches()
	if len(batches) != 2 || len(batches[0]) != 3 || len(batches[1]) != 3 {
		t.Fatalf("6000×4000 original should split into its two tile rows: %v", batches)
	}
	source := image.NewGray(image.Rectangle{Max: size})
	for y := range size.Y {
		for x := range size.X {
			source.Pix[y*source.Stride+x] = uint8((x%2)*220 + (y%2)*25)
		}
	}
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, source, &jpeg.Options{Quality: 100}); err != nil {
		t.Fatal(err)
	}
	reference, err := jpeg.Decode(bytes.NewReader(encoded.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	native := canvasPlatformJPEGTiles()
	req := service.CanvasCrop{Rect: crop.pixels, SourceSize: size, OutputSize: crop.output}
	preview := service.PreviewRequest{ImageID: 1, Tier: 2048, RequestID: 2, Version: 3}
	reply := service.PreviewResult{ImageID: preview.ImageID, Tier: preview.Tier, RequestID: preview.RequestID,
		Version: preview.Version, Outcome: service.PreviewReady, Revision: "original"}
	calls := 0
	_, frame, err := crop.lookupTiles(t.Context(), preview, func(batch []image.Rectangle, complete bool) (service.PreviewResult, []*image.RGBA, error) {
		calls++
		if complete {
			t.Fatal("6000×4000 original cannot be accelerated as one contiguous raster")
		}
		local, resident := localJPEGTileRegion(req, batch)
		if local.Rect.Dx() != 6000 || local.Rect.Dy() > 2048 || local.OutputSize != local.Rect.Size() {
			t.Fatalf("native decoder cannot allocate the proposed region: %+v", local)
		}
		if native != nil {
			tiles, err := native(t.Context(), encoded.Bytes(), req, batch, 1)
			return reply, tiles, err
		}
		// Use the same bounded region and production tile copier when
		// the platform JPEG library isn't present in the test image.
		plane := image.NewRGBA(image.Rectangle{Max: local.OutputSize})
		draw.Draw(plane, plane.Bounds(), reference, local.Rect.Min, draw.Src)
		tiles, err := tileJPEGPlane(t.Context(), plane, resident)
		return reply, tiles, err
	})
	if err != nil || len(frame) != 6 || calls != 2 {
		t.Fatalf("real JPEG did not produce two complete rows: %d tiles, %d calls, %v", len(frame), calls, err)
	}
	planned := crop.tiles()
	for i, tile := range frame {
		end := tile.pixels.Bounds().Max.Sub(image.Pt(1, 1))
		for _, pos := range []image.Point{{}, end} {
			global := pos.Add(planned[i].Min)
			expected, _, _, _ := reference.At(global.X, global.Y).RGBA()
			got := uint32(tile.pixels.RGBAAt(pos.X, pos.Y).R) * 257
			if max(got, expected)-min(got, expected) > 4*257 {
				t.Fatalf("pixel shift across batch boundary at %v: %d != %d", global, got, expected)
			}
		}
	}
}

func TestCanvasPosterTileBatchesReserveTurboJPEGLeftPadding(t *testing.T) {
	size := image.Pt(4096, 4096)
	crop := canvasPosterCrop{source: image.Pt(4127, 4096), pixels: image.Rectangle{Min: image.Pt(31, 0), Max: image.Pt(4127, 4096)}, output: size}
	if crop.tileDecodePlaneFits(image.Rectangle{Max: size}) || len(crop.tileBatches()) != 2 {
		t.Fatal("an unaligned 16 MP plane must split before TurboJPEG extends its left edge")
	}
	crop.pixels = image.Rectangle{Max: size}
	if !crop.tileDecodePlaneFits(image.Rectangle{Max: size}) || len(crop.tileBatches()) != 1 {
		t.Fatal("a 16 MP aligned plane can use the whole byte budget")
	}
}

func TestCanvasPosterSubsetsInstallOnlyOneVerifiedRevision(t *testing.T) {
	// Nine skinny tiles exercise the per-batch count limit with only 18,432
	// pixels, rather than making this lifecycle test allocate an 8K frame.
	size := image.Pt(9*canvasPosterTileSide, 1)
	crop := canvasPosterCrop{source: size, pixels: image.Rectangle{Max: size}, output: size,
		destination: ui.Rect{W: float32(size.X), H: 1}}
	req := service.PreviewRequest{ImageID: 3, Tier: 2048, RequestID: 9, Version: 13}
	for _, tc := range []struct {
		name, secondRevision string
		changeVersion        bool
		cancel               bool
		cleanup              bool
		miss                 bool
		wantErr              error
	}{
		{name: "matching", secondRevision: "original"},
		{name: "changed", secondRevision: "replacement", wantErr: errCanvasPosterSourceChanged},
		{name: "missing", wantErr: errCanvasPosterSourceChanged},
		{name: "request version changed", secondRevision: "original", changeVersion: true, wantErr: errCanvasPosterSourceChanged},
		{name: "camera cancelled", cancel: true, wantErr: context.Canceled},
		{name: "second cleanup failed", secondRevision: "original", cleanup: true, wantErr: errCanvasPosterTileRaster},
		{name: "second source no longer available", miss: true, wantErr: errCanvasPosterSourceChanged},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			calls := 0
			result, frame, err := crop.lookupTiles(ctx, req, func(batch []image.Rectangle, complete bool) (service.PreviewResult, []*image.RGBA, error) {
				calls++
				if complete {
					t.Fatal("subset lookup used the full-frame contract")
				}
				reply := service.PreviewResult{ImageID: req.ImageID, Tier: req.Tier, RequestID: req.RequestID, Version: req.Version,
					Outcome: service.PreviewReady, Revision: "original"}
				if calls == 2 {
					reply.Revision = tc.secondRevision
					if tc.changeVersion {
						reply.Version++
					}
					if tc.cleanup {
						reply.Outcome, reply.CleanupFailed = service.PreviewFailed, true
						return reply, nil, tc.wantErr
					}
					if tc.miss {
						reply.Outcome = service.PreviewMiss
						return reply, nil, nil
					}
				}
				var rasters []*image.RGBA
				for _, tile := range batch {
					rasters = append(rasters, image.NewRGBA(image.Rectangle{Max: tile.Size()}))
				}
				if tc.cancel {
					cancel()
				}
				return reply, rasters, nil
			})
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("lookup error = %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr == nil {
				if result.Outcome != service.PreviewReady || len(frame) != 9 || calls != 2 {
					t.Fatalf("complete frame requires all nine same-revision tiles: frame=%d calls=%d outcome=%v", len(frame), calls, result.Outcome)
				}
			} else {
				outcome := service.PreviewCanceled
				if tc.cleanup {
					outcome = service.PreviewFailed
				}
				if frame != nil || result.Outcome != outcome || result.CleanupFailed != tc.cleanup || tc.cancel && calls != 1 || !tc.cancel && calls != 2 {
					t.Fatalf("invalid frame was not aborted: frame=%d calls=%d result=%+v", len(frame), calls, result)
				}
			}
		})
	}
}

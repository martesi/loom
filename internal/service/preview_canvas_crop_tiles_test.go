//go:build linux || windows

package service

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"loom/internal/store"
)

func TestCanvasCropTilesShareOneScalePhase(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 79, 64))
	for y := range 64 {
		for x := range 79 {
			src.SetRGBA(x, y, color.RGBA{R: uint8(x*3 + y), G: uint8(y*5 + x), B: uint8(x * y), A: 255})
		}
	}
	crop := CanvasCrop{Rect: image.Rect(6, 8, 73, 55), SourceSize: src.Bounds().Size(), OutputSize: image.Pt(139, 91)}
	tiles := []image.Rectangle{image.Rect(0, 0, 59, 39), image.Rect(59, 0, 139, 39), image.Rect(0, 39, 59, 91), image.Rect(59, 39, 139, 91)}
	if !validCanvasCropTiles(crop, tiles) {
		t.Fatal("valid partition rejected")
	}
	complete, err := drawCanvasCropTiles(t.Context(), src, crop, []image.Rectangle{{Max: crop.OutputSize}})
	if err != nil {
		t.Fatal(err)
	}
	partial, err := drawCanvasCropTiles(t.Context(), src, crop, tiles)
	if err != nil {
		t.Fatal(err)
	}
	assembled := image.NewRGBA(image.Rectangle{Max: crop.OutputSize})
	for i, tile := range tiles {
		draw.Draw(assembled, tile, partial[i], image.Point{}, draw.Src)
	}
	if !bytes.Equal(assembled.Pix, complete[0].Pix) {
		t.Fatal("tiled scaling changed pixels or introduced a seam")
	}
}

func TestVerifiedCanvasCropTiles5KWithOneAcceleratedDecode(t *testing.T) {
	path := t.TempDir()
	file, err := os.Create(filepath.Join(path, "large.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	source := image.Pt(6000, 4000)
	if err := joinRenditionErrors(jpeg.Encode(file, image.NewGray(image.Rectangle{Max: source}), nil), file.Close()); err != nil {
		t.Fatal(err)
	}
	repo, err := store.Bootstrap(path)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	if _, err := repo.ScanAndRegisterImages(t.Context()); err != nil {
		t.Fatal(err)
	}
	rows, err := repo.ListImages()
	if err != nil || len(rows) != 1 {
		t.Fatalf("fixture rows %d, %v", len(rows), err)
	}
	s, err := OpenPreviewSession(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.CloseError()
	crop := CanvasCrop{Rect: image.Rect(880, 1120, 6000, 4000), SourceSize: source, OutputSize: image.Pt(5120, 2880)}
	var tiles []image.Rectangle
	for y := 0; y < crop.OutputSize.Y; y += maxCanvasCropTileAxis {
		for x := 0; x < crop.OutputSize.X; x += maxCanvasCropTileAxis {
			tiles = append(tiles, image.Rect(x, y, min(x+maxCanvasCropTileAxis, crop.OutputSize.X), min(y+maxCanvasCropTileAxis, crop.OutputSize.Y)))
		}
	}
	if !validCanvasCropTiles(crop, tiles) || len(tiles) != 6 {
		t.Fatal("5K partition invalid")
	}
	if validCanvasCropTiles(crop, tiles[:5]) {
		t.Fatal("hole admitted")
	}
	if validCanvasCropTiles(crop, append(tiles, tiles[0])) {
		t.Fatal("overlap admitted")
	}
	req := PreviewRequest{ImageID: rows[0].ID, RequestID: 72, Version: 6}
	calls := 0
	platform := func(_ context.Context, data []byte, want CanvasCrop, pieces []image.Rectangle, orientation int) ([]*image.RGBA, error) {
		calls++
		if len(data) == 0 || want != crop || len(pieces) != 6 || orientation != 1 {
			t.Fatal("incorrect authenticated callback input")
		}
		var imgs []*image.RGBA
		for i, piece := range pieces {
			img := image.NewRGBA(image.Rectangle{Max: piece.Size()})
			img.SetRGBA(0, 0, color.RGBA{R: uint8(i + 1), A: 255})
			imgs = append(imgs, img)
		}
		return imgs, nil
	}
	result, imgs, err := s.LookupCanvasCropTilesWithJPEGDecoder(t.Context(), req, crop, tiles, platform)
	if err != nil || result.Outcome != PreviewReady || result.Image != nil || result.Revision == "" || result.RequestID != 72 || result.Version != 6 ||
		len(imgs) != len(tiles) || calls != 1 {
		t.Fatalf("atomic crop result %+v images=%d calls=%d %v", result, len(imgs), calls, err)
	}
	for i, img := range imgs {
		if !validCanvasCropRGBA(img, tiles[i].Size()) || img.RGBAAt(0, 0).R != uint8(i+1) {
			t.Fatalf("tile %d returned out of order", i)
		}
	}
	incomplete := func(context.Context, []byte, CanvasCrop, []image.Rectangle, int) ([]*image.RGBA, error) {
		return imgs[:len(imgs)-1], nil
	}
	got, others, err := s.LookupCanvasCropTilesWithJPEGDecoder(t.Context(), req, crop, tiles, incomplete)
	if err != nil || got.Outcome != PreviewReady || got.Revision != result.Revision || len(others) != len(tiles) {
		t.Fatalf("portable replacement of the incomplete frame: %+v %d %v", got, len(others), err)
	}
	for i, img := range others {
		// All tiles must come from the black original, not the incomplete
		// accelerated raster marked red above.
		if !validCanvasCropRGBA(img, tiles[i].Size()) || img == imgs[i] || img.RGBAAt(0, 0) != (color.RGBA{A: 255}) {
			t.Fatalf("tile %d mixed accelerated and portable pixels", i)
		}
	}
}

func TestCanvasCrop8KPartitionsUsePerBatchLimits(t *testing.T) {
	crop := CanvasCrop{Rect: image.Rect(0, 0, 6000, 4000), SourceSize: image.Pt(6000, 4000), OutputSize: image.Pt(7680, 4320)}
	var all []image.Rectangle
	for y := 0; y < crop.OutputSize.Y; y += maxCanvasCropTileAxis {
		for x := 0; x < crop.OutputSize.X; x += maxCanvasCropTileAxis {
			all = append(all, image.Rect(x, y, min(x+maxCanvasCropTileAxis, crop.OutputSize.X), min(y+maxCanvasCropTileAxis, crop.OutputSize.Y)))
		}
	}
	if len(all) != 12 {
		t.Fatal("unexpected 8K tile geometry")
	}
	for i := 0; i < len(all); i += 4 {
		if !validCanvasCropTileBatch(crop, all[i:i+4], false) || validCanvasCropTiles(crop, all[i:i+4]) {
			t.Fatalf("subset %d: valid for subset only", i/4)
		}
	}
	if validCanvasCropTileBatch(crop, all[:5], false) {
		t.Fatal("per-batch area limit lost")
	}
	if validCanvasCropTileBatch(crop, []image.Rectangle{all[0], all[0]}, false) {
		t.Fatal("overlap admitted")
	}
	if validCanvasCropTiles(crop, all) || validCanvasCropTileBatch(crop, all, false) {
		t.Fatal("oversized work batch admitted")
	}
	crop.OutputSize = image.Pt(10240, 5760)
	if !validCanvasCropTileBatch(crop, []image.Rectangle{image.Rect(10000, 5500, 10240, 5760)}, false) {
		t.Fatal("plane above 8K axis incorrectly capped despite tiny output tile")
	}
}

func TestVerifiedCanvasCropSubsetsKeepPhaseAndExposeRevision(t *testing.T) {
	path := t.TempDir()
	name := filepath.Join(path, "source.png")
	src := image.NewRGBA(image.Rect(0, 0, 79, 64))
	for y := range 64 {
		for x := range 79 {
			src.SetRGBA(x, y, color.RGBA{R: uint8(x * 3), G: uint8(y * 4), B: uint8(x + y), A: 255})
		}
	}
	write := func() {
		t.Helper()
		f, err := os.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := joinRenditionErrors(png.Encode(f, src), f.Close()); err != nil {
			t.Fatal(err)
		}
	}
	write()
	repo, err := store.Bootstrap(path)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	if _, err := repo.ScanAndRegisterImages(t.Context()); err != nil {
		t.Fatal(err)
	}
	rows, err := repo.ListImages()
	if err != nil || len(rows) != 1 {
		t.Fatalf("fixture rows: %d, %v", len(rows), err)
	}
	session, err := OpenPreviewSession(path)
	if err != nil {
		t.Fatal(err)
	}
	defer session.CloseError()
	crop := CanvasCrop{Rect: image.Rect(5, 8, 73, 58), SourceSize: src.Bounds().Size(), OutputSize: image.Pt(149, 99)}
	tiles := []image.Rectangle{image.Rect(0, 0, 61, 99), image.Rect(61, 0, 149, 99)}
	req := PreviewRequest{ImageID: rows[0].ID, RequestID: 42, Version: 7}
	lookup := func(plan CanvasCrop, tile image.Rectangle) (PreviewResult, *image.RGBA) {
		t.Helper()
		res, parts, err := session.LookupCanvasCropTileSubset(t.Context(), req, plan, []image.Rectangle{tile})
		if err != nil || res.Outcome != PreviewReady || res.Revision == "" || res.RequestID != req.RequestID || res.Version != req.Version || len(parts) != 1 || parts[0].Bounds().Size() != tile.Size() {
			t.Fatalf("subset: %+v, %d tiles, %v", res, len(parts), err)
		}
		return res, parts[0]
	}
	left, leftPixels := lookup(crop, tiles[0])
	right, rightPixels := lookup(crop, tiles[1])
	_, full, err := session.LookupCanvasCropTiles(t.Context(), req, crop, []image.Rectangle{{Max: crop.OutputSize}})
	if err != nil || len(full) != 1 || left.Revision != right.Revision {
		t.Fatalf("whole/partial crop: left=%q right=%q whole=%d %v", left.Revision, right.Revision, len(full), err)
	}
	combined := image.NewRGBA(image.Rectangle{Max: crop.OutputSize})
	draw.Draw(combined, tiles[0], leftPixels, image.Point{}, draw.Src)
	draw.Draw(combined, tiles[1], rightPixels, image.Point{}, draw.Src)
	if !bytes.Equal(combined.Pix, full[0].Pix) {
		t.Fatal("batches did not share the global sampling phase")
	}
	huge := crop
	huge.OutputSize = image.Pt(7680, 4320)
	edge := image.Rect(7648, 4304, 7680, 4320)
	_, edgePixels := lookup(huge, edge)
	if len(edgePixels.Pix) != 32*16*4 || edgePixels.RGBAAt(31, 15).A != 255 {
		t.Fatal("8K global edge failed or materialized more than the requested 32×16 tile")
	}
	draw.Draw(src, src.Bounds(), image.NewUniform(color.RGBA{B: 220, A: 255}), image.Point{}, draw.Src)
	write()
	if _, err := repo.ScanAndRegisterImages(t.Context()); err != nil {
		t.Fatal(err)
	}
	replaced, replacementPixels := lookup(crop, tiles[1])
	if replaced.Revision == left.Revision || bytes.Equal(rightPixels.Pix, replacementPixels.Pix) {
		t.Fatal("cross-batch identity does not fence a replaced source")
	}
}

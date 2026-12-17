package nativeui

import (
	"image"
	"testing"

	"loom/internal/service"
)

func TestLocalJPEGTileSubsetPreservesGlobalOrigin(t *testing.T) {
	crop := service.CanvasCrop{SourceSize: image.Pt(6000, 4000), Rect: image.Rect(37, 19, 5637, 3019), OutputSize: image.Pt(5600, 3000)}
	tiles := []image.Rectangle{image.Rect(4096, 2048, 5600, 3000), image.Rect(2048, 2048, 4096, 3000)}
	got, local := localJPEGTileRegion(crop, tiles)
	if got.SourceSize != crop.SourceSize || got.Rect != image.Rect(2085, 2067, 5637, 3019) || got.OutputSize != image.Pt(3552, 952) ||
		len(local) != 2 || local[0] != image.Rect(2048, 0, 3552, 952) || local[1] != image.Rect(0, 0, 2048, 952) {
		t.Fatalf("local decode changed tile phase/origin: %+v %v", got, local)
	}
	crop.OutputSize = image.Pt(4700, 2500)
	if unchanged, _ := localJPEGTileRegion(crop, tiles); unchanged != crop {
		t.Fatal("scaled subsets must keep the global scale phase")
	}
}

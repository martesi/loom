package main

import (
	"image"
	"image/color"
	"image/png"
	"log"
	"os"
	"path/filepath"

	"github.com/egoist/mygo/ui"
)

func makeFixtureBitmaps() []*ui.Bitmap {
	dir, err := os.MkdirTemp("", "loom-mygo-fixture-")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)

	images := make([]*ui.Bitmap, 0, 650)
	for i := 0; i < 650; i++ {
		path := filepath.Join(dir, "image-"+itoa(i)+".png")
		file, err := os.Create(path)
		if err == nil {
			err = png.Encode(file, fixtureImage(i))
			if closeErr := file.Close(); err == nil {
				err = closeErr
			}
		}
		if err != nil {
			log.Printf("fixture PNG %d unavailable; using generated fallback: %v", i, err)
			images = append(images, ui.NewBitmap(fixtureImage(i)))
			continue
		}
		images = append(images, ui.NewBitmap(fixtureFromPNG(path, i)))
	}
	return images
}

func fixtureFromPNG(path string, index int) image.Image {
	source, err := os.Open(path)
	if err == nil {
		var decoded image.Image
		decoded, _, err = image.Decode(source)
		if closeErr := source.Close(); err == nil {
			err = closeErr
		}
		if err == nil {
			return decoded
		}
	}
	log.Printf("fixture PNG %d could not be decoded; using generated fallback: %v", index, err)
	return fixtureImage(index)
}

func fixtureImage(i int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, 48, 32))
	base := color.RGBA{R: uint8((i*37)%200 + 30), G: uint8((i*67)%200 + 30), B: uint8((i*97)%200 + 30), A: 255}
	for y := 0; y < 32; y++ {
		for x := 0; x < 48; x++ {
			shade := uint8((x*5 + y*3 + i) % 48)
			img.SetRGBA(x, y, color.RGBA{R: base.R - shade/2, G: base.G - shade/2, B: base.B - shade/2, A: 255})
		}
	}
	return img
}

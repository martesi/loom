package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image"
	_ "image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
)

func stageSnapshot(args []string) (result error) {
	flags := flag.NewFlagSet("stage", flag.ContinueOnError)
	scenePath := flags.String("scene", "", "local scene JSON without image paths")
	outputPath := flags.String("output", "", "new snapshot directory in a private, user-owned parent")
	var images repeatedFlag
	flags.Var(&images, "image", "ordered source PNG/JPEG file (repeat once per node)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || *scenePath == "" || *outputPath == "" {
		return errors.New("usage: mygo-board stage --scene scene.json --output NEW_DIR --image FILE [--image FILE ...]")
	}

	manifest, err := readScene(*scenePath)
	if err != nil {
		return err
	}
	for i := range manifest.Nodes {
		manifest.Nodes[i].Image = imageName(i)
	}
	if err := validateManifest(manifest); err != nil {
		return err
	}
	if len(images) != len(manifest.Nodes) {
		return fmt.Errorf("received %d images for %d scene nodes", len(images), len(manifest.Nodes))
	}
	output, err := createSnapshotDirectory(*outputPath)
	if err != nil {
		return err
	}
	complete := false
	defer func() {
		if complete {
			result = errors.Join(result, output.Close())
		} else {
			result = errors.Join(result, output.Cleanup())
		}
	}()

	manifest.Version = snapshotVersion
	manifest.Viewport = snapshotViewport{snapshotViewportWidth, snapshotViewportHeight}
	manifest.Camera.Zoom = snapshotZoom
	var totalBytes, totalSourceBytes, totalPixels int64
	for index, sourcePath := range images {
		data, sourceBytes, pixels, err := sanitizedPNG(sourcePath)
		if err != nil {
			return fmt.Errorf("image %d: %w", index+1, err)
		}
		totalBytes += int64(len(data))
		totalSourceBytes += sourceBytes
		totalPixels += pixels
		if totalBytes > snapshotMaxTotalBytes || totalSourceBytes > snapshotMaxTotalBytes || totalPixels > snapshotMaxTotalPixels {
			return errors.New("snapshot exceeds aggregate image byte or pixel limit")
		}
		name := imageName(index)
		if err := output.WriteFile(name, data, 0o600); err != nil {
			return fmt.Errorf("write opaque image %s: %w", name, err)
		}
		manifest.Nodes[index].Image = name
	}
	encoded, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	encoded = append(encoded, '\n')
	if len(encoded) > snapshotMaxManifest {
		return errors.New("staged manifest exceeds 1 MiB limit")
	}
	if err := output.WriteFile("manifest.json", encoded, 0o600); err != nil {
		return fmt.Errorf("write snapshot manifest: %w", err)
	}
	complete = true
	fmt.Printf("Staged %d synthetic/reference thumbnails (%d bytes, %d decoded pixels) at %s\n", len(images), totalBytes, totalPixels, output.path)
	return nil
}

func stageSyntheticSnapshot(args []string) error {
	flags := flag.NewFlagSet("synthetic", flag.ContinueOnError)
	outputPath := flags.String("output", "", "new snapshot directory")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || *outputPath == "" {
		return errors.New("usage: mygo-board synthetic --output NEW_DIR")
	}
	root, err := os.MkdirTemp("", "loom-mygo-synthetic-source-")
	if err != nil {
		return err
	}
	defer func() {
		if err := removeSecureDirectory(root); err != nil {
			fmt.Fprintf(os.Stderr, "could not safely clean synthetic staging source %q: %v\n", filepath.Base(root), err)
		}
	}()
	sourceDir, err := openSecureDirectory(root)
	if err != nil {
		return err
	}
	defer sourceDir.Close()

	scene := sceneInput{Camera: snapshotCamera{X: 36, Y: 36, Zoom: snapshotZoom}}
	scene.Nodes = make([]sceneNode, 650)
	for index := range scene.Nodes {
		scene.Nodes[index] = sceneNode{
			X: float64(index % columns * (cardW + gapX)),
			Y: float64(index / columns * (cardH + gapY)),
			W: cardW,
			H: cardH,
		}
	}
	scene.Relationships = make([]snapshotEdge, 458)
	for index := range scene.Relationships {
		scene.Relationships[index] = snapshotEdge{Source: index, Target: (index*17 + 11) % len(scene.Nodes)}
	}
	encoded, err := json.Marshal(scene)
	if err != nil {
		return err
	}
	if err := sourceDir.writeFile("scene.json", encoded, 0o600); err != nil {
		return err
	}
	args = []string{"--scene", filepath.Join(root, "scene.json"), "--output", *outputPath}
	for index := range scene.Nodes {
		var imageData bytes.Buffer
		if err := png.Encode(&imageData, fixtureImage(index+1)); err != nil {
			return err
		}
		name := imageName(index)
		if err := sourceDir.writeFile(name, imageData.Bytes(), 0o600); err != nil {
			return err
		}
		args = append(args, "--image", filepath.Join(root, name))
	}
	return stageSnapshot(args)
}

// sceneNode deliberately contains no media identity or filesystem reference.
type sceneNode struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

type sceneInput struct {
	Camera        snapshotCamera `json:"camera"`
	Nodes         []sceneNode    `json:"nodes"`
	Relationships []snapshotEdge `json:"relationships"`
}

type repeatedFlag []string

func (f *repeatedFlag) String() string { return strings.Join(*f, ",") }
func (f *repeatedFlag) Set(value string) error {
	*f = append(*f, value)
	return nil
}

func readScene(path string) (snapshotManifest, error) {
	var scene sceneInput
	data, err := readRegularNoSymlinks(path, snapshotMaxManifest)
	if err != nil {
		return snapshotManifest{}, fmt.Errorf("read scene: %w", err)
	}
	if err := decodeStrict(data, &scene); err != nil {
		return snapshotManifest{}, fmt.Errorf("decode scene: %w", err)
	}
	nodes := make([]snapshotRect, len(scene.Nodes))
	for i, node := range scene.Nodes {
		nodes[i] = snapshotRect{X: node.X, Y: node.Y, W: node.W, H: node.H}
	}
	return snapshotManifest{
		Version:       snapshotVersion,
		Viewport:      snapshotViewport{snapshotViewportWidth, snapshotViewportHeight},
		Camera:        scene.Camera,
		Nodes:         nodes,
		Relationships: scene.Relationships,
	}, nil
}

func sanitizedPNG(path string) ([]byte, int64, int64, error) {
	data, err := readRegularNoSymlinks(path, snapshotMaxImageBytes)
	if err != nil {
		return nil, 0, 0, err
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "png" && format != "jpeg") {
		return nil, 0, 0, errors.New("only valid PNG or JPEG images are accepted")
	}
	if config.Width <= 0 || config.Height <= 0 || config.Width > 2048 || config.Height > 2048 {
		return nil, 0, 0, errors.New("image dimensions exceed the 2048-pixel side or 4-megapixel limit")
	}
	pixels := int64(config.Width) * int64(config.Height)
	if pixels > snapshotMaxPixels {
		return nil, 0, 0, errors.New("image dimensions exceed the 2048-pixel side or 4-megapixel limit")
	}
	decoded, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, 0, 0, fmt.Errorf("decode image: %w", err)
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, decoded); err != nil {
		return nil, 0, 0, fmt.Errorf("normalize image: %w", err)
	}
	if encoded.Len() > snapshotMaxImageBytes {
		return nil, 0, 0, errors.New("normalized PNG exceeds 8 MiB limit")
	}
	return encoded.Bytes(), int64(len(data)), pixels, nil
}

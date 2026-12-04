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
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"
)

const (
	snapshotVersion        = 1
	snapshotViewportWidth  = 1707
	snapshotViewportHeight = 924
	snapshotZoom           = 0.05
	snapshotMaxNodes       = 1200
	snapshotMaxEdges       = 2400
	snapshotMaxImageBytes  = 8 << 20
	snapshotMaxTotalBytes  = 256 << 20
	snapshotMaxManifest    = 1 << 20
	snapshotMaxPixels      = 4_000_000
	snapshotMaxTotalPixels = 64_000_000
	snapshotMaxCoordinate  = 50_000.0
	snapshotMaxDimension   = 600.0
)

type snapshotRect struct {
	Image string  `json:"image"`
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	W     float64 `json:"w"`
	H     float64 `json:"h"`
}

type snapshotEdge struct {
	Source int `json:"source"`
	Target int `json:"target"`
}

type snapshotCamera struct {
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	Zoom float64 `json:"zoom"`
}

type snapshotViewport struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

// snapshotManifest deliberately contains no original IDs, filenames, labels, or paths.
type snapshotManifest struct {
	Version       int              `json:"version"`
	Viewport      snapshotViewport `json:"viewport"`
	Camera        snapshotCamera   `json:"camera"`
	Nodes         []snapshotRect   `json:"nodes"`
	Relationships []snapshotEdge   `json:"relationships"`
}

type stagedSnapshot struct {
	manifest snapshotManifest
	images   []*ui.Bitmap
}

func stageSnapshot(args []string) error {
	flags := flag.NewFlagSet("stage", flag.ContinueOnError)
	scenePath := flags.String("scene", "", "local scene JSON without image paths")
	outputPath := flags.String("output", "", "new snapshot directory")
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
	output, err := cleanNewDirectory(*outputPath)
	if err != nil {
		return err
	}
	if err := os.Mkdir(output, 0o700); err != nil {
		return fmt.Errorf("create snapshot directory: %w", err)
	}
	complete := false
	defer func() {
		if !complete {
			_ = os.RemoveAll(output)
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
		if err := os.WriteFile(filepath.Join(output, name), data, 0o600); err != nil {
			return fmt.Errorf("write opaque image %s: %w", name, err)
		}
		manifest.Nodes[index].Image = name
	}
	encoded, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	encoded = append(encoded, '\n')
	if err := os.WriteFile(filepath.Join(output, "manifest.json"), encoded, 0o600); err != nil {
		return fmt.Errorf("write snapshot manifest: %w", err)
	}
	complete = true
	fmt.Printf("Staged %d synthetic/reference thumbnails (%d bytes, %d decoded pixels) at %s\n", len(images), totalBytes, totalPixels, output)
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
	defer os.RemoveAll(root)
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
	scenePath := filepath.Join(root, "scene.json")
	if err := os.WriteFile(scenePath, encoded, 0o600); err != nil {
		return err
	}
	args = []string{"--scene", scenePath, "--output", *outputPath}
	for index := range scene.Nodes {
		path := filepath.Join(root, imageName(index))
		file, err := os.Create(path)
		if err != nil {
			return err
		}
		encodeErr := png.Encode(file, fixtureImage(index+1))
		closeErr := file.Close()
		if encodeErr != nil || closeErr != nil {
			return errors.Join(encodeErr, closeErr)
		}
		args = append(args, "--image", path)
	}
	return stageSnapshot(args)
}

// sceneNode includes no media identity. The caller pairs each ordered node with
// an explicit --image input; only numbered files reach the staged snapshot.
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

func readRegularNoSymlinks(path string, limit int64) ([]byte, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return nil, errors.New("input file path must be absolute and clean")
	}
	for _, part := range strings.Split(path, string(filepath.Separator)) {
		if part == ".." {
			return nil, errors.New("input file path traversal is not allowed")
		}
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if err := rejectSymlinkComponents(absolute); err != nil {
		return nil, err
	}
	info, err := os.Lstat(absolute)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > limit {
		return nil, fmt.Errorf("%q must be a non-empty regular file no larger than %d bytes", filepath.Base(path), limit)
	}
	file, err := os.Open(absolute)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) != info.Size() || int64(len(data)) > limit {
		return nil, errors.New("file changed while being read or exceeds size limit")
	}
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return nil, errors.Join(err, errors.New("file identity changed while being read"))
	}
	current, err := os.Lstat(absolute)
	if err != nil || current.Mode()&os.ModeSymlink != 0 || !os.SameFile(info, current) {
		return nil, errors.Join(err, errors.New("file path changed while being read"))
	}
	return data, nil
}

func rejectSymlinkComponents(absolute string) error {
	volume := filepath.VolumeName(absolute)
	current := volume + string(filepath.Separator)
	rest := strings.TrimPrefix(absolute, current)
	for _, part := range strings.Split(rest, string(filepath.Separator)) {
		if part == "" {
			continue
		}
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink path component is not allowed: %q", filepath.Base(current))
		}
	}
	return nil
}

func cleanNewDirectory(path string) (string, error) {
	traversal := false
	for _, part := range strings.Split(path, string(filepath.Separator)) {
		traversal = traversal || part == ".."
	}
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || traversal {
		return "", errors.New("output directory must be an absolute clean path without traversal")
	}
	if _, err := os.Lstat(path); err == nil {
		return "", errors.New("output directory already exists")
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	parent := filepath.Dir(path)
	if err := rejectSymlinkComponents(parent); err != nil {
		return "", fmt.Errorf("unsafe output parent: %w", err)
	}
	info, err := os.Stat(parent)
	if err != nil || !info.IsDir() {
		return "", errors.Join(err, errors.New("output parent must already exist as a directory"))
	}
	return path, nil
}

func imageName(index int) string { return fmt.Sprintf("%04d.png", index+1) }

func validateManifest(manifest snapshotManifest) error {
	if manifest.Version != snapshotVersion {
		return fmt.Errorf("unsupported snapshot version %d", manifest.Version)
	}
	if manifest.Viewport != (snapshotViewport{snapshotViewportWidth, snapshotViewportHeight}) {
		return errors.New("snapshot viewport must be exactly 1707 by 924")
	}
	if !finiteBounded(manifest.Camera.X, snapshotMaxCoordinate) || !finiteBounded(manifest.Camera.Y, snapshotMaxCoordinate) || manifest.Camera.Zoom != snapshotZoom {
		return errors.New("camera translation must be finite and bounded; zoom must equal 0.05")
	}
	if len(manifest.Nodes) < 2 || len(manifest.Nodes) > snapshotMaxNodes {
		return fmt.Errorf("snapshot must contain 2 to %d nodes", snapshotMaxNodes)
	}
	for i, node := range manifest.Nodes {
		if node.Image != imageName(i) {
			return fmt.Errorf("node %d image must be opaque name %s", i, imageName(i))
		}
		if !finiteBounded(node.X, snapshotMaxCoordinate) || !finiteBounded(node.Y, snapshotMaxCoordinate) || !finiteBounded(node.W, snapshotMaxDimension) || !finiteBounded(node.H, snapshotMaxDimension) || !finiteBounded(node.X+node.W, snapshotMaxCoordinate) || !finiteBounded(node.Y+node.H, snapshotMaxCoordinate) || node.W < 100 || node.H < 80 {
			return fmt.Errorf("node %d has invalid or out-of-bounds geometry", i)
		}
	}
	if len(manifest.Relationships) > snapshotMaxEdges {
		return fmt.Errorf("snapshot may contain at most %d relationships", snapshotMaxEdges)
	}
	seen := make(map[edge]bool, len(manifest.Relationships))
	for _, relation := range manifest.Relationships {
		if relation.Source < 0 || relation.Target < 0 || relation.Source >= len(manifest.Nodes) || relation.Target >= len(manifest.Nodes) || relation.Source == relation.Target {
			return errors.New("relationship endpoint is invalid or self-referential")
		}
		key := edge{relation.Source, relation.Target}
		if seen[key] {
			return errors.New("duplicate directed relationship")
		}
		seen[key] = true
	}
	return nil
}

func finiteBounded(value, maxAbs float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0) && math.Abs(value) <= maxAbs
}

func decodeStrict(data []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return errors.New("trailing JSON content")
	}
	return nil
}

func loadSnapshot(directory string) (*stagedSnapshot, error) {
	traversal := false
	for _, part := range strings.Split(directory, string(filepath.Separator)) {
		traversal = traversal || part == ".."
	}
	if !filepath.IsAbs(directory) || filepath.Clean(directory) != directory || traversal {
		return nil, errors.New("snapshot directory must be an absolute clean path without traversal")
	}
	absolute, err := filepath.Abs(directory)
	if err != nil {
		return nil, err
	}
	if err := rejectSymlinkComponents(absolute); err != nil {
		return nil, fmt.Errorf("unsafe snapshot directory: %w", err)
	}
	info, err := os.Stat(absolute)
	if err != nil || !info.IsDir() {
		return nil, errors.Join(err, errors.New("snapshot path must be a directory"))
	}
	data, err := readRegularNoSymlinks(filepath.Join(absolute, "manifest.json"), snapshotMaxManifest)
	if err != nil {
		return nil, fmt.Errorf("read snapshot manifest: %w", err)
	}
	var manifest snapshotManifest
	if err := decodeStrict(data, &manifest); err != nil {
		return nil, fmt.Errorf("decode snapshot manifest: %w", err)
	}
	if err := validateManifest(manifest); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(absolute)
	if err != nil {
		return nil, err
	}
	if len(entries) != len(manifest.Nodes)+1 {
		return nil, errors.New("snapshot directory must contain only its manifest and numbered PNGs")
	}
	if entries[len(entries)-1].Name() != "manifest.json" {
		return nil, errors.New("snapshot directory is missing its manifest")
	}
	images := make([]*ui.Bitmap, len(manifest.Nodes))
	var totalBytes, totalPixels int64
	for index, node := range manifest.Nodes {
		if entries[index].Name() != node.Image {
			return nil, errors.New("snapshot files do not match ordered manifest")
		}
		path := filepath.Join(absolute, node.Image)
		data, err := readRegularNoSymlinks(path, snapshotMaxImageBytes)
		if err != nil {
			return nil, fmt.Errorf("read staged image %s: %w", node.Image, err)
		}
		config, format, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil || format != "png" || config.Width <= 0 || config.Height <= 0 || config.Width > 2048 || config.Height > 2048 {
			return nil, fmt.Errorf("staged image %s is not a bounded PNG", node.Image)
		}
		pixels := int64(config.Width) * int64(config.Height)
		totalPixels += pixels
		totalBytes += int64(len(data))
		if pixels > snapshotMaxPixels || totalPixels > snapshotMaxTotalPixels || totalBytes > snapshotMaxTotalBytes {
			return nil, errors.New("snapshot exceeds aggregate image byte or pixel limit")
		}
		decoded, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("decode staged image %s: %w", node.Image, err)
		}
		images[index] = ui.NewBitmap(decoded)
	}
	return &stagedSnapshot{
		manifest: manifest,
		images:   images,
	}, nil
}

func newBoardFromSnapshot(snapshot *stagedSnapshot) (*board, error) {
	dir, err := os.MkdirTemp("", "loom-mygo-camera-")
	if err != nil {
		return nil, fmt.Errorf("create isolated camera sidecar: %w", err)
	}
	manifest := snapshot.manifest
	b := &board{
		images:        snapshot.images,
		nodes:         manifest.Nodes,
		x:             float32(manifest.Camera.X),
		y:             float32(manifest.Camera.Y),
		zoom:          float32(manifest.Camera.Zoom),
		selected:      make(map[int]bool),
		selectedEdge:  -1,
		linkFrom:      -1,
		connectAnchor: -1,
		linkTo:        -1,
		fixtureDir:    dir,
		snapshot:      snapshot,
	}
	for _, relation := range manifest.Relationships {
		b.edges = append(b.edges, edge{relation.Source, relation.Target})
	}
	b.cleanup = func() { _ = os.RemoveAll(dir) }
	return b, nil
}

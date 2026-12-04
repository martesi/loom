package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	"io"
	"log"
	"math"
	"os"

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
	root, err := openSecureDirectory(directory)
	if err != nil {
		return nil, fmt.Errorf("open snapshot directory: %w", err)
	}
	defer root.Close()
	data, err := root.readFile("manifest.json", snapshotMaxManifest)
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
	entries, err := root.readNames()
	if err != nil {
		return nil, err
	}
	if len(entries) != len(manifest.Nodes)+1 {
		return nil, errors.New("snapshot directory must contain only its manifest and numbered PNGs")
	}
	if entries[len(entries)-1] != "manifest.json" {
		return nil, errors.New("snapshot directory is missing its manifest")
	}
	images := make([]*ui.Bitmap, len(manifest.Nodes))
	var totalBytes, totalPixels int64
	for index, node := range manifest.Nodes {
		if entries[index] != node.Image {
			return nil, errors.New("snapshot files do not match ordered manifest")
		}
		data, err := root.readFile(node.Image, snapshotMaxImageBytes)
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
	b.cleanup = func() {
		if err := removeSecureDirectory(dir); err != nil {
			log.Printf("could not safely remove temporary camera sidecar: %v", err)
		}
	}
	return b, nil
}

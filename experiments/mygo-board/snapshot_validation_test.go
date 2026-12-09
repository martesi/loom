package main

import (
	"math"
	"strings"
	"testing"
)

func TestSnapshotRejectsUnsafeAndOutOfBoundsInputs(t *testing.T) {
	valid := snapshotManifest{
		Version:  snapshotVersion,
		Viewport: snapshotViewport{snapshotViewportWidth, snapshotViewportHeight},
		Camera:   snapshotCamera{Zoom: snapshotZoom},
		Nodes: []snapshotRect{
			{Image: "0001.png", W: 150, H: 110},
			{Image: "0002.png", X: 200, W: 150, H: 110},
		},
	}
	tests := []struct {
		name   string
		mutate func(*snapshotManifest)
	}{
		{"wrong viewport", func(m *snapshotManifest) { m.Viewport.Width++ }},
		{"zoom mismatch", func(m *snapshotManifest) { m.Camera.Zoom = 1 }},
		{"path in image name", func(m *snapshotManifest) { m.Nodes[0].Image = "../secret.png" }},
		{"NaN coordinate", func(m *snapshotManifest) { m.Nodes[0].X = math.NaN() }},
		{"too many nodes", func(m *snapshotManifest) {
			for len(m.Nodes) <= snapshotMaxNodes {
				m.Nodes = append(m.Nodes, snapshotRect{Image: imageName(len(m.Nodes)), W: 150, H: 110})
			}
		}},
		{"invalid relationship", func(m *snapshotManifest) {
			m.Relationships = []snapshotEdge{{Source: 0, Target: 2}}
		}},
		{"duplicate directed edge", func(m *snapshotManifest) {
			m.Relationships = []snapshotEdge{{Source: 0, Target: 1}, {Source: 0, Target: 1}}
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			candidate := valid
			candidate.Nodes = append([]snapshotRect(nil), valid.Nodes...)
			test.mutate(&candidate)
			if err := validateManifest(candidate); err == nil {
				t.Fatal("invalid snapshot was accepted")
			}
		})
	}
}

func TestSnapshotBoundsCoverFullBoardAndRejectBeyondCaps(t *testing.T) {
	manifest := snapshotManifest{
		Version:       snapshotVersion,
		Viewport:      snapshotViewport{snapshotViewportWidth, snapshotViewportHeight},
		Camera:        snapshotCamera{Zoom: snapshotZoom},
		Nodes:         make([]snapshotRect, snapshotMaxNodes),
		Relationships: make([]snapshotEdge, 0, snapshotMaxEdges),
	}
	for index := range manifest.Nodes {
		manifest.Nodes[index] = snapshotRect{Image: imageName(index), W: 150, H: 110}
		manifest.Relationships = append(manifest.Relationships,
			snapshotEdge{Source: index, Target: (index + 1) % snapshotMaxNodes},
			snapshotEdge{Source: index, Target: (index + 2) % snapshotMaxNodes},
		)
	}
	if len(manifest.Relationships) != snapshotMaxEdges {
		t.Fatalf("test graph edges=%d want max=%d", len(manifest.Relationships), snapshotMaxEdges)
	}
	if err := validateManifest(manifest); err != nil {
		t.Fatalf("full configured board bounds rejected: %v", err)
	}
	manifest.Relationships = append(manifest.Relationships, snapshotEdge{Source: 0, Target: 3})
	if err := validateManifest(manifest); err == nil || !strings.Contains(err.Error(), "at most") {
		t.Fatalf("edge beyond configured cap error=%v", err)
	}
	manifest.Relationships = manifest.Relationships[:snapshotMaxEdges]
	manifest.Nodes = append(manifest.Nodes, snapshotRect{Image: imageName(snapshotMaxNodes), W: 150, H: 110})
	if err := validateManifest(manifest); err == nil || !strings.Contains(err.Error(), "nodes") {
		t.Fatalf("node beyond configured cap error=%v", err)
	}
}

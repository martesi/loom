package chronolayout

// Node is a graph node with its rendered box dimensions. ID must be valid UTF-8;
// unpaired UTF-16 surrogates are unsupported.
type Node struct {
	ID     string  `json:"id"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// Edge is a directed chronological relationship. ID, Source, and Target must be
// valid UTF-8 strings, and both endpoints must reference valid Node IDs.
// Unpaired UTF-16 surrogates are unsupported.
type Edge struct {
	ID           string  `json:"id"`
	Source       string  `json:"source"`
	Target       string  `json:"target"`
	PairingOrder float64 `json:"pairingOrder"`
}

// Box is a node positioned by its top-left canvas coordinate. ID must be valid
// UTF-8; unpaired UTF-16 surrogates are unsupported.
type Box struct {
	ID     string  `json:"id"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
}

// Point is a canvas coordinate.
type Point struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// Component is a weakly connected chronological graph component.
type Component struct {
	PairingOrder float64  `json:"pairingOrder"`
	EdgeIDs      []string `json:"edgeIds"`
	Boxes        []Box    `json:"boxes"`
	Signature    string   `json:"signature"`
}

// Projection is a JSON-serializable view layout.
type Projection struct {
	Components []Component `json:"components"`
	Staged     []Box       `json:"staged"`
}

// Input configures chronological graph layout.
type Input struct {
	Nodes         []Node      `json:"nodes"`
	Edges         []Edge      `json:"edges"`
	Previous      *Projection `json:"previous,omitempty"`
	StagingCenter *Point      `json:"stagingCenter,omitempty"`
	LayoutWidth   *float64    `json:"layoutWidth,omitempty"`
	GroupSpacing  *float64    `json:"groupSpacing,omitempty"`
}

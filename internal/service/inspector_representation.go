package service

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"

	"loom/internal/store"
)

var ErrInspectorReplacementUnsupported = errors.New("replacement is not available for this media on this platform")

func InspectorReplacementSupported(path string) bool {
	return runtime.GOOS == "windows" || (runtime.GOOS == "linux" && !store.IsVideoFile(path))
}

type inspectorRepresentationStep struct {
	ID               int64  `json:"id"`
	Before           string `json:"before"`
	After            string `json:"after"`
	Outgoing         string `json:"outgoing"`
	Incoming         string `json:"incoming"`
	BeforeHash       string `json:"beforeHash"`
	IncomingHash     string `json:"incomingHash"`
	BeforeIdentity   string `json:"beforeIdentity"`
	IncomingIdentity string `json:"incomingIdentity"`
}

func (s inspectorRepresentationStep) inverse() inspectorRepresentationStep {
	s.Before, s.After = s.After, s.Before
	s.Outgoing, s.Incoming = s.Incoming, s.Outgoing
	s.BeforeHash, s.IncomingHash = s.IncomingHash, s.BeforeHash
	s.BeforeIdentity, s.IncomingIdentity = s.IncomingIdentity, s.BeforeIdentity
	return s
}

func inspectorRepresentationStash(id int64) string {
	return filepath.Join(".loom", "trash", "replacements", fmt.Sprint(id))
}

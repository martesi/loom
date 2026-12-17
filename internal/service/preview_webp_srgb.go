package service

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"

	"golang.org/x/image/riff"
)

// The decoder returns untagged pixels. Admit only the pinned compact sRGB
// profile and the otherwise identical writer variant with a shorter desc.
// Neither requires conversion to the same sRGB display space.
func webpHasKnownSRGBProfile(data []byte) bool {
	src := bytes.NewReader(data)
	form, chunks, err := riff.NewReader(src)
	if err != nil || form != (riff.FourCC{'W', 'E', 'B', 'P'}) {
		return false
	}
	found, pixels := false, false
	for {
		id, length, chunk, err := chunks.Next()
		if err != nil {
			return err == io.EOF && found && pixels && src.Len() == 0
		}
		switch id {
		case riff.FourCC{'I', 'C', 'C', 'P'}:
			var profile [456]byte
			if found || pixels || length != uint32(len(profile)) {
				return false
			}
			if _, err := io.ReadFull(chunk, profile[:]); err != nil {
				return false
			}
			if !knownSRGBColorProfile(profile[:]) {
				return false
			}
			found = true
		case riff.FourCC{'A', 'L', 'P', 'H'}, riff.FourCC{'V', 'P', '8', ' '}, riff.FourCC{'V', 'P', '8', 'L'}:
			pixels = true
		case riff.FourCC{'A', 'N', 'I', 'M'}, riff.FourCC{'A', 'N', 'M', 'F'}, riff.FourCC{'E', 'X', 'I', 'F'}:
			return false
		}
	}
}

func knownSRGBColorProfile(profile []byte) bool {
	if len(profile) != 456 {
		return false
	}
	digest := sha256.Sum256(profile)
	switch hex.EncodeToString(digest[:]) {
	case "0a8a33aea66a6f154a5642ebe168ef287e73265d9f7b51c42a45e6eedbacda7a",
		"2e2c5534933e71678a324eeb44756735baa15ce9ba71a3fda618f9d64c1ba995":
		return true
	default:
		return false
	}
}

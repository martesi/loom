package service

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
)

const (
	maxScannedPNGChunks    = 1024
	maxScannedPNGAncillary = 256 << 10
)

// FFmpeg inflates compressed text and profiles separately from the bounded
// image pixels. Admit a single still PNG without compressed metadata; keep
// ordinary uncompressed ancillary chunks within one aggregate budget.
func admitScannedPNGChunks(data []byte) bool {
	return admitPNGChunks(data, false)
}

// Only the direct Go decoder can ignore compressed text without inflating it.
func admitPNGChunks(data []byte, allowText bool) bool {
	return admitPNGChunksWithin(data, allowText, scannedPNGByteLimit)
}

func admitPNGChunksWithin(data []byte, allowText bool, byteLimit int) bool {
	const signature = "\x89PNG\r\n\x1a\n"
	if !bytes.HasPrefix(data, []byte(signature)) || len(data) > byteLimit {
		return false
	}
	data = data[len(signature):]
	sawPixels, ancillary := false, 0
	for chunks := 0; chunks < maxScannedPNGChunks && len(data) >= 12; chunks++ {
		size := binary.BigEndian.Uint32(data[:4])
		if size > uint32(len(data)-12) {
			return false
		}
		end := 8 + int(size)
		name := string(data[4:8])
		if (chunks == 0) != (name == "IHDR") ||
			crc32.ChecksumIEEE(data[4:end]) != binary.BigEndian.Uint32(data[end:end+4]) {
			return false
		}
		switch name {
		case "IHDR":
			if size != 13 {
				return false
			}
		case "zTXt", "iTXt":
			if !allowText {
				return false
			}
		case "iCCP", "zXIf", "acTL", "fcTL", "fdAT":
			return false
		case "IDAT":
			sawPixels = true
		case "IEND":
			return sawPixels && size == 0 && len(data) == 12
		}
		if data[4] >= 'a' && data[4] <= 'z' {
			ancillary += int(size)
			if ancillary > maxScannedPNGAncillary {
				return false
			}
		}
		data = data[end+4:]
	}
	return false
}

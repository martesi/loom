package service

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"io"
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
	if len(data) > byteLimit {
		return false
	}
	return admitPNGChunkStream(bytes.NewReader(data), allowText)
}

func admitPNGChunkStream(src io.Reader, allowText bool) bool {
	const signature = "\x89PNG\r\n\x1a\n"
	var header [8]byte
	if _, err := io.ReadFull(src, header[:]); err != nil || string(header[:]) != signature {
		return false
	}
	var checksum [4]byte
	var buf [32 << 10]byte
	crc := crc32.NewIEEE()
	sawPixels, ancillary := false, int64(0)
	for chunks := 0; chunks < maxScannedPNGChunks; chunks++ {
		if _, err := io.ReadFull(src, header[:]); err != nil {
			return false
		}
		size := int64(binary.BigEndian.Uint32(header[:4]))
		name := string(header[4:])
		if (chunks == 0) != (name == "IHDR") {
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
			if !sawPixels || size != 0 {
				return false
			}
		}
		if header[4] >= 'a' && header[4] <= 'z' {
			ancillary += size
			if ancillary > maxScannedPNGAncillary {
				return false
			}
		}
		crc.Reset()
		_, _ = crc.Write(header[4:])
		n, err := io.CopyBuffer(crc, io.LimitReader(src, size), buf[:])
		if err != nil || n != size {
			return false
		}
		if _, err := io.ReadFull(src, checksum[:]); err != nil || crc.Sum32() != binary.BigEndian.Uint32(checksum[:]) {
			return false
		}
		if name == "IEND" {
			_, err := io.ReadFull(src, checksum[:1])
			return err == io.EOF
		}
	}
	return false
}

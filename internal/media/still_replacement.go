package media

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"os"
)

var ErrAnimatedStillReplacement = errors.New("image animation is not preserved by compression")

// CheckStillReplacement inspects the staged container, regardless of its file
// extension. The encoder otherwise exports one frame from animated PNG/WebP.
func CheckStillReplacement(ctx context.Context, path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	var header [12]byte
	if _, err := io.ReadFull(file, header[:]); err != nil {
		return err
	}
	var next, end int64
	var order binary.ByteOrder
	var png bool
	switch {
	case string(header[:8]) == "\x89PNG\r\n\x1a\n":
		png, next, end, order = true, 8, info.Size(), binary.BigEndian
	case string(header[:4]) == "RIFF" && string(header[8:]) == "WEBP":
		next, end, order = 12, int64(binary.LittleEndian.Uint32(header[4:8]))+8, binary.LittleEndian
		if end < next || end != info.Size() {
			return errors.New("invalid still image container size")
		}
	default:
		return nil // Still encoder rejects inputs outside PNG/JPEG/WebP.
	}
	var chunk [8]byte
	for next+int64(len(chunk)) <= end {
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, err := file.ReadAt(chunk[:], next); err != nil {
			return err
		}
		kind, size := string(chunk[:4]), int64(order.Uint32(chunk[4:]))
		if png {
			kind, size = string(chunk[4:]), int64(order.Uint32(chunk[:4]))
			if kind == "acTL" || kind == "fcTL" || kind == "fdAT" {
				return ErrAnimatedStillReplacement
			}
		} else if kind == "ANIM" || kind == "ANMF" {
			return ErrAnimatedStillReplacement
		} else if kind == "VP8X" {
			var flags [1]byte
			if size < 1 {
				return errors.New("invalid WebP extended header")
			}
			if _, err := file.ReadAt(flags[:], next+8); err != nil {
				return err
			}
			if flags[0]&0x02 != 0 {
				return ErrAnimatedStillReplacement
			}
		}
		next += 8 + size
		if png {
			next += 4 // CRC
		} else {
			next += size % 2 // RIFF alignment
		}
	}
	if next != end {
		return errors.New("invalid still image chunk size")
	}
	return nil
}

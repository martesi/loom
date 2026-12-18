package media

import "encoding/binary"

// Keep the still fast path away from sequences and files whose item properties
// may require a display transform. Inspect box headers, not encoded payloads.
func avifStillLayout(brands, boxes []byte) bool {
	if len(brands)%4 != 0 {
		return false
	}
	for len(brands) != 0 {
		if string(brands[:4]) == "avis" {
			return false
		}
		brands = brands[4:]
	}
	seenMeta := false
	ok := walkAVIFBoxes(boxes, true, func(typ string, payload []byte) bool {
		switch typ {
		case "moov", "ftyp":
			return false
		case "meta":
			if seenMeta || len(payload) < 4 || binary.BigEndian.Uint32(payload) != 0 {
				return false
			}
			seenMeta = true
			return walkAVIFBoxes(payload[4:], false, avifMetaChild)
		default:
			return true
		}
	})
	return ok && seenMeta
}

func avifMetaChild(typ string, payload []byte) bool {
	if typ != "iprp" {
		return true
	}
	return walkAVIFBoxes(payload, false, func(typ string, payload []byte) bool {
		if typ != "ipco" {
			return true
		}
		return walkAVIFBoxes(payload, false, func(typ string, _ []byte) bool {
			switch typ {
			case "irot", "imir", "clap":
				return false
			default:
				return true
			}
		})
	})
}

// The caller chooses the only container paths to enter. A size of zero is
// valid only at file level, where the box extends to end of file.
func walkAVIFBoxes(boxes []byte, topLevel bool, visit func(string, []byte) bool) bool {
	return walkAVIFBoxStarts(boxes, topLevel, func(typ string, payload []byte, _ uint64) bool {
		return visit(typ, payload)
	})
}

func walkAVIFBoxStarts(boxes []byte, topLevel bool, visit func(string, []byte, uint64) bool) bool {
	var start uint64
	for len(boxes) != 0 {
		if len(boxes) < 8 {
			return false
		}
		size, header := uint64(binary.BigEndian.Uint32(boxes)), 8
		typ := string(boxes[4:8])
		switch size {
		case 0:
			if !topLevel {
				return false
			}
			size = uint64(len(boxes))
		case 1:
			if len(boxes) < 16 {
				return false
			}
			size, header = binary.BigEndian.Uint64(boxes[8:16]), 16
		}
		if typ == "uuid" {
			header += 16
		}
		if size < uint64(header) || size > uint64(len(boxes)) || !visit(typ, boxes[header:int(size)], start+uint64(header)) {
			return false
		}
		start += size
		boxes = boxes[int(size):]
	}
	return true
}

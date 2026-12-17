package media

import "encoding/binary"

// The AVIF decoder's limit is per picture, not per coded item. Before
// expanding the selected budget, accept only one directly located av01
// still with one reduced-header frame. Other layouts keep the old route.
func avifSingleSelectedPicture(data []byte) bool {
	var location, info, primary []byte
	var mediaStart, mediaEnd uint64
	if !walkAVIFBoxStarts(data, true, func(typ string, payload []byte, start uint64) bool {
		switch typ {
		case "meta":
			return len(payload) >= 4 && walkAVIFBoxes(payload[4:], false, func(typ string, payload []byte) bool {
				switch typ {
				case "pitm":
					return setOnce(&primary, payload)
				case "iloc":
					return setOnce(&location, payload)
				case "iinf":
					return setOnce(&info, payload)
				}
				return true
			})
		case "mdat":
			if mediaStart != 0 {
				return false
			}
			mediaStart, mediaEnd = start, start+uint64(len(payload))
		}
		return true
	}) || mediaStart == 0 || len(primary) != 6 || binary.BigEndian.Uint32(primary) != 0 {
		return false
	}
	id := binary.BigEndian.Uint16(primary[4:])
	if id == 0 || !singleAVIFItemInfo(info, id) {
		return false
	}

	offset, length, ok := singleAVIFItemLocation(location, id)
	if !ok || offset > uint64(len(data)) || length > uint64(len(data))-offset || length == 0 {
		return false
	}
	// A direct AV1 item must point inside media data, not container headers.
	if offset < mediaStart || offset+length > mediaEnd {
		return false
	}
	return singleAVIFFrameOBUs(data[int(offset):int(offset+length)])
}

func setOnce(dst *[]byte, payload []byte) bool {
	if *dst != nil || len(payload) == 0 {
		return false
	}
	*dst = payload
	return true
}

func singleAVIFItemInfo(info []byte, id uint16) bool {
	if len(info) < 6 || binary.BigEndian.Uint32(info) != 0 || binary.BigEndian.Uint16(info[4:]) != 1 {
		return false
	}
	seen := false
	ok := walkAVIFBoxes(info[6:], false, func(typ string, payload []byte) bool {
		if seen || typ != "infe" || len(payload) < 12 || binary.BigEndian.Uint32(payload) != 2<<24 ||
			binary.BigEndian.Uint16(payload[4:]) != id || binary.BigEndian.Uint16(payload[6:]) != 0 ||
			string(payload[8:12]) != "av01" {
			return false
		}
		seen = true
		return true
	})
	return ok && seen
}

func singleAVIFItemLocation(location []byte, id uint16) (uint64, uint64, bool) {
	if len(location) < 14 || binary.BigEndian.Uint32(location) != 0 ||
		binary.BigEndian.Uint16(location[6:]) != 1 || binary.BigEndian.Uint16(location[8:]) != id ||
		binary.BigEndian.Uint16(location[10:]) != 0 || location[5]&15 != 0 {
		return 0, 0, false
	}
	take := func(n int) (uint64, bool) {
		if (n != 0 && n != 4 && n != 8) || len(location) < n {
			return 0, false
		}
		v := uint64(0)
		for _, b := range location[:n] {
			v = v<<8 | uint64(b)
		}
		location = location[n:]
		return v, true
	}
	offsetSize, lengthSize, baseSize := int(location[4]>>4), int(location[4]&15), int(location[5]>>4)
	location = location[12:]
	base, ok := take(baseSize)
	if !ok || len(location) < 2 || binary.BigEndian.Uint16(location) != 1 {
		return 0, 0, false
	}
	location = location[2:]
	offset, ok := take(offsetSize)
	if !ok || offset > ^uint64(0)-base {
		return 0, 0, false
	}
	length, ok := take(lengthSize)
	return base + offset, length, ok && len(location) == 0
}

func singleAVIFFrameOBUs(data []byte) bool {
	sequence, frame := false, false
	for len(data) != 0 {
		header := data[0]
		data = data[1:]
		// Explicit length only, with no scalable/layer extension.
		if header&0x87 != 0x02 {
			return false
		}
		length, n := binary.Uvarint(data)
		if n <= 0 || n > 8 || length > uint64(len(data)-n) {
			return false
		}
		data = data[n:]
		body := data[:int(length)]
		data = data[int(length):]
		switch header >> 3 {
		case 1: // Sequence header with still_picture and reduced_still_picture_header.
			if sequence || frame || len(body) == 0 || body[0]&0x18 != 0x18 {
				return false
			}
			sequence = true
		case 6: // The sole frame, carrying both its header and tile data.
			if !sequence || frame || len(body) == 0 {
				return false
			}
			frame = true
		case 2, 5, 15: // Temporal delimiter, metadata and padding are not pictures.
		default:
			return false
		}
	}
	return sequence && frame
}

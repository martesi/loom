package media

import (
	"bytes"
	"encoding/binary"
	"image"
	"os"
	"testing"
)

func TestAVIFIgnoresBoxNamesInPayload(t *testing.T) {
	data, err := os.ReadFile("testdata/lightbox-exif.avif")
	if err != nil {
		t.Fatal(err)
	}
	original := decodeSelectedAVIFForTest(data)
	if original == nil {
		t.Fatal("missing selected AVIF baseline")
	}
	tags := []byte("moov irot imir clap")
	description := []byte("Loom synthetic AVIF")
	if len(description) != len(tags) || !bytes.Contains(data, description) {
		t.Fatal("missing or differently sized EXIF description")
	}
	for _, tc := range []struct {
		name string
		data []byte
	}{
		{"free payload", append(bytes.Clone(data), avifTestBox("free", tags)...)},
		{"EXIF description", bytes.Replace(data, description, tags, 1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wantR, wantG, wantB, wantA := original.At(16, 8).RGBA()
			for _, decode := range []func([]byte) image.Image{DecodeAVIFStill, decodeSelectedAVIFForTest} {
				img := decode(tc.data)
				if img == nil || img.Bounds() != image.Rect(0, 0, 32, 16) {
					t.Fatalf("unused payload bytes prevented decode: %v", img)
				}
				r, g, b, a := img.At(16, 8).RGBA()
				if r != wantR || g != wantG || b != wantB || a != wantA {
					t.Fatalf("unused payload bytes changed pixels: %d %d %d %d", r, g, b, a)
				}
			}
		})
	}
}

func TestAVIFStillLayoutUsesBoxBoundaries(t *testing.T) {
	meta := func(children ...[]byte) []byte {
		return avifTestBox("meta", append(make([]byte, 4), bytes.Join(children, nil)...))
	}
	property := func(typ string, payload []byte) []byte {
		return meta(avifTestBox("iprp", avifTestBox("ipco", avifTestBox(typ, payload))))
	}
	wideFree := append([]byte{0, 0, 0, 1, 'f', 'r', 'e', 'e'}, binary.BigEndian.AppendUint64(nil, 20)...)
	wideFree = append(wideFree, "irot"...)
	oversized := bytes.Clone(wideFree)
	binary.BigEndian.PutUint64(oversized[8:], ^uint64(0))
	toEnd := []byte{0, 0, 0, 0, 'm', 'd', 'a', 't', 'm', 'o', 'o', 'v'}
	var crop []byte
	for _, v := range []uint32{16, 1, 8, 1, 0, 1, 0, 1} {
		crop = binary.BigEndian.AppendUint32(crop, v)
	}
	ordinaryBrands := []byte("mif1miafzzaviszz") // "avis" crosses two brand words.
	for _, tc := range []struct {
		name   string
		brands []byte
		boxes  []byte
		want   bool
	}{
		{"cross-brand name", ordinaryBrands, meta(), true},
		{"actual sequence brand", []byte("mif1avis"), meta(), false},
		{"partial brand", []byte("mif1a"), meta(), false},
		{"movie", ordinaryBrands, append(meta(), avifTestBox("moov", avifTestBox("trak", nil))...), false},
		{"rotation", ordinaryBrands, property("irot", []byte{1}), false},
		{"mirroring", ordinaryBrands, property("imir", []byte{1}), false},
		{"crop", ordinaryBrands, property("clap", crop), false},
		{"opaque metadata", ordinaryBrands, meta(avifTestBox("free", avifTestBox("irot", []byte{1}))), true},
		{"opaque property", ordinaryBrands, property("free", []byte("imir")), true},
		{"large-size box", ordinaryBrands, append(meta(), wideFree...), true},
		{"largesize too large", ordinaryBrands, append(meta(), oversized...), false},
		{"truncated large-size header", ordinaryBrands, append(meta(), wideFree[:12]...), false},
		{"to-end data box", ordinaryBrands, append(meta(), toEnd...), true},
		{"nested to-end box", ordinaryBrands, meta(toEnd), false},
		{"invalid FullBox", ordinaryBrands, avifTestBox("meta", []byte{0, 0, 0, 1}), false},
		{"truncated property", ordinaryBrands, meta(avifTestBox("iprp", avifTestBox("ipco", []byte{0, 0, 0, 20, 'f', 'r', 'e', 'e'}))), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := avifStillLayout(tc.brands, tc.boxes); got != tc.want {
				t.Fatalf("still AVIF layout admissible = %t, want %t", got, tc.want)
			}
		})
	}
}

func avifTestBox(typ string, body []byte) []byte {
	box := make([]byte, 8, 8+len(body))
	binary.BigEndian.PutUint32(box, uint32(8+len(body)))
	copy(box[4:], typ)
	return append(box, body...)
}

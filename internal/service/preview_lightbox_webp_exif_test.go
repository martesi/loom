package service

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/image/webp"

	"loom/internal/store"
)

func webpTestChunk(name string, data []byte) []byte {
	chunk := append(binary.LittleEndian.AppendUint32([]byte(name), uint32(len(data))), data...)
	if len(data)&1 != 0 {
		chunk = append(chunk, 0)
	}
	return chunk
}

func webpEXIFTestFixture(raw []byte, size image.Point, flags byte, metadata ...[]byte) []byte {
	body := []byte("WEBP")
	if string(raw[12:16]) == "VP8X" {
		body = append(body, raw[12:]...)
		body[12] |= flags
	} else {
		canvas := make([]byte, 10)
		canvas[0] = flags
		var dims [4]byte
		binary.LittleEndian.PutUint32(dims[:], uint32(size.X-1))
		copy(canvas[4:7], dims[:3])
		binary.LittleEndian.PutUint32(dims[:], uint32(size.Y-1))
		copy(canvas[7:10], dims[:3])
		body = append(body, webpTestChunk("VP8X", canvas)...)
		body = append(body, raw[12:]...)
	}
	for _, chunk := range metadata {
		body = append(body, chunk...)
	}
	return append(binary.LittleEndian.AppendUint32([]byte("RIFF"), uint32(len(body))), body...)
}

// An unrelated IFD0 ImageDescription must not force a selected original
// through the background rendition renderer.
func webpDescriptionEXIF() []byte {
	return []byte{'I', 'I', 42, 0, 8, 0, 0, 0, 1, 0, 0x0e, 1, 2, 0, 4, 0, 0, 0, 'n', 'o', 't', 0, 0, 0, 0, 0}
}

func TestLightboxWebPNoOpEXIF(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	raw := previewFixture(t)
	control, err := webp.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	size := control.Bounds().Size()
	tag := func(orientation byte) []byte {
		exif := webpDescriptionEXIF()
		copy(exif[10:22], []byte{0x12, 1, 3, 0, 1, 0, 0, 0, orientation, 0, 0, 0})
		return exif
	}
	wrongType := tag(1)
	wrongType[12] = 2
	badCount := tag(1)
	badCount[14] = 2
	badOffset := tag(1)
	badOffset[4] = 0
	duplicateTag := append(append(bytes.Clone(tag(1)[:22]), tag(6)[10:22]...), 0, 0, 0, 0)
	duplicateTag[8] = 2
	valid := webpTestChunk("EXIF", webpDescriptionEXIF())
	for _, tc := range []struct {
		name     string
		flags    byte
		chunks   [][]byte
		original bool
	}{
		{"description-only", 0x08, [][]byte{valid}, true},
		{"normal-orientation", 0x08, [][]byte{webpTestChunk("EXIF", tag(1))}, true},
		{"prefixed-normal-orientation", 0x08, [][]byte{webpTestChunk("EXIF", append([]byte("Exif\x00\x00"), tag(1)...))}, true},
		{"rotate-90", 0x08, [][]byte{webpTestChunk("EXIF", tag(6))}, false},
		{"mirror", 0x08, [][]byte{webpTestChunk("EXIF", tag(2))}, false},
		{"invalid-orientation-value", 0x08, [][]byte{webpTestChunk("EXIF", tag(9))}, false},
		{"invalid-orientation-type", 0x08, [][]byte{webpTestChunk("EXIF", wrongType)}, false},
		{"invalid-orientation-count", 0x08, [][]byte{webpTestChunk("EXIF", badCount)}, false},
		{"invalid-ifd-offset", 0x08, [][]byte{webpTestChunk("EXIF", badOffset)}, false},
		{"conflicting-orientation-tags", 0x08, [][]byte{webpTestChunk("EXIF", duplicateTag)}, false},
		{"truncated-exif", 0x08, [][]byte{webpTestChunk("EXIF", tag(1)[:11])}, false},
		{"exif-missing", 0x08, nil, false},
		{"multiple-exif-chunks", 0x08, [][]byte{valid, webpTestChunk("EXIF", tag(6))}, false},
		{"icc-profile", 0x28, [][]byte{valid}, false},
		{"animation", 0x0a, [][]byte{valid}, false},
		{"unflagged-icc-chunk", 0x08, [][]byte{valid, webpTestChunk("ICCP", []byte("profile"))}, false},
		{"unflagged-animation-chunk", 0x08, [][]byte{valid, webpTestChunk("ANMF", nil)}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			encoded := webpEXIFTestFixture(raw, size, tc.flags, tc.chunks...)
			if got := decodeLightboxStill(encoded, ".webp"); got != nil {
				t.Fatal("non-selected direct decoder changed EXIF handling")
			}
			dir := t.TempDir()
			path := filepath.Join(dir, "image.webp")
			if err := os.WriteFile(path, encoded, 0600); err != nil {
				t.Fatal(err)
			}
			repo, err := store.Bootstrap(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer repo.Close()
			if _, err := repo.RegisterImages(t.Context()); err != nil {
				t.Fatal(err)
			}
			rows, err := repo.ListImages()
			if err != nil || len(rows) != 1 {
				t.Fatalf("register original: %d / %v", len(rows), err)
			}
			row := rows[0]
			s, err := OpenPreviewSession(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { <-s.Close() }()
			got, err := s.LookupLightboxRendition(t.Context(), PreviewRequest{ImageID: row.ID, Tier: 640}, row.FilePath, row.SourceRevision, row.SourceFingerprint)
			if !tc.original {
				if got.Image != nil || got.OriginalIssue != LightboxOriginalDecode {
					t.Fatalf("unsupported EXIF reached original pixels: outcome=%v reason=%v err=%v", got.Outcome, got.OriginalIssue, err)
				}
				if got.Diagnostic.String() != "stage=original_decode decoder=webp cause=decoder_rejected" {
					t.Fatalf("lost the original decoder cause: %s", got.Diagnostic)
				}
				return
			}
			if err != nil || got.Outcome != PreviewReady || got.Image == nil || got.Image.Bounds() != control.Bounds() || got.OriginalIssue != "" {
				t.Fatalf("selected original %v lost: outcome=%v reason=%v err=%v", control.Bounds(), got.Outcome, got.OriginalIssue, err)
			}
			for y := range size.Y {
				for x := range size.X {
					want := color.RGBAModel.Convert(control.At(x, y))
					if got.Image.At(x, y) != want {
						t.Fatalf("original pixel changed at (%d,%d): got %v, want %v", x, y, got.Image.At(x, y), want)
					}
				}
			}
		})
	}
}

func TestLightboxWebPNoOpEXIFDoesNotWidenBounds(t *testing.T) {
	raw := previewFixture(t)
	cfg, err := webp.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	exif := webpTestChunk("EXIF", webpDescriptionEXIF())
	for _, test := range []struct {
		size  image.Point
		limit int
	}{
		{image.Pt(cfg.Width-1, cfg.Height), lightboxSelectedStillPixelLimit},
		{image.Pt(cfg.Width, cfg.Height), cfg.Width*cfg.Height - 1},
		{image.Pt(maxPreviewAxis+1, 1), lightboxSelectedStillPixelLimit},
	} {
		data := webpEXIFTestFixture(raw, test.size, 0x08, exif)
		if got := decodeLightboxWebP(data, test.limit, true); got != nil {
			t.Fatalf("admitted canvas %v, frame %v, and limit %d", test.size, cfg, test.limit)
		}
	}
}

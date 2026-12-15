package nativeui

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
	"unsafe"

	"github.com/egoist/mygo/ui"
	"golang.org/x/sys/windows"
)

func TestWindowsLightboxWICProfile(t *testing.T) {
	if os.Getenv("LOOM_WINDOWS_WIC_PROFILE") != "1" {
		t.Skip("standalone decoder measurement")
	}
	magick, err := exec.LookPath("magick")
	if err != nil {
		t.Fatal(err)
	}
	for _, space := range []string{"sRGB", "CMYK"} {
		t.Run(space, func(t *testing.T) {
			fixture := filepath.Join(t.TempDir(), "profile.jpg")
			makeImage := exec.CommandContext(t.Context(), magick, "-size", "6000x4000", "gradient:red-blue",
				"-colorspace", space, "-sampling-factor", "4:4:4", "-interlace", "plane", "-quality", "90", fixture)
			if out, err := makeImage.CombinedOutput(); err != nil {
				t.Fatalf("synthetic progressive fixture: %v / %s", err, out)
			}
			for _, decoder := range []string{"go", "wic"} {
				child := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestWindowsLightboxWICProfileChild$", "-test.v")
				child.Env = append(os.Environ(), "LOOM_WIC_PROFILE_INPUT="+fixture, "LOOM_WIC_PROFILE_DECODER="+decoder)
				out, err := child.CombinedOutput()
				if err != nil {
					t.Fatalf("decode %s: %v / %s", decoder, err, out)
				}
				t.Logf("%s %s:\n%s", space, decoder, out)
			}
		})
	}
}

type lightboxProcessMemory struct {
	Size, PageFaults                                                                                uint32
	Peak, Working, PeakPagedPool, PagedPool, PeakNonPagedPool, NonPagedPool, Pagefile, PeakPagefile uintptr
}

func TestWindowsLightboxWICProfileChild(t *testing.T) {
	path := os.Getenv("LOOM_WIC_PROFILE_INPUT")
	if path == "" {
		t.Skip("profile child")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	get := windows.NewLazySystemDLL("psapi.dll").NewProc("GetProcessMemoryInfo")
	mem := func() lightboxProcessMemory {
		var info lightboxProcessMemory
		info.Size = uint32(unsafe.Sizeof(info))
		ok, _, err := get.Call(uintptr(windows.CurrentProcess()), uintptr(unsafe.Pointer(&info)), uintptr(info.Size))
		if ok == 0 {
			t.Fatal(err)
		}
		return info
	}
	runtime.GC()
	before := mem()
	start := time.Now()
	var pic image.Image
	switch os.Getenv("LOOM_WIC_PROFILE_DECODER") {
	case "go":
		pic, err = jpeg.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
	case "wic":
		pic = decodeLightboxJPEGWIC(t.Context(), data, 6000, 4000, 1)
	}
	if pic == nil || pic.Bounds().Size() != image.Pt(6000, 4000) {
		t.Fatal("full size not decoded")
	}
	top := color.RGBAModel.Convert(pic.At(3000, 100)).(color.RGBA)
	bottom := color.RGBAModel.Convert(pic.At(3000, 3900)).(color.RGBA)
	if top.R < 225 || top.B > 35 || bottom.B < 225 || bottom.R > 35 || top.A != 255 || bottom.A != 255 {
		t.Fatalf("color conversion differs: top=%v bottom=%v", top, bottom)
	}
	bitmap := ui.NewBitmap(pic)
	after := mem()
	runtime.KeepAlive(bitmap)
	t.Logf("source_bytes=%d bitmap=6000x4000 before_rss_kib=%d peak_rss_kib=%d after_rss_kib=%d elapsed_ms=%d",
		len(data), before.Working/1024, after.Peak/1024, after.Working/1024, time.Since(start).Milliseconds())
}

package nativeui

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"

	"loom/internal/service"
)

var (
	lightboxCOM                  = windows.NewLazySystemDLL("ole32.dll")
	lightboxCOMInit              = lightboxCOM.NewProc("CoInitializeEx")
	lightboxCOMClose             = lightboxCOM.NewProc("CoUninitialize")
	lightboxCOMCreate            = lightboxCOM.NewProc("CoCreateInstance")
	lightboxJPEGStream           = windows.NewLazySystemDLL("shlwapi.dll").NewProc("SHCreateMemStream")
	lightboxWICConvert           = windows.NewLazySystemDLL("windowscodecs.dll").NewProc("WICConvertBitmapSource")
	lightboxWICClass             = windows.GUID{Data1: 0xcacaf262, Data2: 0x9370, Data3: 0x4615, Data4: [8]byte{0xa1, 0x3b, 0x9f, 0x55, 0x39, 0xda, 0x4c, 0x0a}}
	lightboxWICInterface         = windows.GUID{Data1: 0xec5ec8a9, Data2: 0xc395, Data3: 0x4314, Data4: [8]byte{0x9c, 0x77, 0x54, 0xd7, 0xa9, 0x35, 0xff, 0x70}}
	lightboxJPEGDecoderClass     = windows.GUID{Data1: 0x9456a480, Data2: 0xe88b, Data3: 0x43ea, Data4: [8]byte{0x9e, 0x73, 0x0b, 0x2d, 0x9b, 0x71, 0xb1, 0xca}}
	lightboxJPEGDecoderInterface = windows.GUID{Data1: 0x9edde9e7, Data2: 0x8dee, Data3: 0x47ea, Data4: [8]byte{0x99, 0xdf, 0xe6, 0xfa, 0xf2, 0xed, 0x44, 0xbf}}
	lightboxWICRGBA              = windows.GUID{Data1: 0xf5c7ad2d, Data2: 0x6a8d, Data3: 0x43dd, Data4: [8]byte{0xa7, 0xa8, 0xa2, 0x99, 0x35, 0x26, 0x1a, 0xe9}}
	lightboxWICCMYK              = windows.GUID{Data1: 0x6fddc324, Data2: 0x4e03, Data3: 0x4bfe, Data4: [8]byte{0xb1, 0x85, 0x3d, 0x77, 0x76, 0x8d, 0xc9, 0x1c}}
)

func lightboxPlatformJPEG() service.OriginalJPEGDecoder {
	if lightboxWICConvert.Find() != nil || lightboxJPEGStream.Find() != nil {
		return nil
	}
	return decodeLightboxJPEGWIC
}

func lightboxWICMethod(object uintptr, index uintptr) uintptr {
	table := *(*uintptr)(unsafe.Pointer(object))
	return *(*uintptr)(unsafe.Pointer(table + index*unsafe.Sizeof(uintptr(0))))
}

func lightboxWICRelease(object uintptr) {
	syscall.SyscallN(lightboxWICMethod(object, 2), object)
}

func decodeLightboxJPEGWIC(ctx context.Context, data []byte, width, height, orientation int) image.Image {
	pixels := decodeWICJPEGRect(ctx, data, width, height, orientation, nil)
	if pixels == nil {
		return nil
	}
	return pixels
}

// WICRect fields use signed 32-bit INT in both Windows architectures.
type wicJPEGRect struct{ X, Y, Width, Height int32 }

// region is in the oriented source space. A nil region preserves the exact
// existing full-image decoder behavior for selected Lightbox originals.
func decodeWICJPEGRect(ctx context.Context, data []byte, width, height, orientation int, region *image.Rectangle) *image.RGBA {
	if len(data) == 0 || width < 1 || height < 1 || ctx.Err() != nil || orientation < 1 || orientation > 8 {
		return nil
	}
	defer func() { runtime.KeepAlive(data) }()
	// COM objects stay on the apartment thread until the last release.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if hr, _, _ := lightboxCOMInit.Call(0, 0); int32(hr) < 0 {
		return nil
	}
	defer lightboxCOMClose.Call()
	var factory uintptr
	if hr, _, _ := lightboxCOMCreate.Call(uintptr(unsafe.Pointer(&lightboxWICClass)), 0, 1,
		uintptr(unsafe.Pointer(&lightboxWICInterface)), uintptr(unsafe.Pointer(&factory))); int32(hr) < 0 || factory == 0 {
		return nil
	}
	defer lightboxWICRelease(factory)
	stream, _, _ := lightboxJPEGStream.Call(uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)))
	if stream == 0 {
		return nil
	}
	defer lightboxWICRelease(stream)
	var decoder uintptr
	// Use the in-box JPEG class, not a codec chosen from the registry.
	if hr, _, _ := lightboxCOMCreate.Call(uintptr(unsafe.Pointer(&lightboxJPEGDecoderClass)), 0, 1,
		uintptr(unsafe.Pointer(&lightboxJPEGDecoderInterface)), uintptr(unsafe.Pointer(&decoder))); int32(hr) < 0 || decoder == 0 {
		return nil
	}
	defer lightboxWICRelease(decoder)
	// IWICBitmapDecoder::Initialize, metadata on demand.
	if hr, _, _ := syscall.SyscallN(lightboxWICMethod(decoder, 4), decoder, stream, 0); int32(hr) < 0 {
		return nil
	}
	var frame uintptr
	if hr, _, _ := syscall.SyscallN(lightboxWICMethod(decoder, 13), decoder, 0, uintptr(unsafe.Pointer(&frame))); int32(hr) < 0 || frame == 0 {
		return nil
	}
	defer lightboxWICRelease(frame)
	var w, h uint32
	if hr, _, _ := syscall.SyscallN(lightboxWICMethod(frame, 3), frame, uintptr(unsafe.Pointer(&w)), uintptr(unsafe.Pointer(&h))); int32(hr) < 0 || int(w) != width || int(h) != height {
		return nil
	}
	source := frame
	if region == nil && orientation >= 5 {
		// The WIC flip rotator requests pixels in transpose order, whereas
		// JPEG supplies scanlines. Buffer once or the lazy rotator can
		// repeatedly decode the source and exceed the selected deadline.
		// IWICImagingFactory::CreateBitmapFromSource, WICBitmapCacheOnLoad.
		var cached uintptr
		hr, _, _ := syscall.SyscallN(lightboxWICMethod(factory, 18), factory,
			source, 2, uintptr(unsafe.Pointer(&cached)))
		if cached != 0 {
			defer lightboxWICRelease(cached)
		}
		if int32(hr) < 0 || cached == 0 || ctx.Err() != nil {
			return nil
		}
		source = cached
	}
	if orientation != 1 {
		// Apply each transform in sequence for mirrored quarter turns.
		transforms := [9][]uintptr{nil, nil, {8}, {2}, {16}, {1, 8}, {1}, {1, 16}, {3}}
		for _, transform := range transforms[orientation] {
			var rotate uintptr
			if hr, _, _ := syscall.SyscallN(lightboxWICMethod(factory, 13), factory, uintptr(unsafe.Pointer(&rotate))); int32(hr) < 0 || rotate == 0 {
				return nil
			}
			defer lightboxWICRelease(rotate)
			if hr, _, _ := syscall.SyscallN(lightboxWICMethod(rotate, 8), rotate, source, transform); int32(hr) < 0 {
				return nil
			}
			source = rotate
		}
	}
	// Match the existing unprofiled CMYK interpretation, rather than
	// asking WIC's automatic RGB transform to choose its own colors.
	config, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	cmyk := config.ColorModel == color.CMYKModel
	var format windows.GUID
	if hr, _, _ := syscall.SyscallN(lightboxWICMethod(source, 4), source, uintptr(unsafe.Pointer(&format))); int32(hr) < 0 {
		return nil
	}
	buffer := source
	if cmyk {
		if format != lightboxWICCMYK {
			return nil
		}
	} else if format != lightboxWICRGBA {
		var rgba uintptr
		if hr, _, _ := lightboxWICConvert.Call(uintptr(unsafe.Pointer(&lightboxWICRGBA)), source, uintptr(unsafe.Pointer(&rgba))); int32(hr) < 0 || rgba == 0 {
			return nil
		}
		defer lightboxWICRelease(rgba)
		buffer = rgba
	}
	if orientation >= 5 {
		width, height = height, width
	}
	if hr, _, _ := syscall.SyscallN(lightboxWICMethod(buffer, 3), buffer, uintptr(unsafe.Pointer(&w)), uintptr(unsafe.Pointer(&h))); int32(hr) < 0 || int(w) != width || int(h) != height || ctx.Err() != nil {
		return nil
	}
	var clip wicJPEGRect
	var clipPtr unsafe.Pointer
	if region != nil {
		if region.Empty() || !region.In(image.Rect(0, 0, width, height)) {
			return nil
		}
		clip = wicJPEGRect{int32(region.Min.X), int32(region.Min.Y), int32(region.Dx()), int32(region.Dy())}
		clipPtr = unsafe.Pointer(&clip)
		width, height = region.Dx(), region.Dy()
	}
	result := image.NewRGBA(image.Rect(0, 0, width, height))
	// CopyPixels receives the oriented rectangle after the rotation and
	// format conversion. WIC only writes the visible rectangle into Go.
	if hr, _, _ := syscall.SyscallN(lightboxWICMethod(buffer, 7), buffer, uintptr(clipPtr), uintptr(result.Stride), uintptr(len(result.Pix)), uintptr(unsafe.Pointer(&result.Pix[0]))); int32(hr) < 0 || ctx.Err() != nil {
		return nil
	}
	if cmyk {
		for y := 0; y < height; y++ {
			if ctx.Err() != nil {
				return nil
			}
			pixels := result.Pix[y*result.Stride : (y+1)*result.Stride]
			for i := 0; i < len(pixels); i += 4 {
				r, g, b := color.CMYKToRGB(pixels[i], pixels[i+1], pixels[i+2], pixels[i+3])
				pixels[i], pixels[i+1], pixels[i+2], pixels[i+3] = r, g, b, 255
			}
		}
	}
	return result
}

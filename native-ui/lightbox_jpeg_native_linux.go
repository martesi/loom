package nativeui

import (
	"context"
	"image"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"loom/internal/service"
)

type jpegPixbufAPI struct {
	create                          func(string, *uintptr) uintptr
	write                           func(uintptr, *byte, uintptr, *uintptr) int32
	close                           func(uintptr, *uintptr) int32
	get                             func(uintptr) uintptr
	width, height, stride, channels func(uintptr) int32
	pixels                          func(uintptr) unsafe.Pointer
	unref, freeError                func(uintptr)
}

var loadJPEGPixbuf = sync.OnceValue(func() *jpegPixbufAPI {
	h, err := purego.Dlopen("libgdk_pixbuf-2.0.so.0", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return nil
	}
	a := new(jpegPixbufAPI)
	bind := func(fn any, name string) bool {
		sym, err := purego.Dlsym(h, name)
		if err != nil {
			return false
		}
		purego.RegisterFunc(fn, sym)
		return true
	}
	if !bind(&a.create, "gdk_pixbuf_loader_new_with_type") ||
		!bind(&a.write, "gdk_pixbuf_loader_write") || !bind(&a.close, "gdk_pixbuf_loader_close") ||
		!bind(&a.get, "gdk_pixbuf_loader_get_pixbuf") || !bind(&a.width, "gdk_pixbuf_get_width") ||
		!bind(&a.height, "gdk_pixbuf_get_height") || !bind(&a.stride, "gdk_pixbuf_get_rowstride") ||
		!bind(&a.channels, "gdk_pixbuf_get_n_channels") || !bind(&a.pixels, "gdk_pixbuf_get_pixels") ||
		!bind(&a.unref, "g_object_unref") || !bind(&a.freeError, "g_error_free") {
		_ = purego.Dlclose(h)
		return nil
	}
	return a
})

func lightboxPlatformJPEG() service.OriginalJPEGDecoder {
	a := loadJPEGPixbuf()
	if a == nil {
		return nil
	}
	return a.decode
}

func (a *jpegPixbufAPI) decode(ctx context.Context, data []byte, w, h, orientation int) image.Image {
	if len(data) == 0 || ctx.Err() != nil {
		return nil
	}
	var failure uintptr
	defer func() {
		if failure != 0 {
			a.freeError(failure)
		}
	}()
	l := a.create("jpeg", &failure)
	if l == 0 {
		return nil
	}
	defer a.unref(l)
	written := a.write(l, &data[0], uintptr(len(data)), &failure)
	runtime.KeepAlive(data)
	if written == 0 {
		var closeFailure uintptr
		a.close(l, &closeFailure)
		if closeFailure != 0 {
			a.freeError(closeFailure)
		}
		return nil
	}
	if a.close(l, &failure) == 0 || ctx.Err() != nil {
		return nil
	}
	p := a.get(l)
	if p == 0 || int(a.width(p)) != w || int(a.height(p)) != h {
		return nil
	}
	stride, n := int(a.stride(p)), int(a.channels(p))
	raw := a.pixels(p)
	if raw == nil || n < 3 || n > 4 || stride < w*n || stride > w*n+4 {
		return nil
	}
	src := unsafe.Slice((*byte)(raw), stride*(h-1)+w*n)
	dx, dy := w, h
	if orientation >= 5 {
		dx, dy = h, w
	}
	out := image.NewRGBA(image.Rect(0, 0, dx, dy))
	for y := 0; y < dy; y++ {
		if ctx.Err() != nil {
			return nil
		}
		for x := 0; x < dx; x++ {
			sx, sy := x, y
			switch orientation {
			case 2:
				sx = w - 1 - x
			case 3:
				sx, sy = w-1-x, h-1-y
			case 4:
				sy = h - 1 - y
			case 5:
				sx, sy = y, x
			case 6:
				sx, sy = y, h-1-x
			case 7:
				sx, sy = w-1-y, h-1-x
			case 8:
				sx, sy = w-1-y, x
			}
			i, j := sy*stride+sx*n, y*out.Stride+x*4
			copy(out.Pix[j:j+3], src[i:i+3])
			out.Pix[j+3] = 255
		}
	}
	return out
}

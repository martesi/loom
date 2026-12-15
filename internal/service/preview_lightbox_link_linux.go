package service

import (
	"os"

	"golang.org/x/sys/unix"
)

// Follow the selected link from its pinned repo, including outside it.
// O_PATH acquires metadata without invoking FIFO/device open behavior.
func pinLightboxLinkTarget(root *confinedPreview, relative string) (file *os.File, err error) {
	dir, err := root.root.Open(".")
	if err != nil {
		return nil, err
	}
	defer func() {
		if closeErr := dir.Close(); closeErr != nil {
			if file != nil {
				closeErr = joinRenditionErrors(file.Close(), closeErr)
				file = nil
			}
			err = joinRenditionErrors(err, closeErr)
		}
	}()
	fd, err := unix.Openat2(int(dir.Fd()), relative, &unix.OpenHow{
		Flags:   unix.O_PATH | unix.O_CLOEXEC,
		Resolve: unix.RESOLVE_NO_MAGICLINKS,
	})
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), "linked Lightbox original"), nil
}

func openPinnedLightboxLinkTarget(root *confinedPreview, pinned *os.File) (*os.File, error) {
	return reopenPreviewFile(root, pinned)
}

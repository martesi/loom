package service

import (
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

// File IDs can be reused after deletion. Birth time stays stable for in-place
// writes and prevents an old durable approval following a reused inode.
func pickedLinkFileStamp(file *os.File, id string) (string, error) {
	var info unix.Statx_t
	if err := unix.Statx(int(file.Fd()), "", unix.AT_EMPTY_PATH, unix.STATX_BTIME, &info); err != nil || info.Mask&unix.STATX_BTIME == 0 {
		return "", errPickedLinkUnstableIdentity
	}
	return fmt.Sprintf("%s:%d:%d", id, info.Btime.Sec, info.Btime.Nsec), nil
}

func openPickedLinkData(root *confinedPreview, _ string, pinned *os.File) (*os.File, func() error, error) {
	file, err := reopenPreviewFile(root, pinned)
	if err != nil {
		return nil, nil, err
	}
	return file, file.Close, nil
}

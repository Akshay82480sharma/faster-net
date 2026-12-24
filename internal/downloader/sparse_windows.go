//go:build windows

package downloader

import (
	"os"

	"golang.org/x/sys/windows"
)

// FSCTL_SET_SPARSE sets the sparse attribute on an NTFS file so huge multi-gigabyte
// downloads allocate instantly in 0ms without zeroing clusters or disk freeze.
const fsctlSetSparse = 0x000900c4

func makeSparse(f *os.File) {
	if f == nil {
		return
	}
	var bytesReturned uint32
	_ = windows.DeviceIoControl(
		windows.Handle(f.Fd()),
		fsctlSetSparse,
		nil, 0,
		nil, 0,
		&bytesReturned,
		nil,
	)
}

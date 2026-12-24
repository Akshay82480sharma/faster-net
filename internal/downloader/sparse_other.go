//go:build !windows

package downloader

import "os"

func makeSparse(f *os.File) {}

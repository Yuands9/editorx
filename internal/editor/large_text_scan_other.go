//go:build !windows

package editor

import "os"

func openLargeScanReaders(_ *os.File, _ os.FileInfo, _ largeFileVersion, _ int) []*os.File {
	return nil
}

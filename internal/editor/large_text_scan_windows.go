package editor

import (
	"os"

	"golang.org/x/sys/windows"
)

var reopenLargeScanFile = windows.NewLazySystemDLL("kernel32.dll").NewProc("ReOpenFile")

func openLargeScanReaders(source *os.File, info os.FileInfo, version largeFileVersion, workers int) []*os.File {
	if workers <= 1 || version == (largeFileVersion{}) {
		return nil
	}
	readers := make([]*os.File, 0, workers)
	for range workers {
		// Reopen the original file object by handle. Reopening by name could
		// bind a later segment to a replacement placed at the same path.
		raw, _, _ := reopenLargeScanFile.Call(source.Fd(), windows.GENERIC_READ,
			windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, 0)
		if windows.Handle(raw) == windows.InvalidHandle {
			closeLargeScanReaders(readers)
			return nil
		}
		reader := os.NewFile(raw, source.Name())
		readers = append(readers, reader)
		current, err := reader.Stat()
		if err != nil || !sameTextFile(info, current) || version != largeTextVersion(reader, current) {
			closeLargeScanReaders(readers)
			return nil
		}
	}
	return readers
}

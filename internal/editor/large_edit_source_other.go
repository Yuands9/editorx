//go:build !windows && !darwin

package editor

import "os"

func largeTextVersion(_ *os.File, _ os.FileInfo) largeFileVersion { return largeFileVersion{} }

func largeIndexFileIdentity(_ *os.File, _ os.FileInfo, _ largeFileVersion, _ string) [32]byte {
	return [32]byte{}
}

func openStableLargeText(_ *os.File, _ string) *os.File { return nil }

func replaceLargeEditFile(temporary, target string) error {
	return replaceSavedFile(temporary, target)
}

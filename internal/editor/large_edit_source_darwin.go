package editor

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/unix"
)

func largeTextVersion(_ *os.File, info os.FileInfo) largeFileVersion {
	if stat, ok := info.Sys().(*syscall.Stat_t); ok {
		return largeFileVersion{change: stat.Ctimespec.Sec, fraction: stat.Ctimespec.Nsec}
	}
	return largeFileVersion{}
}

func largeIndexFileIdentity(file *os.File, info os.FileInfo, version largeFileVersion, _ string) [32]byte {
	current, err := file.Stat()
	if err != nil || !sameTextFile(info, current) || largeTextVersion(file, current) != version {
		return [32]byte{}
	}
	stat, ok := current.Sys().(*syscall.Stat_t)
	if !ok {
		return [32]byte{}
	}
	var volume unix.Statfs_t
	if unix.Fstatfs(int(file.Fd()), &volume) != nil || volume.Flags&unix.MNT_LOCAL == 0 ||
		string(volume.Fstypename[:5]) != "apfs\x00" {
		return [32]byte{}
	}
	var identity [32]byte
	binary.LittleEndian.PutUint64(identity[:], stat.Ino)
	binary.LittleEndian.PutUint64(identity[8:], uint64(stat.Birthtimespec.Sec))
	binary.LittleEndian.PutUint32(identity[16:], uint32(stat.Birthtimespec.Nsec))
	binary.LittleEndian.PutUint32(identity[20:], stat.Gen)
	binary.LittleEndian.PutUint32(identity[24:], uint32(volume.Fsid.Val[0]))
	binary.LittleEndian.PutUint32(identity[28:], uint32(volume.Fsid.Val[1]))
	return identity
}

func openStableLargeText(file *os.File, _ string) *os.File {
	// A copy-on-write clone preserves the original bytes without keeping
	// other applications from writing. Unsupported volumes use staging.
	dir, err := os.MkdirTemp("", "editorx-text-")
	if err != nil {
		return nil
	}
	defer os.Remove(dir)
	path := filepath.Join(dir, "original")
	if err := unix.Fclonefileat(int(file.Fd()), unix.AT_FDCWD, path, 0); err != nil {
		return nil
	}
	clone, err := os.Open(path)
	removeErr := os.Remove(path)
	if err != nil {
		return nil
	}
	if removeErr != nil {
		clone.Close()
		return nil
	}
	return clone
}

func replaceLargeEditFile(temporary, target string) error {
	return replaceSavedFile(temporary, target)
}

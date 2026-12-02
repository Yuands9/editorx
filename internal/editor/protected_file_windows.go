package editor

import (
	"errors"
	"os"
	"syscall"
)

func protectedPathID(path string) string { return editorPathKey(path) }

func publishNewProtectedFile(temporary, target string) error {
	from, err := syscall.UTF16PtrFromString(temporary)
	if err != nil {
		return err
	}
	to, err := syscall.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	return syscall.MoveFile(from, to)
}

func verifyProtectedFileLinks(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	var info syscall.ByHandleFileInformation
	if err := syscall.GetFileInformationByHandle(syscall.Handle(file.Fd()), &info); err != nil {
		return err
	}
	if info.NumberOfLinks != 1 {
		return errors.New(uiText("此文件有多个硬链接。请复制到独立文件后再加密。"))
	}
	return nil
}

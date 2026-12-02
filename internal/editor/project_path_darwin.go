package editor

import "syscall"

func projectPathModeFor(root string) projectPathMode {
	const pcCaseSensitive = 11 // _PC_CASE_SENSITIVE in Darwin's sys/unistd.h
	sensitive, err := syscall.Pathconf(root, pcCaseSensitive)
	// If a filesystem cannot report its rules, keep distinct names intact.
	return projectPathMode{caseSensitive: err != nil || sensitive != 0}
}

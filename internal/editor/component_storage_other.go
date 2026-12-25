//go:build !windows

package editor

func componentRuntimeInUse(string, string) bool { return false }

//go:build !windows

package editor

func fixedRuntimeVolumes() []string         { return nil }
func registeredIDERuntimes(string) []string { return nil }

//go:build !windows && !darwin

package editor

func fixedRuntimeVolumes() []string         { return nil }
func registeredIDERuntimes(string) []string { return nil }

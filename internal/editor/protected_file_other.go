//go:build !windows && !darwin

package editor

import "os"

func protectedPathID(path string) string { return editorPathKey(path) }

func publishNewProtectedFile(temporary, target string) error { return os.Link(temporary, target) }

func verifyProtectedFileLinks(string) error { return nil }

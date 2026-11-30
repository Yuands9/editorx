//go:build !windows

package editor

import "os"

func publishNewProtectedFile(temporary, target string) error { return os.Link(temporary, target) }

func verifyProtectedFileLinks(string) error { return nil }

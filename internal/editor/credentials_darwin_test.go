package editor

import (
	"crypto/rand"
	"os"
)

func init() {
	// The normal test suite must not read, write, or prompt for real login
	// Keychain credentials. Native integration is explicitly opt-in.
	if os.Getenv("EDITORX_TEST_KEYCHAIN") == "1" {
		return
	}
	var testingKey [32]byte
	if _, err := rand.Read(testingKey[:]); err != nil {
		panic(err)
	}
	loadWrappingKey = func(bool) ([]byte, error) { return append([]byte(nil), testingKey[:]...), nil }
}

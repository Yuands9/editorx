package editor

/*
#cgo LDFLAGS: -framework AppKit -framework Security
#include <stddef.h>
int editorx_add_wrapping_key(const void *,size_t);
long editorx_copy_password(const char *,size_t);
int editorx_clear_password(long generation);
*/
import "C"

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"unsafe"

	"github.com/vivaui/viva/app"
)

func windowsAIKey(value []byte, encrypt bool) ([]byte, error) { return windowsUserData(value, encrypt) }

func windowsUserData(value []byte, encrypt bool) ([]byte, error) {
	if len(value) == 0 {
		return nil, nil
	}
	key, err := loadWrappingKey(encrypt)
	if err != nil {
		return nil, err
	}
	defer clear(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	if encrypt {
		return aead.Seal(nil, nil, value, nil), nil
	}
	return aead.Open(nil, nil, value, nil)
}

// Headless tests supply an ephemeral wrapping key to keep the user's
// login Keychain isolated from test data.
var loadWrappingKey = loadKeychainWrappingKey

func loadKeychainWrappingKey(create bool) ([]byte, error) {
	const service, account = "com.yuands9.editorx", "account-wrapping-key-v1"
	key, err := app.LoadSecret(service, account)
	if create && errors.Is(err, app.ErrSecretNotFound) {
		var fresh [32]byte
		_, err = rand.Read(fresh[:])
		if err != nil {
			return nil, err
		}
		status := C.editorx_add_wrapping_key(unsafe.Pointer(&fresh[0]), C.size_t(len(fresh)))
		clear(fresh[:])
		if status != 0 {
			return nil, fmt.Errorf("macOS Keychain: OSStatus %d", status)
		}
		key, err = app.LoadSecret(service, account)
	}
	if err != nil {
		return nil, err
	}
	return key, nil
}

func setPasswordClipboard(value string, native bool) (func() bool, error) {
	if !native {
		if err := app.SetClipboardText(value); err != nil {
			return nil, err
		}
		return func() bool {
			current, err := app.ClipboardText()
			return err == nil && (current != value || app.SetClipboardText("") == nil)
		}, nil
	}
	generation := C.editorx_copy_password((*C.char)(unsafe.Pointer(unsafe.StringData(value))), C.size_t(len(value)))
	if generation < 0 {
		return nil, errors.New(uiText("无法写入剪贴板"))
	}
	return func() bool { return C.editorx_clear_password(generation) != 0 }, nil
}

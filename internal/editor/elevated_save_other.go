//go:build !windows

package editor

import (
	"context"
	"os"
)

func runElevatedSave(args []string) int                        { return 1 }
func canElevateSave(doc document, path string, err error) bool { return false }
func (doc *document) saveElevated(ctx context.Context, value string, history *localHistoryStore) error {
	return os.ErrPermission
}

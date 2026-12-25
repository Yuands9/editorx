package plugins_test

import (
	"os"
	"testing"

	"github.com/Yuands9/editorx/internal/plugins"
	"github.com/Yuands9/editorx/internal/pluginworker"
)

func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == plugins.WorkerArgument {
		pluginworker.Run(os.Stdin, os.Stdout)
		return
	}
	os.Exit(m.Run())
}

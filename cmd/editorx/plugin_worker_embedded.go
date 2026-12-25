//go:build !editorx_ondemand

package main

import (
	"os"

	"github.com/Yuands9/editorx/internal/plugins"
	"github.com/Yuands9/editorx/internal/pluginworker"
)

func runEmbeddedPluginWorker() bool {
	if len(os.Args) != 2 || os.Args[1] != plugins.WorkerArgument {
		return false
	}
	pluginworker.Run(os.Stdin, os.Stdout)
	return true
}

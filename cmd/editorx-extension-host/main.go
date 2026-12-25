package main

import (
	"os"

	"github.com/Yuands9/editorx/internal/plugins"
	"github.com/Yuands9/editorx/internal/pluginworker"
)

func main() {
	if len(os.Args) != 2 || os.Args[1] != plugins.WorkerArgument {
		os.Exit(2)
	}
	pluginworker.Run(os.Stdin, os.Stdout)
}

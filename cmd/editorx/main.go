package main

import (
	"os"

	"github.com/Yuands9/editorx/internal/editor"
	"github.com/Yuands9/editorx/internal/plugins"
)

func main() {
	if len(os.Args) == 2 && os.Args[1] == plugins.WorkerArgument {
		plugins.Worker(os.Stdin, os.Stdout)
		return
	}
	editor.Run(os.Args[1:])
}

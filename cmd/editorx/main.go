package main

import (
	"os"

	"github.com/Yuands9/editorx/internal/editor"
)

func main() {
	if runEmbeddedPluginWorker() {
		return
	}
	editor.Run(os.Args[1:])
}

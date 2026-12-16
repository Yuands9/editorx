package main

import (
	"os"

	"github.com/Yuands9/editorx/internal/plugins"
)

func main() {
	if len(os.Args) != 2 || os.Args[1] != plugins.WorkerArgument {
		os.Exit(2)
	}
	plugins.Worker(os.Stdin, os.Stdout)
}

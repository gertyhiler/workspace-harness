package main

import (
	"github.com/gertyhiler/workspace-harness/internal/app"
	"os"
)

func main() { os.Exit(app.Run(os.Args[1:])) }

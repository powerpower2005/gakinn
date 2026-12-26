package main

import (
	"os"

	"github.com/powerpower2005/gakinn/internal/cli"
)

func main() { os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr)) }

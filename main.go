package main

import (
	"os"

	"github.com/mars/marspi-cli/cmd"
	"github.com/mars/marspi-cli/internal/config"
)

func main() {
	os.Exit(cmd.Execute(config.Load(), os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

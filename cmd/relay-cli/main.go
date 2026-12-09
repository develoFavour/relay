// relay is the command-line client for a Relay API.
package main

import (
	"os"

	"github.com/develoFavour/relay/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}

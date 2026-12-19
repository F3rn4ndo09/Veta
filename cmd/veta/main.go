// Command veta is the Veta ERP binary: serve | migrate | admin.
package main

import (
	"fmt"
	"os"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: veta <serve|migrate|admin> [flags]")
		return 2
	}
	switch args[0] {
	case "serve":
		return runServe(args[1:])
	case "migrate":
		return runMigrate(args[1:])
	case "admin":
		return runAdmin(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\nusage: veta <serve|migrate|admin> [flags]\n", args[0])
		return 2
	}
}

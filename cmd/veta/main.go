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
		return runStub("admin")
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\nusage: veta <serve|migrate|admin> [flags]\n", args[0])
		return 2
	}
}

// runStub keeps the subcommand surface stable until later tasks fill it in.
func runStub(name string) int {
	fmt.Fprintf(os.Stderr, "veta %s: not implemented yet\n", name)
	return 2
}

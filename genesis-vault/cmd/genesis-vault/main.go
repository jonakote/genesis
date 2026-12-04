package main

import (
	"flag"
	"fmt"
	"io"
	"os"
)

const version = "0.0.0-scaffold"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("genesis-vault", flag.ContinueOnError)
	flags.SetOutput(stderr)
	showVersion := flags.Bool("version", false, "print the scaffold version")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(stderr, "unexpected positional arguments")
		return 2
	}
	if *showVersion {
		fmt.Fprintf(stdout, "genesis-vault %s (build-only scaffold)\n", version)
		return 0
	}
	fmt.Fprintln(stderr, "genesis-vault is not implemented; refusing to serve or store secrets")
	return 2
}

// Command aqueduct-helper is the local program behind Aqueduct Library.
//
// It speaks the Model Context Protocol over standard input and output, uses
// only Go's standard library, and never opens a network connection.
package main

import (
	"fmt"
	"os"
)

// version is replaced at build time by tools/pack.
var version = "dev"

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--version" {
		fmt.Println(version)
		return
	}
	if err := serve(os.Stdin, os.Stdout, tools()); err != nil {
		fmt.Fprintln(os.Stderr, "aqueduct-helper:", err)
		os.Exit(1)
	}
}

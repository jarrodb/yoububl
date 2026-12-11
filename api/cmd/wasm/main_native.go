//go:build !(js && wasm)

package main

import (
	"fmt"
	"os"
)

// main outside js/wasm says how to build the command, so the package still
// compiles, vets and tests on the host.
func main() {
	fmt.Fprintln(os.Stderr, "build with GOOS=js GOARCH=wasm")
	os.Exit(2)
}

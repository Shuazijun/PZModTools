package main

import (
	"fmt"
	"os"

	"pzmodtools/internal/steamugc"
	"pzmodtools/internal/uilang"
)

func main() {
	uilang.Set(uilang.Detect())
	if err := steamugc.RunWorkerStdio(os.Stdin, os.Stdout, steamugc.OpenClient); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		os.Exit(1)
	}
}

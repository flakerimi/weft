package main

import (
	"flag"
	"fmt"
	"io"
	"runtime"

	"github.com/flakerimi/weft"
)

func versionCmd(args []string, stdout, stderr io.Writer) int {
	const usage = "usage is weft version."
	fl := flag.NewFlagSet("version", flag.ContinueOnError)
	fl.SetOutput(io.Discard)
	if code, done := flagsFailed(fl.Parse(args), "version", usage, stdout, stderr); done {
		return code
	}
	if fl.NArg() > 0 {
		fmt.Fprintf(stderr, "weft version: %q is not a flag; %s\n", fl.Arg(0), usage)
		return 2
	}
	fmt.Fprintf(stdout, "weft %s (%s/%s)\n", weft.Version, runtime.GOOS, runtime.GOARCH)
	return 0
}

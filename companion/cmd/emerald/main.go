package main

import (
	"flag"
	"fmt"
	"os"
	"runtime/debug"
)

func main() {
	version := flag.Bool("version", false, "print the companion build version")
	flag.Parse()
	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	if !*version {
		flag.Usage()
		return
	}
	build := "devel"
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		build = info.Main.Version
	}
	fmt.Println("emerald", build)
}

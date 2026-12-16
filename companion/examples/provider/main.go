// Command provider emits one synthetic quota snapshot, or checks one from stdin.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/betothewizard/emerald/companion/internal/plugin"
)

func main() {
	check := flag.Bool("check", false, "validate one snapshot from stdin")
	flag.Parse()
	if *check {
		if _, err := plugin.ReadSnapshot(os.Stdin); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	fmt.Println(`{"version":1,"observedAt":1800000000,"source":"ok","primary":{"usedPercent":0,"windowDurationMins":300,"resetsAt":null},"secondary":null}`)
}

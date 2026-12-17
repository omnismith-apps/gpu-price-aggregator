// Command gpu-price-aggregator polls GPU price sources and writes the offers into Omnismith.
package main

import (
	"fmt"
	"os"
)

// version is set at build time through -ldflags.
var version = "dev"

func main() {
	if len(os.Args) == 2 && os.Args[1] == "version" {
		fmt.Println(version)
		return
	}
	fmt.Fprintln(os.Stderr, "usage: gpu-price-aggregator version")
	os.Exit(1)
}

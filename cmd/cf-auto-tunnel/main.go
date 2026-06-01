package main

import (
	"os"
)

func main() {
	os.Exit(runMain(stripPluginCommandTokens(os.Args[1:])))
}

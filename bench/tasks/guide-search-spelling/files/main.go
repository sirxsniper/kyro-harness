package main

import (
	"fmt"
	"os"

	"example.com/relay/internal/settings"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: relay host:port")
		os.Exit(2)
	}
	c, err := settings.ParseConfiguration(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("relaying to %s on %d\n", c.Host, c.Port)
}

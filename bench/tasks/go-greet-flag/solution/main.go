package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
)

func greeting(name string) string {
	return "Hello, " + name
}

func main() {
	name := flag.String("name", "world", "who to greet")
	shout := flag.Bool("shout", false, "greet in capitals")
	flag.Parse()
	g := greeting(*name)
	if *shout {
		g = strings.ToUpper(g) + "!"
	}
	fmt.Fprintln(os.Stdout, g)
}

package main

import (
	"flag"
	"fmt"
	"os"
)

func greeting(name string) string {
	return "Hello, " + name
}

func main() {
	name := flag.String("name", "world", "who to greet")
	flag.Parse()
	fmt.Fprintln(os.Stdout, greeting(*name))
}

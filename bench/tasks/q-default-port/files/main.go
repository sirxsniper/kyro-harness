package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
)

func main() {
	port := flag.Int("port", 0, "port to listen on")
	flag.Parse()
	env := map[string]string{}
	for _, kv := range os.Environ() {
		if k, v, ok := strings.Cut(kv, "="); ok {
			env[k] = v
		}
	}
	fmt.Printf("would listen on :%d\n", listenPort(env, *port))
}

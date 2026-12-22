// Command status serves the status page.
package main

import (
	"flag"
	"log"
	"net/http"

	"status/internal/beat"
	"status/internal/hub"
	"status/internal/web"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:3222", "where to listen")
	flag.Parse()
	h := hub.New()
	defer beat.Start(h).Stop()
	log.Fatal(http.ListenAndServe(*addr, web.Handler(h)))
}

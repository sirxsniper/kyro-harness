// Command fakemodel runs the scripted fake model server of Kyro Desktop's
// tests (package fakemodel) on its own, for the E2E runs and by hand.
//
//	fakemodel [-addr 127.0.0.1:0] [-script file.json] [-bodies] [-log]
//
// Its first line on standard output is the server's base URL
// (http://127.0.0.1:<port>/v1); it runs until standard input closes or it
// is interrupted. Scripts can be replaced while it runs:
// PUT /_fake/script.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"

	"github.com/sirxsniper/kyro-harness/desktop/test/fakemodel"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:0", "where to listen (127.0.0.1 only; :0 takes a free port)")
	script := flag.String("script", "", "the script to play (JSON); none: every request is answered \"OK.\"")
	bodies := flag.Bool("bodies", false, "keep each request's whole body for /_fake/requests")
	logReq := flag.Bool("log", false, "one line per request on standard error")
	stdin := flag.Bool("stdin", true, "end when standard input closes")
	flag.Parse()
	o := fakemodel.Options{Addr: *addr, KeepBodies: *bodies}
	if *script != "" {
		sc, err := fakemodel.LoadScript(*script)
		if err != nil {
			fmt.Fprintln(os.Stderr, "fakemodel:", err)
			os.Exit(2)
		}
		o.Script = sc
	}
	if *logReq {
		o.Log = os.Stderr
	}
	s, err := fakemodel.Start(o)
	if err != nil {
		fmt.Fprintln(os.Stderr, "fakemodel:", err)
		os.Exit(1)
	}
	fmt.Println(s.URL())
	end := make(chan os.Signal, 1)
	signal.Notify(end, os.Interrupt)
	if *stdin {
		go func() {
			io.Copy(io.Discard, os.Stdin)
			end <- os.Interrupt
		}()
	}
	<-end
	s.Close()
}

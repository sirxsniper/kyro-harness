// Command parcels says whether the carrier takes a shipment.
package main

import (
	"fmt"
	"os"

	"parcels/check"
	"parcels/settings"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: parcels FILE")
		os.Exit(2)
	}
	s, err := settings.Load("parcels.conf")
	if err == nil {
		var b []byte
		if b, err = os.ReadFile(os.Args[1]); err == nil {
			fmt.Println(check.Text(string(b), s))
			return
		}
	}
	fmt.Fprintln(os.Stderr, "parcels:", err)
	os.Exit(1)
}

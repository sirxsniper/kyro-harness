package main

import (
	"fmt"
	"os"

	"ledger/internal/app"
)

func main() {
	if err := app.Run(os.Args[1:], "data/invoices.csv", os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "ledger:", err)
		os.Exit(1)
	}
}

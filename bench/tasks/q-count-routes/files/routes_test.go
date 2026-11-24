package main

import (
	"net/http"
	"testing"
)

func TestMux(t *testing.T) {
	mux := newMux()
	mux.HandleFunc("GET /test-only", ok)
	_ = http.Handler(mux)
}

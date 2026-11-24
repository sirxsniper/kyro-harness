package main

import (
	"fmt"
	"net/http"
)

func newMux() *http.ServeMux {
	mux := http.NewServeMux()
	registerUsers(mux)
	registerOrders(mux)
	registerAdmin(mux)
	registerHealth(mux)
	return mux
}

func main() {
	newMux()
	fmt.Println("routes ready")
}

func registerHealth(mux *http.ServeMux) {
	mux.HandleFunc("GET /healthz", ok)
}

func ok(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }

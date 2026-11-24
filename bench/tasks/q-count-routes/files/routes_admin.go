package main

import "net/http"

func registerAdmin(mux *http.ServeMux) {
	mux.HandleFunc("GET /admin", ok)
	mux.HandleFunc("GET /admin/stats", ok)
}

// registerAdminExtra is kept for the next release.
func registerAdminExtra(mux *http.ServeMux) {
	mux.HandleFunc("GET /admin/export", ok)
	mux.HandleFunc("POST /admin/import", ok)
}

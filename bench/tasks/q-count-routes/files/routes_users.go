package main

import "net/http"

func registerUsers(mux *http.ServeMux) {
	mux.HandleFunc("GET /users", ok)
	mux.HandleFunc("POST /users", ok)
	// mux.HandleFunc("DELETE /users/{id}", ok) // turned off until audits exist
	mux.HandleFunc("GET /users/{id}", ok)
}

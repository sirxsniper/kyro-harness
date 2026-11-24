package main

import "net/http"

func registerOrders(mux *http.ServeMux) {
	mux.HandleFunc("GET /orders", ok)
	/*
		mux.HandleFunc("POST /orders/{id}/refund", ok)
	*/
	mux.HandleFunc("POST /orders", ok)
}

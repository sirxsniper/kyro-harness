// Package web is the status page's HTTP side.
package web

import (
	"io"
	"net/http"

	"status/internal/hub"
)

const maxMessage = 2000

// Handler serves the page of h.
func Handler(h *hub.Hub) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /events", func(w http.ResponseWriter, r *http.Request) { events(h, w, r) })
	mux.HandleFunc("POST /publish", func(w http.ResponseWriter, r *http.Request) { publish(h, w, r) })
	return mux
}

func publish(h *hub.Hub, w http.ResponseWriter, r *http.Request) {
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxMessage))
	if err != nil || len(b) == 0 {
		http.Error(w, "a message has 1 to 2000 bytes", http.StatusBadRequest)
		return
	}
	h.Publish(string(b))
	w.WriteHeader(http.StatusNoContent)
}

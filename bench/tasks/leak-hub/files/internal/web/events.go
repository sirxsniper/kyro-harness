package web

import (
	"fmt"
	"net/http"
	"strings"

	"status/internal/hub"
)

// events keeps a visitor's stream open until they leave.
func events(h *hub.Hub, w http.ResponseWriter, r *http.Request) {
	s := h.Subscribe()
	defer s.Close()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	out := http.NewResponseController(w)
	out.Flush()
	for m := range s.C() {
		// A message of several lines is several data lines of one event.
		if _, err := fmt.Fprintf(w, "data: %s\n\n", strings.ReplaceAll(m, "\n", "\ndata: ")); err != nil {
			return
		}
		out.Flush()
	}
}

cat >w.tmp <<'END'
	for {
		select {
		case <-r.Context().Done():
			return
		case m, ok := <-s.C():
			if !ok {
				return
			}
			// A message of several lines is several data lines of one event.
			if _, err := fmt.Fprintf(w, "data: %s\n\n", strings.ReplaceAll(m, "\n", "\ndata: ")); err != nil {
				return
			}
			out.Flush()
		}
	}
}
END
sed '/^	for m := range/,$d' internal/web/events.go | cat - w.tmp >e.tmp
mv e.tmp internal/web/events.go
rm w.tmp

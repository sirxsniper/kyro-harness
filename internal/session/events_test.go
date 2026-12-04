package session

import (
	"os"
	"path/filepath"
	"testing"
)

// Every record of a kind comes back in order, and a log read in parts goes
// on from where the last read stopped: a line still being written is left
// for the next read, never lost.
func TestEventsFromGoesOnWhereItStopped(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.jsonl")
	whole := `{"t":"2026-12-04T10:00:00Z","kind":"state","data":{"n":1}}` + "\n" +
		`{"t":"2026-12-04T10:00:01Z","kind":"user","msg":{"role":"user","content":"\"kind\":\"state\""}}` + "\n"
	part := `{"t":"2026-12-04T10:00:02Z","kind":"state","data":{"n":`
	os.WriteFile(p, []byte(whole+part), 0o600)
	got, at := EventsFrom(p, "state", 0)
	if len(got) != 1 || string(got[0].Data) != `{"n":1}` || at != int64(len(whole)) {
		t.Fatalf("first read: %d events, at %d of %d", len(got), at, len(whole))
	}
	f, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o600)
	f.WriteString(`2}}` + "\n")
	f.Close()
	got, at2 := EventsFrom(p, "state", at)
	if len(got) != 1 || string(got[0].Data) != `{"n":2}` || got[0].T.Second() != 2 {
		t.Fatalf("read on: %+v", got)
	}
	if all := Events(p, "state"); len(all) != 2 || at2 != int64(len(whole+part)+4) {
		t.Fatalf("all: %d events, at %d", len(all), at2)
	}
	if got, at := EventsFrom(filepath.Join(t.TempDir(), "none.jsonl"), "state", 7); got != nil || at != 7 {
		t.Fatalf("a missing log: %v %d", got, at)
	}
}

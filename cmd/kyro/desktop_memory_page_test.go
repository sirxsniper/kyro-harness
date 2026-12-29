//go:build desktop

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/memory"
)

// Settings › Memory reads a page: at most limit notes (of the kind asked
// for) and hostLimit machines, each with its newest visits and how many
// there are, and says how many it left out; hosts with a machine's id
// brings all its visits. Its stamp is the same while nothing changes and
// changes when a note is saved or a machine recorded elsewhere, and asking
// for it reads no note. Where 2,000 notes and 200 machines with every
// visit were sent (2 MB) and drawn at each focus of the window.
func TestDeskMemoryPages(t *testing.T) {
	deskHome(t)
	folder := t.TempDir()
	s, _ := config.Load()
	st := memory.Open(config.MemoryRoot(s), memory.Options{})
	for i := range 7 {
		kind := "note"
		if i%2 == 0 {
			kind = "decision"
		}
		if _, err := st.Add(memory.Note{Text: fmt.Sprintf("Fact number %d about the shop.", i), Kind: kind, Scope: memory.User}); err != nil {
			t.Fatal(err)
		}
	}
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	for h := range 3 {
		for v := range 5 {
			use := memory.HostUse{Kind: "ssh", User: "root", Address: fmt.Sprintf("192.0.2.%d", 10+h)}
			if err := st.Record([]memory.HostUse{use}, memory.Activity{At: at.Add(time.Duration(h*10+v) * time.Minute), Commands: []string{fmt.Sprintf("systemctl status app%d", v)}, OK: true}); err != nil {
				t.Fatal(err)
			}
		}
	}
	op := func(req map[string]any) map[string]any {
		t.Helper()
		req["op"], req["folder"] = "memory", folder
		out, err := deskOp(t, req)
		if err != nil {
			t.Fatalf("%v: %v", req, err)
		}
		return out
	}
	num := func(v any) int { f, _ := v.(float64); return int(f) }

	got := op(map[string]any{"action": "list", "limit": 3, "hostLimit": 2})
	notes, hosts := got["notes"].([]any), got["hosts"].([]any)
	if len(notes) != 3 || num(got["moreNotes"]) != 4 || len(hosts) != 2 || num(got["moreHosts"]) != 1 {
		t.Fatalf("a page of 3 notes and 2 machines: %d notes (%v more), %d machines (%v more)", len(notes), got["moreNotes"], len(hosts), got["moreHosts"])
	}
	if c := got["counts"].(map[string]any); num(c["yours"]) != 7 || num(c["machines"]) != 3 {
		t.Fatalf("the counts are of everything: %v", c)
	}
	h := hosts[0].(map[string]any)
	if acts := h["activity"].([]any); len(acts) != 3 || num(h["activities"]) != 5 || acts[0].(map[string]any)["commands"].([]any)[0] != "systemctl status app4" {
		t.Fatalf("a machine in a list: its newest 3 of 5 visits: %v", h)
	}
	one := op(map[string]any{"action": "hosts", "id": h["key"]})
	if hs := one["hosts"].([]any); len(hs) != 1 || len(hs[0].(map[string]any)["activity"].([]any)) != 5 {
		t.Fatalf("hosts with its id: every visit: %v", one["hosts"])
	}
	got = op(map[string]any{"action": "list", "kind": "decision", "limit": 3})
	if n := got["notes"].([]any); len(n) != 3 || num(got["moreNotes"]) != 1 || n[0].(map[string]any)["kind"] != "decision" {
		t.Fatalf("a page of one kind: %v (%v more)", n, got["moreNotes"])
	}
	if got = op(map[string]any{"action": "list"}); len(got["notes"].([]any)) != 7 || got["moreNotes"] != nil || len(got["hosts"].([]any)) != 3 {
		t.Fatalf("no limit: all: %d notes, %d machines", len(got["notes"].([]any)), len(got["hosts"].([]any)))
	}

	stamp := got["stamp"].(string)
	again := op(map[string]any{"action": "stamp"})
	if stamp == "" || again["stamp"] != stamp || len(again["notes"].([]any)) != 0 || num(again["counts"].(map[string]any)["yours"]) != 0 {
		t.Fatalf("the stamp alone, with nothing changed: %q then %v", stamp, again)
	}
	time.Sleep(20 * time.Millisecond)
	other := memory.Open(config.MemoryRoot(s), memory.Options{}) // a session's store
	if _, err := other.Add(memory.Note{Text: "The shop's backups run at 02:00.", Scope: memory.User}); err != nil {
		t.Fatal(err)
	}
	next := op(map[string]any{"action": "stamp"})["stamp"]
	if next == stamp {
		t.Fatal("a note saved elsewhere left the stamp as it was")
	}
	time.Sleep(20 * time.Millisecond)
	if err := other.Record([]memory.HostUse{{Kind: "ssh", Address: "192.0.2.99"}}, memory.Activity{Commands: []string{"uptime"}, OK: true}); err != nil {
		t.Fatal(err)
	}
	if op(map[string]any{"action": "stamp"})["stamp"] == next {
		t.Fatal("a machine recorded elsewhere left the stamp as it was")
	}
	if all := op(map[string]any{"action": "stamp", "scope": "all"})["stamp"]; all == "" || all == next {
		t.Fatalf("every project's stamp: %v", all)
	}
}

// Settings › Memory's Forget on a machine (host_forget) deletes its
// record's copies too (Windows Explorer's "<name> - Copy.json"), where the
// copy left behind was the machine again, in the list and in a recall;
// another machine's files stay.
func TestDeskMemoryHostForgetTakesCopies(t *testing.T) {
	deskHome(t)
	folder := t.TempDir()
	s, _ := config.Load()
	root := config.MemoryRoot(s)
	st := memory.Open(root, memory.Options{SSHConfig: "-"})
	for _, a := range []string{"192.0.2.60", "192.0.2.61"} {
		if err := st.Record([]memory.HostUse{{Kind: "ssh", User: "root", Address: a}}, memory.Activity{Commands: []string{"uptime"}, OK: true}); err != nil {
			t.Fatal(err)
		}
	}
	dir := filepath.Join(root, "hosts")
	hostCopies(t, dir)
	op := func(req map[string]any) map[string]any {
		t.Helper()
		req["op"], req["folder"] = "memory", folder
		out, err := deskOp(t, req)
		if err != nil {
			t.Fatalf("%v: %v", req, err)
		}
		return out
	}
	if got := op(map[string]any{"action": "host_forget", "id": "192.0.2.60"}); !strings.Contains(fmt.Sprint(got["line"]), "forgot the machine 192.0.2.60") {
		t.Fatalf("host_forget: %v", got["line"])
	}
	if hs := op(map[string]any{"action": "hosts"})["hosts"].([]any); len(hs) != 1 || hs[0].(map[string]any)["key"] != "192.0.2.61" {
		t.Fatalf("the machines after forgetting one: %v", hs)
	}
	again := memory.Open(root, memory.Options{SSHConfig: "-"})
	if h, ok := again.Host("192.0.2.60"); ok {
		t.Fatalf("forgotten, its copy is the machine again: %+v", h)
	}
	if hits := again.Recall("ssh root@192.0.2.60 uptime", "", map[string]bool{}); len(hits) != 0 {
		t.Fatalf("recall after forgetting: %s", memory.FormatHits(hits, 0))
	}
	if _, ok := again.Host("192.0.2.61"); !ok {
		t.Fatal("the other machine went too")
	}
	if list, _ := os.ReadDir(dir); len(list) != 2 {
		t.Fatalf("%d files in hosts/, want the other machine's two", len(list))
	}
}

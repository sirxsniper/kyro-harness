package tools

import (
	"strings"
	"testing"
)

func TestMemorySaveChangeForget(t *testing.T) {
	env := newEnv(t)
	r := run(t, env, SaveMemory{}, map[string]any{"fact": "The check command is python3 -m unittest -q."})
	if r.IsError || r.Display != "saved · The check command is python3 -m unittest -q." {
		t.Fatalf("%+v", r)
	}
	notes := MemoryNotes(env.MemDir)
	if len(notes) != 1 {
		t.Fatalf("%d notes", len(notes))
	}
	id := notes[0].ID
	if got := LoadMemory(env.MemDir, 6000); len(got) != 1 || got[0] != "["+id+"] The check command is python3 -m unittest -q." {
		t.Fatalf("the model sees each note with its id: %q", got)
	}
	r = run(t, env, SaveMemory{}, map[string]any{"id": id, "fact": "The check command is make test."})
	if r.IsError || r.Display != "updated · The check command is make test." || MemoryNotes(env.MemDir)[0].Text != "The check command is make test." {
		t.Fatalf("change: %+v", r)
	}
	r = run(t, env, SaveMemory{}, map[string]any{"id": id, "delete": true})
	if r.IsError || r.Display != "deleted · The check command is make test." || len(MemoryNotes(env.MemDir)) != 0 {
		t.Fatalf("forget: %+v", r)
	}
	for _, bad := range []string{"../../etc/passwd", id, "x"} {
		if r := run(t, env, SaveMemory{}, map[string]any{"id": bad, "delete": true}); !r.IsError || !strings.Contains(r.Content, "no memory") {
			t.Fatalf("%q: %s", bad, r.Content)
		}
	}
	a, _ := SaveMemoryNote(env.MemDir, "one")
	b, _ := SaveMemoryNote(env.MemDir, "two")
	if a == b || len(MemoryNotes(env.MemDir)) != 2 {
		t.Fatal("two saved in the same second keep ids of their own")
	}
}

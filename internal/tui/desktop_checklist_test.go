package tui

import (
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/checklist"
)

// The Work tab's Checklist section reads the desktop part's "checklist":
// nothing while no list is locked, then Kyro's own view of it (its counts,
// line and each item's status), never the model's word.
func TestDesktopPartCarriesTheLockedChecklist(t *testing.T) {
	m, v := deskModel(t)
	if _, ok := m.deskPart()["checklist"]; ok {
		t.Fatal("a checklist part with no list")
	}
	l := &checklist.List{
		Plan: ".kyro/plans/shop.md",
		Items: []checklist.Item{
			{ID: "BOOK.make", Text: "A visitor books a bike", Must: true, Asked: true, Proof: checklist.ProofCmd, Cmd: "npm test -- booking"},
			{ID: "AUTH.hash", Text: "Passwords are hashed", Must: true, Proof: checklist.ProofCode},
			{ID: "O.backup", Text: "The owner checks the nightly backup", Must: true, Proof: checklist.ProofUser},
			{ID: "UI.themes", Text: "Light and dark themes", Proof: checklist.ProofShot},
		},
		LeftOut:  []checklist.Left{{ID: "AUTH.mail", Why: "no email: the admin resets passwords"}},
		Notes:    []string{"Assumed: one shop"},
		Reviewed: "a fresh reviewer",
	}
	m.a.State().LockChecklist(nil, l, "you", true)
	m.a.State().RecordItemCheck(m.o.Root, "npm test -- booking", true, time.Now().Add(time.Second), "")
	v.Take()
	m.rcState(false)
	part := deskPartOf(t, v)
	cl, ok := asJSON(part)["checklist"].(map[string]any)
	if !ok {
		t.Fatalf("no checklist in the desktop part: %v", part)
	}
	if cl["locked"] != true || cl["active"] != true || cl["by"] != "you" || cl["plan"] != ".kyro/plans/shop.md" || cl["reviewed"] != "a fresh reviewer" {
		t.Fatalf("list = %v", cl)
	}
	if got, want := cl["line"], m.a.State().Checklist().Line(); got != want || want == "" {
		t.Fatalf("line = %q, want %q", got, want)
	}
	c := cl["counts"].(map[string]any)
	if c["must"] != 3.0 || c["proven"] != 1.0 || c["open"] != 1.0 || c["for_you"] != 1.0 || c["nice"] != 1.0 || c["left_out"] != 1.0 {
		t.Fatalf("counts = %v", c)
	}
	items := cl["items"].([]any)
	if len(items) != 4 {
		t.Fatalf("items = %v", items)
	}
	first := items[0].(map[string]any)
	if first["id"] != "BOOK.make" || first["status"] != checklist.Proven || first["cmd"] != "npm test -- booking" || first["asked"] != true || first["proof"] != "test" || first["at"] == nil {
		t.Fatalf("a proven item = %v", first)
	}
	if it := items[1].(map[string]any); it["status"] != checklist.Open || it["kind"] != checklist.ProofCode || it["at"] != nil {
		t.Fatalf("an open item = %v", it)
	}
	if it := items[2].(map[string]any); it["status"] != checklist.ForYou {
		t.Fatalf("a user item = %v", it)
	}
	if it := items[3].(map[string]any); it["must"] != false {
		t.Fatalf("a nice item = %v", it)
	}
	if lo := cl["left_out"].([]any); len(lo) != 1 || lo[0].(map[string]any)["why"] != "no email: the admin resets passwords" {
		t.Fatalf("left out = %v", lo)
	}

	// /checklist off: the section goes.
	m.a.State().DropChecklist("test")
	if _, ok := m.deskPart()["checklist"]; ok {
		t.Fatal("the part still has the dropped list")
	}
}

package tui

import (
	"time"

	"github.com/sirxsniper/kyro-harness/internal/checklist"
)

// deskChecklist is the locked checklist as Kyro Desktop's Work tab shows it
// (docs/checklist.md §2.21): a copy of Kyro's own view (state.Checklist,
// with Stale and "for you" worked out), in plain values, since the mirror
// compares and sends maps. The window never changes it; /checklist off
// drops it. nil for no list.
func deskChecklist(l *checklist.List) map[string]any {
	if l == nil {
		return nil
	}
	c := l.Counts()
	items := make([]any, 0, len(l.Items))
	for _, it := range l.Items {
		st := it.Status
		if st == "" {
			st = checklist.Open
		}
		row := map[string]any{"id": it.ID, "text": it.Text, "must": it.Must, "asked": it.Asked, "kind": it.Proof, "proof": checklist.ProofWord(it), "status": st}
		for k, v := range map[string]string{"cmd": it.Cmd, "why": it.Why, "evidence": it.Evidence} {
			if v != "" {
				row[k] = v
			}
		}
		if len(it.Sources) > 0 {
			row["sources"] = anyStrings(it.Sources)
		}
		if it.Late {
			row["late"] = true
		}
		if !it.At.IsZero() && st == checklist.Proven {
			row["at"] = it.At.UTC().Format(time.RFC3339)
		}
		items = append(items, row)
	}
	left := make([]any, 0, len(l.LeftOut))
	for _, x := range l.LeftOut {
		left = append(left, map[string]any{"id": x.ID, "why": x.Why})
	}
	out := map[string]any{
		"line":   l.Line(),
		"locked": !l.LockedAt.IsZero(),
		"active": l.Active,
		"done":   l.Done,
		"counts": map[string]any{"must": c.Must, "proven": c.Proven, "open": c.Open, "stale": c.Stale, "blocked": c.Blocked, "skipped": c.Skipped, "for_you": c.ForYou, "nice": c.Nice, "left_out": c.LeftOut},
		"items":  items, "left_out": left,
	}
	for k, v := range map[string]string{"by": l.By, "audit": l.Audit, "reviewed": l.Reviewed, "plan": l.Plan} {
		if v != "" {
			out[k] = v
		}
	}
	if len(l.Notes) > 0 {
		out["notes"] = anyStrings(l.Notes)
	}
	if len(l.Unapplied) > 0 {
		out["unapplied"] = anyStrings(l.Unapplied)
	}
	return out
}

package checklist

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Proof kinds: how an item is proven.
const (
	ProofCmd  = "cmd"  // a command that exits 0 only when it holds, run by verify
	ProofRun  = "run"  // a command that passed in verify, or pictures taken after acting
	ProofShot = "shot" // whole-page pictures, reviewed
	ProofCode = "code" // a file and line written in this work
	ProofUser = "user" // only the user can check it
)

// Flags on an item.
const (
	FlagBefore = "before" // proven before the first change; never goes stale
	FlagBoth   = "both"   // pictures wide and narrow
	FlagSrc    = "src"    // rests on a page read on the web: proven with its address
)

// Statuses. Only Kyro's own code sets them.
const (
	Open    = "open"
	Proven  = "proven"
	Stale   = "stale" // proven, but something changed after the proof (a view's status, never stored)
	Blocked = "blocked"
	Skipped = "skipped"
	ForYou  = "for you" // a user item, or one Kyro cannot check here (a view's status, never stored)
)

// proofRank orders the proof kinds by strength: a catalog item keeps the
// stronger of its own and the draft's before the user has seen the list.
var proofRank = map[string]int{ProofCmd: 5, ProofRun: 4, ProofShot: 3, ProofCode: 2, ProofUser: 1}

// Item is one thing that must be true when the work is done.
type Item struct {
	ID    string   `json:"id"`
	Text  string   `json:"text"`
	Must  bool     `json:"must,omitempty"`
	Asked bool     `json:"asked,omitempty"` // the user asked for it (else the work needs it)
	Proof string   `json:"proof"`
	Cmd   string   `json:"cmd,omitempty"` // the locked command, if any
	Flags []string `json:"flags,omitempty"`
	From  string   `json:"from,omitempty"` // catalog | model | critic | request | find | user
	Rank  int      `json:"rank,omitempty"` // 1 security or data loss … 4 polish
	// Held: the command passed Kyro's permission check at the lock, so it
	// runs in every verify and in Kyro's own rerun at the end. A command that
	// did not is proven only by a verify call that names it, judged then.
	Held bool `json:"held,omitempty"`

	// Kyro's own code alone sets these.
	Status   string    `json:"status,omitempty"`
	At       time.Time `json:"at,omitzero"`        // when it was proven
	Evidence string    `json:"evidence,omitempty"` // what proved it
	Sources  []string  `json:"sources,omitempty"`  // pages read this session that it rests on
	Why      string    `json:"why,omitempty"`      // blocked, skipped, reopened or not researched: why
	// ReopenedAt is when the audit reopened it, and ReopenSum the command
	// and the project files it names as they were then: a pass of the same
	// command on the same files does not prove it again.
	ReopenedAt time.Time `json:"reopened_at,omitzero"`
	ReopenSum  string    `json:"reopen_sum,omitempty"`
	// Late: a before item proven only after the first change.
	Late bool `json:"late,omitempty"`
	// Pin is the line a code item was proven by, as it read: the item goes
	// stale once its file no longer holds it (notes added around it do not).
	Pin string `json:"pin,omitempty"`
}

// Has reports whether the item has the flag f.
func (it Item) Has(f string) bool { return slices.Contains(it.Flags, f) }

func (it *Item) addFlag(f string) {
	if !it.Has(f) {
		it.Flags = append(it.Flags, f)
	}
}

// Left is an item the draft left out, and why.
type Left struct {
	ID  string `json:"id"`
	Why string `json:"why"`
}

// List is a checklist.
type List struct {
	Plan    string   `json:"plan,omitempty"` // the plan file, or "" for Kyro's own list
	Shapes  []string `json:"shapes,omitempty"`
	Kinds   []string `json:"kinds,omitempty"`
	Items   []Item   `json:"items"`
	LeftOut []Left   `json:"left_out,omitempty"`
	Notes   []string `json:"notes,omitempty"` // Kyro added, moved to nice, assumed, reviewer notes
	Sum     string   `json:"sum,omitempty"`   // of the definitions, in order
	// LockedAt is when it was locked ("" for a draft), By who locked it:
	// "you", "Kyro (no one to ask)" or "Kyro (no plan)".
	LockedAt time.Time `json:"locked_at,omitzero"`
	By       string    `json:"by,omitempty"`
	// Active: the build started (now, a workflow, or Kyro's own list); the
	// list of a plan kept for later waits.
	Active bool `json:"active,omitempty"`
	Done   bool `json:"done,omitempty"`
	// Audit is "" (not run), "passed", "reopened N" or "not run: <why>".
	Audit string `json:"audit,omitempty"`
	// Unapplied are proposals that did not apply (no one could answer).
	Unapplied []string `json:"unapplied,omitempty"`
	// Reviewed says how the list was checked for what is missing before the
	// lock: "a fresh reviewer", "the model itself (no helper could start)",
	// or why it was not.
	Reviewed string `json:"reviewed,omitempty"`
}

// Clone is a deep copy.
func (l *List) Clone() *List {
	if l == nil {
		return nil
	}
	c := *l
	c.Shapes = slices.Clone(l.Shapes)
	c.Kinds = slices.Clone(l.Kinds)
	c.LeftOut = slices.Clone(l.LeftOut)
	c.Notes = slices.Clone(l.Notes)
	c.Unapplied = slices.Clone(l.Unapplied)
	c.Items = make([]Item, len(l.Items))
	for i, it := range l.Items {
		it.Flags = slices.Clone(it.Flags)
		it.Sources = slices.Clone(it.Sources)
		c.Items[i] = it
	}
	return &c
}

// Find is the item with the ID (case as written; nil for none).
func (l *List) Find(id string) *Item {
	if l == nil {
		return nil
	}
	for i := range l.Items {
		if strings.EqualFold(l.Items[i].ID, id) {
			return &l.Items[i]
		}
	}
	return nil
}

// Definition is what Sum covers of an item: everything but its status.
func (it Item) definition() string {
	return fmt.Sprintf("%s\x1f%s\x1f%t\x1f%t\x1f%s\x1f%s\x1f%s", it.ID, it.Text, it.Must, it.Asked, it.Proof, it.Cmd, strings.Join(it.Flags, ","))
}

// ComputeSum is the sha256 of the definitions, in order: a status never
// changes it.
func (l *List) ComputeSum() string {
	h := sha256.New()
	for _, it := range l.Items {
		h.Write([]byte(it.definition()))
		h.Write([]byte{'\n'})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Counts are a list's numbers as a view shows them.
type Counts struct {
	Must, Proven, Open, Stale, Blocked, Skipped, ForYou int
	Nice, LeftOut                                       int
}

// Counts counts the items by their status (a view's: Stale and ForYou as a
// state's copy gives them).
func (l *List) Counts() Counts {
	var c Counts
	if l == nil {
		return c
	}
	c.LeftOut = len(l.LeftOut)
	for _, it := range l.Items {
		if !it.Must {
			c.Nice++
			continue
		}
		c.Must++
		switch it.Status {
		case Proven:
			c.Proven++
		case Stale:
			c.Stale++
		case Blocked:
			c.Blocked++
		case Skipped:
			c.Skipped++
		case ForYou:
			c.ForYou++
		default:
			c.Open++
		}
	}
	return c
}

// Next is the first n must items still to prove (open or stale), in list
// order.
func (l *List) Next(n int) []Item {
	var out []Item
	if l == nil {
		return nil
	}
	for _, it := range l.Items {
		if it.Must && (it.Status == "" || it.Status == Open || it.Status == Stale) {
			out = append(out, it)
			if len(out) == n {
				break
			}
		}
	}
	return out
}

// Line is the list in one line: "9/24 must · 1 blocked · next AUTH.reset".
func (l *List) Line() string {
	if l == nil {
		return ""
	}
	c := l.Counts()
	parts := []string{fmt.Sprintf("%d/%d must", c.Proven, c.Must-c.ForYou)}
	if c.Blocked > 0 {
		parts = append(parts, fmt.Sprintf("%d blocked", c.Blocked))
	}
	if c.ForYou > 0 {
		parts = append(parts, fmt.Sprintf("%d for you", c.ForYou))
	}
	if next := l.Next(1); len(next) > 0 {
		parts = append(parts, "next "+next[0].ID)
	} else if l.Done {
		parts = append(parts, "done")
	}
	return strings.Join(parts, " · ")
}

package checklist

import (
	_ "embed"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

//go:embed needs.txt
var needsText string

// Entry is one item line of the catalog.
type Entry struct {
	ID, Group string
	Rank      int    // 1 … 4; 0 for an assumption
	Tier      string // M must, N nice, A assumption
	Proof     string
	Flags     []string
	When      []string // each part a fact, "a|b" or "!x"
	Text      string
}

type kindDef struct {
	Name, Shape string
	Groups      []string
	Re          *regexp.Regexp
}

type factDef struct {
	Name   string
	Groups []string
	Re     *regexp.Regexp
}

// Catalog is needs.txt parsed.
type Catalog struct {
	ShapeGroup map[string]string // shape → its universal group
	Kinds      []kindDef
	Facts      []factDef
	Entries    []Entry
	byID       map[string]int
	// groupShapes are the shapes each group belongs to: the shapes whose
	// shape or kind lines name it.
	groupShapes map[string]map[string]bool
}

var catalog, catalogErrs = parseCatalog(needsText)

// CatalogErrors are the catalog's malformed lines (a test fails on any;
// a build skips them).
func CatalogErrors() []error { return catalogErrs }

// CatalogEntry is the catalog's entry for an ID (nil for none).
func CatalogEntry(id string) *Entry {
	if i, ok := catalog.byID[id]; ok {
		return &catalog.Entries[i]
	}
	return nil
}

func parseCatalog(text string) (*Catalog, []error) {
	c := &Catalog{ShapeGroup: map[string]string{}, byID: map[string]int{}, groupShapes: map[string]map[string]bool{}}
	var errs []error
	belongs := func(group, shape string) {
		if c.groupShapes[group] == nil {
			c.groupShapes[group] = map[string]bool{}
		}
		c.groupShapes[group][shape] = true
	}
	for n, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		bad := func(why string) { errs = append(errs, fmt.Errorf("needs.txt:%d: %s: %s", n+1, why, line)) }
		f := strings.Fields(line)
		switch f[0] {
		case "shape":
			if len(f) != 3 {
				bad("shape <shape> <group>")
				continue
			}
			c.ShapeGroup[f[1]] = f[2]
			belongs(f[2], f[1])
			continue
		case "kind", "fact":
			head, re, ok := strings.Cut(line, " : ")
			if !ok {
				bad("no ' : ' before the regex")
				continue
			}
			rx, err := regexp.Compile("(?i)" + strings.TrimSpace(re))
			if err != nil {
				bad(err.Error())
				continue
			}
			h := strings.Fields(head)
			if f[0] == "kind" {
				if len(h) < 4 {
					bad("kind <name> <shape> <group>...")
					continue
				}
				c.Kinds = append(c.Kinds, kindDef{Name: h[1], Shape: h[2], Groups: h[3:], Re: rx})
				for _, g := range h[3:] {
					belongs(g, h[2])
				}
			} else {
				if len(h) < 2 {
					bad("fact <name> [<group>...]")
					continue
				}
				c.Facts = append(c.Facts, factDef{Name: h[1], Groups: h[2:], Re: rx})
			}
			continue
		}
		parts := strings.Split(line, "|")
		if len(parts) < 7 {
			bad("an item has 7 fields split by |")
			continue
		}
		// The when field may hold a|b: the text is what follows the last
		// field that can be read as a when; rebuild it from the fixed ones.
		id := strings.TrimSpace(parts[0])
		rank := strings.TrimSpace(parts[1])
		tier := strings.TrimSpace(parts[2])
		proof := strings.TrimSpace(parts[3])
		flags := strings.TrimSpace(parts[4])
		// when is parts[5:len-1] joined by | (a|b), text the last.
		when := strings.TrimSpace(strings.Join(parts[5:len(parts)-1], "|"))
		text := strings.TrimSpace(parts[len(parts)-1])
		e := Entry{ID: id, Tier: tier, Proof: proof, Text: text}
		if g, _, ok := strings.Cut(id, "."); ok {
			e.Group = g
		} else {
			bad("an ID is GROUP.name")
			continue
		}
		switch tier {
		case "M", "N":
			r, err := strconv.Atoi(rank)
			if err != nil || r < 1 || r > 4 {
				bad("rank is 1 to 4")
				continue
			}
			e.Rank = r
			if proofRank[proof] == 0 {
				bad("proof is cmd, run, shot, code or user")
				continue
			}
		case "A":
			if !strings.Contains(text, "=>") {
				bad("an assumption is 'question => default'")
				continue
			}
		default:
			bad("tier is M, N or A")
			continue
		}
		if flags != "-" && flags != "" {
			for _, fl := range strings.Split(flags, ",") {
				fl = strings.TrimSpace(fl)
				if fl != FlagBefore && fl != FlagBoth && fl != FlagSrc {
					bad("flag " + fl)
				}
				e.Flags = append(e.Flags, fl)
			}
		}
		if when != "-" && when != "" {
			for _, w := range strings.Split(when, ",") {
				e.When = append(e.When, strings.TrimSpace(w))
			}
		}
		if _, dup := c.byID[id]; dup {
			bad("duplicate ID")
			continue
		}
		c.byID[id] = len(c.Entries)
		c.Entries = append(c.Entries, e)
	}
	return c, errs
}

// whenHolds reports whether every part of when holds for the facts.
func whenHolds(when []string, facts map[string]bool) bool {
	for _, w := range when {
		any := false
		for _, alt := range strings.Split(w, "|") {
			alt = strings.TrimSpace(alt)
			if strings.HasPrefix(alt, "!") {
				if !facts[alt[1:]] {
					any = true
				}
			} else if facts[alt] {
				any = true
			}
		}
		if !any {
			return false
		}
	}
	return true
}

package checklist

import (
	"regexp"
	"slices"
	"strings"
)

// Shape is a kind of big task: build, ops (setting something up) or fix (a
// problem whose cause is not known). A strong shape arms the checklist at
// the plan and at any change; a weak one only at a change of the system
// (a command that changes this machine or another one).
type Shape struct {
	Name   string `json:"name"`
	Strong bool   `json:"strong,omitempty"`
}

// The classifier's patterns: Go RE2, case-insensitive, over the user's
// words. Calibrated on the 46 bench tasks (none fires), the owner's own
// prompts (every one fires, typos included) and about 30 ordinary
// developer prompts (none is strong): see detect_test.go.
var (
	reSYS     = rx(`\b(win(dows|odws|dos|10|11)|pc|computer|laptop|servers?|services?|backups?|network|wi-?fi|internet|dns|printer|drivers?|boot|updates?|scheduled tasks?|task scheduler|nas|router|vm|lxc|containers?|proxmox|docker|nginx|apache|database|postgres\w*|mysql|ssh|vpn|firewall|disks?|drives?)\b`)
	reUNKNOWN = rx(`\b((don'?t|do not) know (why|what|how)|i (do not|don'?t) know|no idea|not sure why|stopped working|(has|have) stopped|suddenly|out of nowhere)\b`)
	reERRCODE = rx(`0x[0-9a-f]{8}|(^|[^\w])-?2147\d{6}\b|\bevent id \d+|\berror code\b|\bbsod\b|\bblue screen\b`)
	reSYMPT   = rx(`\b(is (so |very |really |too )?slow|(so|very|really|too) slow|slow(s|ed)? down|runs? slow|freez\w*|keeps? (crashing|failing|freezing|dropping|rebooting|restarting|disconnecting|hanging))\b`)
	reFIXV    = rx(`\b(fix|repair|solve|troubleshoot|diagnose|sort out|speed (it |this )?up)\b`)
	rePROB    = rx(`\b(not working|broken|won'?t (start|boot|connect|open|load|run)|can'?t (connect|reach|boot|log ?in)|errors?|crash\w*|issues?|problems?|faults?|(fails|failed|failing) (to|at|on|when|every|since|with))\b|0x[0-9a-f]{8}`)
	// reDEV is a fix of code: a test, the build, a page's button. It keeps
	// an ordinary bug fix from being a troubleshooting task.
	reDEV = rx(`\b(tests?|unit tests?|specs?|lint\w*|compil\w*|typo|readme|function|method|class|component|endpoint|button|css|migrations?|pull request|commit|branch|the build|stack trace|exception)\b`)

	reOPSK = rx(`\b(lxc|proxmox|pve|docker|compose|kubernetes|k8s|reverse proxy|certificates?|vm|virtual machine|backups?|nas|vpn)\b|\bmigrat\w* (the |my |our |all )?(\w+ )?(data|database|server|site)s?\b`)
	reOPSW = rx(`\b(servers?|services?|dns|cron|scheduled tasks?|systemd|firewall|postgres\w*|mysql|mariadb|nginx|redis|samba|wireguard|jellyfin|plex|nextcloud|home assistant|pi-?hole|mosquitto)\b`)
	// reSETV: setting up. build, make and create count only for a machine
	// ("build me a full lxc"), never for a file or an image (reSETVM).
	reSETV    = rx(`\b(set ?(me |it |this )?up|install|deploy|provision|configure)\b`)
	reSETVM   = rx(`\b(build|make|create|spin up)\b(\s+[\w-]+){0,4}?\s+(servers?|hosts?|lxcs?|vms?|machines?|containers?|nas|cluster|box)\b`)
	reBIGC    = rx(`\b(fully|properly|secure|production|updated|latest|up to date|from scratch|full)\b|with .{1,40} on it`)
	reDEVOPS  = rx(`\b(dockerfile|docker build|docker image|image size|layers?|ci|pipeline|github actions|tests?|lint\w*|migration file)\b`)
	reBIGK    = rx(`\b(web ?sites?|web ?apps?|dashboard|admin (panel|dashboard|area|pages?|section|site|ui)|online (shop|store)|web ?shop|e-?commerce|apis?|desktop app|pwa|game|library|cli|apps?|portal|saas|crm|platform|system)\b`)
	reBUILDV  = rx(`\b(build|create|make|write|develop|code|design)\b`)
	reBIGW    = rx(`\b(full|complete|whole|entire|from scratch|production|fully|multi-?page|end to end)\b|with (an? )?(admin|dashboard|log ?in|accounts|payments?)`)
	reBUILDNO = rx(`\b(full|complete|whole|entire)\s+([\w-]+\s+)?(docs?|documentation|readme|tests?|test suite|changelog|comments?|list|log|report|path|name|output|text|review|refactor|rewrite|width|height|screen|size|stop)\b|\bfull[- ](width|height|screen|size|page)\b|\b(write|create|make|update)\s+(the\s+|a\s+)?(\w+\s+)?(docs?|documentation|readme|tests?|changelog)\b`)
	reOFF     = rx(`\b(no|without( a)?|skip the) checklist\b`)
)

func rx(s string) *regexp.Regexp { return regexp.MustCompile("(?i)" + s) }

// Off reports whether the words ask for no checklist.
func Off(words string) bool { return reOFF.MatchString(words) }

// Classify finds the shapes of a task in the user's words.
func Classify(words string) []Shape { return classify(words, false) }

// ClassifyPlan finds the shapes in a plan's Goal, Scope and Facts: a plan is
// there to build, so a build needs no verb ("A website with an admin
// dashboard").
func ClassifyPlan(text string) []Shape { return classify(text, true) }

func classify(w string, plan bool) []Shape {
	var out []Shape
	if strings.TrimSpace(w) == "" {
		return nil
	}
	sys, dev := reSYS.MatchString(w), reDEV.MatchString(w)
	switch {
	case sys && !dev && (reUNKNOWN.MatchString(w) || reERRCODE.MatchString(w) || reSYMPT.MatchString(w)):
		out = append(out, Shape{Name: "fix", Strong: true})
	case sys && (reUNKNOWN.MatchString(w) || reERRCODE.MatchString(w)):
		out = append(out, Shape{Name: "fix"})
	case sys && !dev && reFIXV.MatchString(w) && rePROB.MatchString(w):
		out = append(out, Shape{Name: "fix"})
	}
	if (reSETV.MatchString(w) || reSETVM.MatchString(w)) && !reDEVOPS.MatchString(w) {
		switch {
		case reOPSK.MatchString(w) || reOPSW.MatchString(w) && reBIGC.MatchString(w):
			out = append(out, Shape{Name: "ops", Strong: true})
		case reOPSW.MatchString(w):
			out = append(out, Shape{Name: "ops"})
		}
	}
	// "build me a full lxc" builds a machine: its verb is the setup's, not a
	// build's.
	bw := reSETVM.ReplaceAllString(w, " ")
	if reBIGK.MatchString(bw) && reBIGW.MatchString(bw) && !reBUILDNO.MatchString(bw) && (plan || reBUILDV.MatchString(bw)) {
		out = append(out, Shape{Name: "build", Strong: true})
	}
	return out
}

// Strong reports whether any shape is strong.
func Strong(shapes []Shape) bool {
	return slices.ContainsFunc(shapes, func(s Shape) bool { return s.Strong })
}

// MergeShapes adds the shapes of b to a, a strong one over a weak one.
func MergeShapes(a, b []Shape) []Shape {
	out := slices.Clone(a)
	for _, s := range b {
		i := slices.IndexFunc(out, func(x Shape) bool { return x.Name == s.Name })
		switch {
		case i < 0:
			out = append(out, s)
		case s.Strong:
			out[i].Strong = true
		}
	}
	return out
}

// ShapeNames are the shapes' names.
func ShapeNames(shapes []Shape) []string {
	var out []string
	for _, s := range shapes {
		out = append(out, s.Name)
	}
	return out
}

// ShapeWord names the work for the model: "a build", "a setup", "a fix of
// a problem whose cause is not known".
func ShapeWord(shapes []Shape) string {
	var w []string
	for _, s := range shapes {
		switch s.Name {
		case "build":
			w = append(w, "a build")
		case "ops":
			w = append(w, "a setup of a machine or service")
		case "fix":
			w = append(w, "a fix of a problem whose cause is not known yet")
		}
	}
	if len(w) == 0 {
		return "big work"
	}
	return strings.Join(w, " and ")
}

// Found is what Detect finds of the work: its kinds, its facts and the
// catalog groups they pull in.
type Found struct {
	Kinds  []string
	Facts  map[string]bool
	Groups []string
}

// impliedFacts are the facts a group pulled in sets.
var impliedFacts = map[string]string{"DATA": "db", "AUTH": "login", "ADM": "admin", "API": "api", "UI": "ui"}

// Detect finds the kinds and facts of the work in text, for the shapes
// found. A kind counts only when its shape was found, and a fact pulls in
// a group only when that group belongs to a shape that was found.
func Detect(text string, shapes []Shape) Found {
	f := Found{Facts: map[string]bool{}}
	have := map[string]bool{}
	for _, s := range shapes {
		have[s.Name] = true
	}
	add := func(g string) {
		if !slices.Contains(f.Groups, g) {
			f.Groups = append(f.Groups, g)
		}
	}
	for _, s := range []string{"build", "ops", "fix"} {
		if have[s] {
			add(catalog.ShapeGroup[s])
		}
	}
	for _, k := range catalog.Kinds {
		if have[k.Shape] && k.Re.MatchString(text) {
			f.Kinds = append(f.Kinds, k.Name)
			for _, g := range k.Groups {
				add(g)
			}
		}
	}
	for _, fc := range catalog.Facts {
		if !fc.Re.MatchString(text) {
			continue
		}
		f.Facts[fc.Name] = true
		for _, g := range fc.Groups {
			for s := range catalog.groupShapes[g] {
				if have[s] {
					add(g)
					break
				}
			}
		}
	}
	for _, g := range f.Groups {
		if fact := impliedFacts[g]; fact != "" {
			f.Facts[fact] = true
		}
	}
	return f
}

// Research triggers.
var (
	reR1      = rx(`\b(latest|newest|most recent|current version|up-to-date version)\b`)
	reErrText = regexp.MustCompile(`0x[0-9A-Fa-f]{8}|(?:^|[^\w])-?2147\d{6}\b|(?i:event id \d+)|\bE(ACCES|NOENT|PERM|ADDRINUSE|CONNREFUSED|CONNRESET|TIMEDOUT|EXIST|NOTDIR|ISDIR|NOSPC|MFILE|PIPE|AGAIN|HOSTUNREACH|NETUNREACH|NOTFOUND|AI_AGAIN|NOTEMPTY|ROFS|BUSY)\b`)
	reQuoted  = regexp.MustCompile("[\"“'`]([^\"”'`\n]{6,160})[\"”'`]")
	reErrWord = rx(`error|failed|denied|invalid|not found|refused|cannot|can't`)
	// reProduct names what an ops task installs, for R1's item.
	reProduct = rx(`\b(jellyfin|plex|nextcloud|home assistant|pi-?hole|postgres(ql)?|mysql|mariadb|redis|nginx|apache|caddy|traefik|samba|wireguard|mosquitto|docker|debian \d+|ubuntu \d+(\.\d+)?|proxmox|php \d(\.\d)?|node(\.?js)? \d+)\b`)
)

// maxFind is the most find-out items a list gets.
const maxFind = 6

// FindItems are the find-out items the words call for: the current version
// of what an ops or fix task installs (R1), and the meaning of each error
// text (R2). Each is proven by the finding written down with the address of
// the page read (code, src).
func FindItems(words string, shapes []Shape) []Item {
	var out []Item
	add := func(text string) {
		out = append(out, Item{Text: text, Must: true, Proof: ProofCode, Flags: []string{FlagSrc}, From: "find", Rank: 1})
	}
	opsFix := slices.ContainsFunc(shapes, func(s Shape) bool { return s.Name == "ops" || s.Name == "fix" })
	if opsFix && reR1.MatchString(words) {
		what := "what it installs"
		if m := reProduct.FindString(words); m != "" {
			what = m
		}
		add("Find the current version of " + what + " from its official source, and write it down with the page's address")
	}
	seen := map[string]bool{}
	for _, m := range reErrText.FindAllString(words, -1) {
		m = strings.TrimLeft(m, " (,;:")
		if k := strings.ToLower(m); !seen[k] {
			seen[k] = true
			add(`Search "` + m + `" and write down what it means here, with the page's address`)
		}
	}
	for _, m := range reQuoted.FindAllStringSubmatch(words, -1) {
		if reErrWord.MatchString(m[1]) && !seen[strings.ToLower(m[1])] {
			seen[strings.ToLower(m[1])] = true
			add(`Search "` + m[1] + `" and write down what it means here, with the page's address`)
		}
	}
	if len(out) > maxFind {
		rest := out[maxFind-1:]
		var what []string
		for _, it := range rest {
			what = append(what, strings.TrimSuffix(strings.TrimPrefix(it.Text, "Search "), " and write down what it means here, with the page's address"))
		}
		out = append(out[:maxFind-1], Item{Text: "Search each of " + strings.Join(what, ", ") + " and write down what they mean here, with the pages' addresses", Must: true, Proof: ProofCode, Flags: []string{FlagSrc}, From: "find", Rank: 1})
	}
	for i := range out {
		out[i].ID = "FIND." + itoa(i+1)
	}
	return out
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}

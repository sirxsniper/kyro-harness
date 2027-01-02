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
// prompts (every one fires, typos included), the reviews' big tasks and
// about 50 ordinary developer prompts (none is strong): see
// checklist_test.go.
var (
	reSYS = rx(`\b(win(dows|odws|dos|10|11)|pc|computer|laptop|servers?|services?|backups?|network|wi-?fi|internet|dns|printer|drivers?|boot|updates?|scheduled tasks?|task scheduler|nas|router|vm|lxc|containers?|proxmox|docker|nginx|apache|database|postgres\w*|mysql|ssh|vpn|firewall|disks?|drives?)\b`)
	// reUNKNOWN: the cause is not known. "I don't know" counts only of the
	// problem ("an issue I do not know", "I don't know why"), never of the
	// user's doubt ("I don't know if this is right").
	reUNKNOWN = rx(`\b((don'?t|do not) know (why|what|how to fix|the (cause|reason))|(issue|problem|error|fault)s?,? (that |which )?i (do not|don'?t) know|no idea (why|what)|not sure why|stopped working|(has|have) stopped|suddenly|out of nowhere)\b`)
	reERRCODE = rx(`0x[0-9a-f]{8}|(^|[^\w])-?2147\d{6}\b|\bevent id \d+|\berror code\b|\bbsod\b|\bblue screen\b`)
	reSYMPT   = rx(`\b(is (so |very |really |too )?slow|(so|very|really|too) slow|slow(s|ed)? down|runs? slow|freez\w*|keeps? (crashing|failing|freezing|dropping|rebooting|restarting|disconnecting|hanging))\b`)
	reFIXV    = rx(`\b(fix|repair|solve|troubleshoot|diagnose|sort out|speed (it |this )?up)\b`)
	rePROB    = rx(`\b(not working|broken|won'?t (start|boot|connect|open|load|run)|can'?t (connect|reach|boot|log ?in)|errors?|crash\w*|issues?|problems?|faults?|(fails|failed|failing) (to|at|on|when|every|since|with))\b|0x[0-9a-f]{8}`)
	// reDEV is a task on code: a test, a build, a page, a toggle, the
	// settings, a query, a file by its name. It keeps an ordinary bug fix
	// from being a troubleshooting task, and a code change from being a
	// setup.
	reDEV = rx(`\b(tests?|unit tests?|specs?|lint\w*|compil\w*|typo|readme|function|method|class|component|endpoint|button|toggle|menu|pages?|settings|options?|(dark|light) mode|prompt|quer(y|ies)|apps?|css|migrations?|pull request|commit|branch|the (\w+ )?build|stack trace|exception)\b|\b[\w-]+\.(go|py|js|mjs|ts|tsx|jsx|rs|java|kt|rb|php|cs|cpp|c|h|json|ya?ml|toml|ini|md|sh|ps1|sql)\b`)

	// reOPSK: a machine or a whole setup, a big ops task in itself. reOPSW:
	// one service, big only with a word for a whole setup (reBIGC).
	reOPSK = rx(`\b(lxc|proxmox|pve|kubernetes|k8s|reverse proxy|vm|virtual machine|nas|vpn|wireguard|openvpn)\b|\bmigrat\w* (the |my |our |all )?(\w+ )?(data|database|server|site)s?\b`)
	reOPSW = rx(`\b(servers?|services?|dns|cron|scheduled tasks?|systemd|firewall|docker|compose|certificates?|backups?|postgres\w*|mysql|mariadb|nginx|redis|samba|jellyfin|plex|nextcloud|home assistant|pi-?hole|mosquitto)\b`)
	// reSETV: setting up. build, make and create count only for a machine
	// ("build me a full lxc"), never for a file or an image (reSETVM).
	reSETV   = rx(`\b(set ?(me |it |this )?up|install|deploy|provision|configure)\b`)
	reSETVM  = rx(`\b(build|make|create|spin up)\b(\s+[\w-]+){0,4}?\s+(servers?|hosts?|lxcs?|vms?|machines?|containers?|nas|cluster|box)\b`)
	reBIGC   = rx(`\b(fully|properly|secure|production|updated|latest|up to date|from scratch|full|https|ssl|tls|nightly|daily|weekly|every (night|day|week|hour)|on boot|at boot|automatic(ally)?)\b|with .{1,40} on it`)
	reDEVOPS = rx(`\b(dockerfile|docker build|docker image|image size|layers?|ci|pipeline|github actions|tests?|lint\w*|migration file|settings|options?|socket)\b|\b[\w-]+\.(go|py|js|ts|rs|java|rb|php|cs|json|toml|ini)\b`)

	// A build: a thing to build, the object of the verb ("build me a full
	// website"), and either a word for the whole of it or the features a
	// big one has. reBIGK are things that are big in themselves (a website,
	// a shop); reBIGK2 can be small (an app, a game, a CLI, an API), so
	// whole, entire or complete alone do not make them big ("make the whole
	// app work with the new api"), and features count only for a new one
	// ("a REST API ... with auth and a Postgres database").
	reBIGK    = rx(`\b(` + bigNouns + `)\b`)
	reBIGK2   = rx(`\b(` + smallNouns + `)\b`)
	reOBJ     = rx(`\b(?:build|create|make|write|develop|code|design|need|want|like)\s+(?:(?:me|us)\s+)?(?:(?:an?|the|my|our|one|some)\s+)?(?:[\w'-]+\s+){0,2}?(?:` + bigNouns + `|` + smallNouns + `)\b`)
	reNEWOBJ  = rx(`\b(?:build|create|make|write|develop|code|design|need|want|like)\s+(?:(?:me|us)\s+)?(?:an?|one)\s+(?:[\w'-]+\s+){0,2}?(?:` + smallNouns + `)\b`)
	reBIGW    = rx(`\b(full|from scratch|production|fully|multi-?page|end to end)\b|with (an? )?(admin|dashboard|log ?in|accounts|payments?)`)
	reBIGW2   = rx(`\b(complete|whole|entire)\b`)
	reFEATURE = rx(`\b(accounts?|payments?|admin|log ?-?in|sign ?-?up|auth\w*|database|db|sqlite|postgres\w*|dashboard|bookings?|booking|cart|checkout|orders|users|leaderboard|reports|inventory|notifications|roles|registration|subscriptions?)\b`)
	reBUILDNO = rx(`\b(full|complete|whole|entire)\s+([\w-]+\s+)?(docs?|documentation|readme|tests?|test suite|changelog|comments?|list|log|report|path|name|output|text|review|refactor|rewrite|width|height|screen|size|stop|config\w*|prompt|client|module|file|script|function|class|component|query|mode)\b|\bfull[- ](width|height|screen|size|page)\b|\b(write|create|make|update)\s+(the\s+|a\s+)?(\w+\s+)?(docs?|documentation|readme|tests?|changelog)\b`)
	// reBUILDSKIP: a change of what is there (a plan's goal "Rename the
	// variable across the whole app"), never a build.
	reBUILDSKIP = rx(`^\W*(rename|refactor|move|update|upgrade|fix|clean ?up|tidy|port|reformat)\b`)
	reOFF       = rx(`\b(no|without( a)?|skip the) checklist\b`)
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
	if !reBUILDNO.MatchString(bw) && !reBUILDSKIP.MatchString(bw) {
		obj := bw // a plan is there to build: its nouns need no verb
		if !plan {
			obj = strings.Join(reOBJ.FindAllString(bw, -1), " ")
		}
		big, small, whole := reBIGK.MatchString(obj), reBIGK2.MatchString(obj), reBIGW.MatchString(bw)
		feats := features(bw)
		if big && (whole || reBIGW2.MatchString(bw) || feats >= 2) || small && (whole || !plan && feats >= 2 && reNEWOBJ.MatchString(bw)) {
			out = append(out, Shape{Name: "build", Strong: true})
		}
	}
	return out
}

// The things a build makes (reOBJ).
const (
	bigNouns   = `web ?sites?|web ?apps?|online (?:shop|store)|web ?shop|e-?commerce|portal|saas|crm|(?:management|booking|inventory|ordering|ticketing|reservation|point of sale|pos) (?:system|app|site|platform)`
	smallNouns = `dashboard|admin (?:panel|dashboard|area|pages?|section|site|ui)|apis?|desktop app|pwa|games?|library|cli|apps?|platform|system|bot|service`
)

// features counts the different features a build names (accounts and
// log-in are one).
func features(w string) int {
	seen := map[string]bool{}
	for _, f := range reFEATURE.FindAllString(w, -1) {
		seen[featureKey(f)] = true
	}
	return len(seen)
}

// featureKey folds a feature's forms into one ("log-in", "login").
func featureKey(f string) string {
	f = strings.ToLower(strings.NewReplacer(" ", "", "-", "").Replace(f))
	switch {
	case strings.HasPrefix(f, "auth"), f == "login", f == "signup", f == "registration", f == "accounts", f == "account", f == "users":
		return "accounts"
	case f == "db", f == "sqlite", strings.HasPrefix(f, "postgres"):
		return "database"
	case strings.HasPrefix(f, "booking"):
		return "bookings"
	case strings.HasPrefix(f, "payment"), f == "checkout", f == "cart", strings.HasPrefix(f, "subscription"):
		return "payments"
	}
	return f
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

package memory

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"
)

// The indexed recall gives what the recall before it gave (refRecall,
// recall_ref_test.go), for every message: the same keys from the same
// message (scan against msgKeys' regular expressions), and the same hits
// in the same order from the same memory.

// Pieces messages are made of: names memory knows and ones it nearly knows,
// in the forms people write them, and what goes around them.
var (
	fuzzAddrs = []string{"192.0.2.50", "192.0.2.5", "192.0.2.500", "192.0.2.4", "192.0.2.80", "192.0.2.9", "192.0.3.5", "192.0.3.32",
		"192.0.2.60", "192.0.2.99", "10.11.11.4", "192.0.2.050", "0192.0.2.50", "192.0.2", "192.0.2.50.1", "1.2.3.4.5", "256.1.1.1",
		"192.0.2.50.", "192.0.2.50..", "192.0.2.50.x", "x192.0.2.50", "192.0.2.50x", "192.0.2.50_", "a.192.0.2.50", "192.0.2.50:22",
		"192.0.2.4 192.0.2.80", "192.0.2.4,192.0.2.80", "[2001:db8::1]", "[2001:DB8::1]", "2001:db8::1", "[::1]", "[2001:db8::zz]",
		"[1.2.3.4]", "[ffff]", "[192.0.2.50]", "[::ffff:192.0.2.50]", "[[2001:db8::1]]", "[2001:db8::1", "192.0.2.50\u00e9", "192.0.2.50\u017f"}
	fuzzCTs = []string{"CT 132", "ct132", "LXC #132", "lxc132", "vm 105", "VM105", "container 132", "Container\n132", "guest 12",
		"gue\u017ft 132", "GUE\u017fT 105", "ct 1", "ct 1234567", "ct132a", "act132", "ct_132", "ct #  132", "ct# 132", "CT\t132",
		"ct\r\n132", "lxc-132", "CT132.", "ct 0132", "ct 130", "ct131", "LXC 131", "vm #105", "ct\v132", "ct\u00a0132", "\u00e9ct 132",
		"ct 132\u00e9", "ct 13\u0662"}
	fuzzNames = []string{"pve", "PVE", "Pve", "web", "Web", "WEB", "box5", "Box5", "proxmox", "nas", "NAS", "db-1", "db_1", "db-1.",
		"db_1_", "my.host", "ct105", "lxc132", "LXC132", "good", "bad", "\u017ftrange", "strange", "Strange", "login", "log", "kelvin",
		"\u212aelvin", "pve.", "pve-", "-pve", "_pve", ".pve", "pve2", "pvex", "my box", "192.0.2.99", "ns1.lan", "box.lan"}
	fuzzUsers = []string{"root@pve", "root@web", "dc@example.com", "a@b", "root@192.0.2.4", "ROOT@PVE", "x.y-z@pve.", "@pve",
		"root@@pve", "root@\u017ftrange", "_@web", "-@web", "root@pve-", "root@-pve", "root@pve.lan", "user@nas", "u@db-1", "u@db_1",
		"u@ct105", "root@lxc132", "a@b@web", "root@my.host", "root@pve@web", "\u017f@web", "root@\u212aelvin"}
	fuzzNear = []string{"ssh", "SSH", "host", "server", "servers", "login", "log in", "log into", "LOG IN", "log\nin", "log, then in",
		"connect", "box", "scp", "rsync", "machine", "lxc", "ct", "vm", "container", "logs in"}
	fuzzWords = []string{"the", "deploy", "page", "make", "it", "and", "please", "look", "at", "again", "is", "slow", "caf\u00e9",
		"\u041f\u0440\u0438\u0432\u0435\u0442", "na\u00efve", "fix", "README", "\U0001F642", "nginx", "subject", "thing", "release",
		"checklist", "zigbee2mqtt", "charades", "Charades", "dev", "test", "suite", "hashtag", "dash", "\u043c\u0438\u0440"}
	fuzzSubjects = []string{"charades page", "Charades Page", "CHARADES page", "charades page.", "(charades page)", "charades_page",
		"charades-page", "charades  page", "release checklist", "Release Checklist", "zigbee2mqtt", "Zigbee2MQTT", "ct 132", "CT 132",
		"#hashtag subject", "# hashtag subject", "-dash thing", "\u041f\u0440\u0438\u0432\u0435\u0442 \u043c\u0438\u0440",
		"\u043f\u0440\u0438\u0432\u0435\u0442 \u043c\u0438\u0440", "web server", "the page", "deploy", "subject 5 thing",
		"Subject 1999 Thing", "subject 12 things", "dev server", "test suite", "nginx"}
	fuzzSeps = []string{" ", " ", " ", "  ", ", ", ". ", "\n", "\r\n", "\t", "?", "!", ":", ";", "/", "(", ")", "\"", "'", "-", "_",
		".", "@", "#", "[", "]", "\u2014", "\u201c", "\u201d", "\u00e9", "\u0436", "\U0001F642", "\u017f", "\u00a0", "", "=", "\\", "`"}
	// fuzzChars are what random text is made of: what the expressions
	// look at, a lot of it.
	fuzzChars = []string{"0", "1", "2", "5", "9", ".", ".", ":", "[", "]", "@", "#", " ", " ", "\n", "\t", "\r", "\f", "\v", "_",
		"-", "c", "t", "C", "T", "l", "x", "v", "m", "g", "u", "e", "s", "o", "n", "a", "i", "r", "w", "b", "p", "f", "\u017f",
		"\u00e9", "\u0436", "\u00a0", "\U0001F642", "ct", "lxc", "vm", "guest", "container", "192.0.2.", "log", "in", "web", "pve"}
)

// fuzzMessage is a message of names, near misses, words and separators;
// one in eight is random text of fuzzChars.
func fuzzMessage(r *rand.Rand, extra []string) string {
	var b strings.Builder
	if r.Intn(8) == 0 {
		for n := r.Intn(60); n >= 0; n-- {
			b.WriteString(fuzzChars[r.Intn(len(fuzzChars))])
		}
		return b.String()
	}
	pools := [][]string{fuzzAddrs, fuzzCTs, fuzzNames, fuzzUsers, fuzzNear, fuzzWords, fuzzWords, fuzzSubjects, extra}
	for n := 1 + r.Intn(14); n > 0; n-- {
		pool := pools[r.Intn(len(pools))]
		if len(pool) == 0 {
			continue
		}
		w := pool[r.Intn(len(pool))]
		switch r.Intn(6) {
		case 0:
			w = strings.ToUpper(w)
		case 1:
			w = strings.ToLower(w)
		}
		b.WriteString(w)
		b.WriteString(fuzzSeps[r.Intn(len(fuzzSeps))])
	}
	return b.String()
}

// sameLength reports a text whose every character is as long in lower
// case: the message the old msgKeys cut its words' said from as it cut
// them from its lower case. A byte that is not UTF-8 is not: it is one
// byte, and three in lower case (strings.ToLower makes it U+FFFD).
func sameLength(text string) bool {
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		if utf8.RuneLen(unicode.ToLower(r)) != size {
			return false
		}
		i += size
	}
	return true
}

// scanIndex is an index for the scan alone: the names memory knows, and
// no subject in its parts.
func scanIndex(known map[string]bool) *recallIndex {
	return &recallIndex{known: known, parts: [2]*notesIndex{{subjects: map[string][]int32{}}, {subjects: map[string][]int32{}}}}
}

// The scan finds what msgKeys' expressions found, in the same order, with
// the same words said, for random messages and random sets of names
// memory knows; and the subjects' first words phraseWords found.
func TestScanSameAsMsgKeys(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	knownPool := []string{"pve", "web", "box5", "proxmox", "nas", "db-1", "db_1", "my.host", "ct105", "lxc132", "ct132", "good",
		"\u017ftrange", "strange", "login", "log", "pve.lan", "a", "b", "ab", "c", "t", "w", "e", "web.", "example.com", "kelvin",
		"192.0.2.99", "pve2", "in", "ssh", "box", "lan", "ct", "1", "12"}
	subjPool := []string{"charades", "release", "zigbee2mqtt", "ct", "web", "subject", "the", "deploy", "\u043f\u0440\u0438\u0432\u0435\u0442",
		"dev", "test", "nginx", "a", "in", "log", "192", "2", "pve"}
	n, withKeys, cases := 100000, 0, 0
	if testing.Short() {
		n = 20000
	}
	for i := 0; i < n; i++ {
		ix := scanIndex(map[string]bool{})
		for _, w := range knownPool {
			if r.Intn(3) == 0 {
				ix.known[w] = true
			}
		}
		for j, w := range subjPool {
			if r.Intn(3) == 0 {
				ix.parts[r.Intn(2)].addSubject(w, j) // yours or the project's
			}
		}
		msg := fuzzMessage(r, nil)
		if !sameLength(msg) {
			continue
		}
		cases++
		got, subj := ix.scan(msg)
		want := refMsgKeys(msg, ix.known)
		if len(got) == 0 {
			got = nil
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("message %q, known %v:\nscan    %+v\nmsgKeys %+v", msg, ix.known, got, want)
		}
		if len(want) > 0 {
			withKeys++
		}
		words := refPhraseWords(strings.ToLower(msg))
		var wantSubj, gotSubj []int32
		for j, w := range subjPool {
			if (ix.parts[0].subjects[w] != nil || ix.parts[1].subjects[w] != nil) && words[w] {
				wantSubj = append(wantSubj, int32(j))
			}
		}
		gotSubj = append(append(gotSubj, subj[0]...), subj[1]...)
		sort.Slice(gotSubj, func(a, b int) bool { return gotSubj[a] < gotSubj[b] })
		if !reflect.DeepEqual(gotSubj, wantSubj) {
			t.Fatalf("message %q: subjects' first words %v, phraseWords %v", msg, gotSubj, wantSubj)
		}
	}
	t.Logf("%d messages, %d with keys: the scan's keys and subjects are msgKeys' and phraseWords'", cases, withKeys)
}

// A long message: what an address cap leaves, a pasted log's thousands of
// addresses, containers and names, and the cut of recallText.
func TestScanSameAsMsgKeysLong(t *testing.T) {
	r := rand.New(rand.NewSource(2))
	known := map[string]bool{"pve": true, "web": true, "box5": true, "ct105": true, "login": true}
	ix := scanIndex(known)
	cases, capped := 0, 0
	for i := 0; i < 400; i++ {
		var b strings.Builder
		lines := 1 + r.Intn(600)
		for l := 0; l < lines; l++ {
			switch r.Intn(5) {
			case 0:
				fmt.Fprintf(&b, "10.%d.%d.%d - - GET /x %d\n", r.Intn(4), r.Intn(4), r.Intn(40), r.Intn(500))
			case 1:
				fmt.Fprintf(&b, "CT %d web %s\r\n", 100+r.Intn(80), fuzzNear[r.Intn(len(fuzzNear))])
			case 2:
				fmt.Fprintf(&b, "root@%s [2001:db8::%x]\n", fuzzNames[r.Intn(len(fuzzNames))], r.Intn(60))
			default:
				b.WriteString(fuzzMessage(r, nil) + "\n")
			}
		}
		msg := recallText(strings.ReplaceAll(b.String(), "K", "K"))
		if !sameLength(msg) {
			continue
		}
		cases++
		got, _ := ix.scan(msg)
		want := refMsgKeys(msg, known)
		if !reflect.DeepEqual(got, want) && !(len(got) == 0 && len(want) == 0) {
			t.Fatalf("a %d-byte message:\nscan    %+v\nmsgKeys %+v", len(msg), got, want)
		}
		if len(want) == maxKeys {
			capped++
		}
	}
	if cases < 300 || capped == 0 {
		t.Fatalf("%d long messages compared, %d of them with the most keys", cases, capped)
	}
	t.Logf("%d long messages, %d with the most keys: the scan's keys are msgKeys'", cases, capped)
}

// A message with a character whose lower case is longer or shorter (the
// Kelvin sign, İ, a byte that is not UTF-8) before a name: msgKeys cut the
// name's said from the message where the lower case had it (another part
// of the message, or past its end: a panic); the scan says the name as
// written.
func TestScanSaysNamesAsWritten(t *testing.T) {
	ix := scanIndex(map[string]bool{"pve": true, "web": true, "kelvin": true})
	for msg, want := range map[string]string{
		"\u212a\u212a\u212a ssh to pve":         "pve",
		"\u0130\u0130 connect to web, then pve": "web",
		"\xff\xfe\xfd ssh pve":                  "pve",
		"\u023a\u023a\u023a ssh web":            "web",
		"ssh \u212aelvin":                       "\u212aelvin",
	} {
		keys, _ := ix.scan(msg)
		if len(keys) == 0 || keys[0].said != want {
			t.Errorf("%q: %+v", msg, keys)
		}
	}
}

// richStore is a memory of the forms names take: machines reached by an
// ssh alias, by address, as containers and VMs (some last used in the same
// second), dotless and IPv6 addresses, names the user gave; notes of yours
// and the project's naming them in their hosts and text, strong and weak
// subjects (one that starts with no word character, one not in ASCII), a
// note id in both folders at the same time, long notes for the byte cap;
// and an ssh config with aliases, wildcards, negations, an alias that is a
// container's name and one that is an address, and a name a Host line has
// that its negation rules out while a wildcard gives it a HostName (gone:
// not an alias).
func richStore(t *testing.T) (*Store, []string) {
	t.Helper()
	root := t.TempDir()
	cfgPath := filepath.Join(t.TempDir(), "config")
	os.WriteFile(cfgPath, []byte("Host pve proxmox\n  HostName 192.0.2.4\n  User root\nHost web\n  HostName 192.0.2.80\n"+
		"Host ct105 box5\n  HostName 192.0.3.5\nHost *.lan\n  User admin\nHost !bad good\n  HostName 192.0.2.77\n"+
		"Host nas\n  HostName=192.0.2.9\nHost LXC132\n  HostName 192.0.2.50\nHost db-1 db_1\n  HostName 192.0.2.60\n"+
		"Host \u017ftrange\n  HostName 192.0.2.61\nHost 192.0.2.99\n  HostName 192.0.2.4\nHost Kelvin\n  HostName %h.example\n"+
		"Host my.host\n  User me\nHost gone !gone\n  User x\nHost g*\n  HostName 192.0.2.88\n"), 0o600)
	at := time.Date(2026, 12, 20, 9, 0, 0, 0, time.Local)
	s := Open(root, Options{SSHConfig: cfgPath, MaxNotes: 5000, Now: func() time.Time { return at }})
	conf := s.SSH()
	rec := func(uses []HostUse, min int, cmd string) {
		act := Activity{At: at.Add(time.Duration(min) * time.Minute), Project: `D:\Projects\charades`, Commands: []string{cmd}, OK: true}
		if err := s.Record(uses, act); err != nil {
			t.Fatal(err)
		}
	}
	rec(ParseHostCommands("ssh pve uptime", conf), 1, "uptime")
	rec(ParseHostCommands("ssh web uptime", conf), 2, "uptime")
	rec([]HostUse{{Kind: "pct", Address: "192.0.2.50", CT: "132"}, {Kind: "pct", Address: "192.0.2.50", CT: "130"}, {Kind: "pct", Address: "192.0.2.50", CT: "131"}}, 3, "systemctl reload nginx")
	rec([]HostUse{{Kind: "ssh", User: "root", Address: "192.0.2.50"}}, 3, "df -h")
	rec([]HostUse{{Kind: "qm", Address: "192.0.2.4", CT: "105"}}, 4, "qm status 105")
	rec([]HostUse{{Kind: "ssh", Address: "2001:db8::1"}}, 5, "uptime")
	rec([]HostUse{{Kind: "ssh", User: "dc", Address: "nas"}}, 5, "zpool status")
	rec([]HostUse{{Kind: "ssh", Address: "192.0.3.5", Alias: "box5"}}, 6, "uptime")
	rec([]HostUse{{Kind: "ssh", Address: "10.11.11.4"}}, 6, "uptime")
	rec([]HostUse{{Kind: "ssh", Address: "192.0.2.61", Alias: "\u017ftrange"}}, 7, "uptime")
	rec([]HostUse{{Kind: "ssh", Address: "strange"}}, 7, "uptime") // its key is \u017ftrange with case folded
	s.AddAlias("192.0.2.80", "frontend")
	s.AddAlias("nas", "my box")
	write := func(scope Scope, id string, n Note) {
		n.ID, n.Scope = id, scope
		if n.Kind == "" {
			n.Kind = "note"
		}
		if scope == Project {
			n.Project = proj
		}
		dir, _ := dirOf(scope, n.Project)
		os.MkdirAll(filepath.Join(root, dir), 0o700)
		if err := os.WriteFile(filepath.Join(root, dir, id+".md"), formatNote(n), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	long := strings.Repeat("It also says a lot more about it, ", 12)
	write(User, "20261201-100000", Note{Kind: "host", Subject: "ct132 charades", Text: "The charades page runs in LXC CT 132 (192.0.2.50).", Hosts: []string{"192.0.2.50", "ct132"}})
	write(Project, "20261201-100100", Note{Subject: "charades page", Text: "Deploy with make deploy. " + long})
	write(Project, "20261201-100200", Note{Subject: "release checklist", Text: "Tag, build, upload the binaries, then the notes."})
	write(User, "20261201-100300", Note{Subject: "zigbee2mqtt", Text: "The zigbee bridge runs in docker on nas."})
	write(Project, "20261201-100400", Note{Subject: "ct 132", Text: "Its nginx serves /srv/charades."})
	write(User, "20261201-100500", Note{Subject: "#hashtag subject", Text: "A subject that starts with a hash."})
	write(Project, "20261201-100600", Note{Subject: "-dash thing", Text: "A subject that starts with a dash."})
	write(User, "20261201-100700", Note{Subject: "\u041f\u0440\u0438\u0432\u0435\u0442 \u043c\u0438\u0440", Text: "A subject in Cyrillic."})
	write(Project, "20261201-100800", Note{Subject: "web server", Text: "Weak subject."})
	write(Project, "20261201-100900", Note{Subject: "the page", Text: "Weak subject."})
	write(Project, "20261201-101000", Note{Subject: "deploy", Text: "Deploys need the VPN."})
	write(User, "20261201-101100", Note{Kind: "host", Text: "The Proxmox host holds the containers. " + long, Hosts: []string{"pve"}})
	write(User, "20261201-101200", Note{Kind: "host", Text: "nginx on web serves the site.", Hosts: []string{"web"}})
	write(Project, "20261201-101300", Note{Text: "VM 105 runs Home Assistant.", Hosts: []string{"LXC 105"}})
	write(User, "20261201-101400", Note{Text: "The root login there is by key.", Hosts: []string{"root@192.0.2.4"}})
	write(Project, "20261201-101500", Note{Text: "box5 holds the builds.", Hosts: []string{"box5"}})
	write(User, "20261201-101600", Note{Text: "The NAS keeps the backups.", Hosts: []string{"nas", "my box"}})
	write(Project, "20261201-101700", Note{Text: "The IPv6 host is [2001:db8::1].", Hosts: []string{"2001:db8::1"}})
	write(User, "20261201-101800", Note{Text: "The frontend is the web box.", Hosts: []string{"frontend"}})
	for i, h := range []string{"gone", "good", "bad", "db_1", "\u017ftrange", "kelvin", "my.host", "192.0.2.99", "lxc132", "Box5", "ct105"} {
		write(Project, fmt.Sprintf("20261201-1019%02d", i), Note{Text: "A note on " + h + ".", Hosts: []string{h}})
	}
	// The same id in both folders, the same time: yours first.
	write(User, "20261202-090000", Note{Text: "Both say 192.0.2.50 and CT 130."})
	write(Project, "20261202-090000", Note{Text: "Both say 192.0.2.50 and CT 130."})
	// Newer by an update.
	write(Project, "20261115-080000", Note{Subject: "old but updated", Text: "Updated about ct 131.", Updated: at.Add(time.Hour)})
	for i := 0; i < 60; i++ {
		hosts := []string{[]string{"192.0.2.50", "ct132", "pve", "web", "192.0.2.4", "ct130", "box5", "nas"}[i%8]}
		write([]Scope{User, Project}[i%2], fmt.Sprintf("20261203-%06d", i), Note{Kind: "host", Subject: fmt.Sprintf("subject %d thing", i),
			Text: fmt.Sprintf("Filler %d on %s: %s", i, hosts[0], strings.Repeat("words ", i%40)), Hosts: hosts})
	}
	extra := []string{"gone", "ssh gone", "192.0.2.88", "frontend", "my box", "old but updated", "subject 7 thing", "Subject 33 Thing", "zigbee2mqtt", "192.0.2.61",
		"192.0.2.77", "10.11.11.4", "ct130", "CT 131", "vm 105", "root@nas", "root@frontend", "dc@box5"}
	return s, extra
}

// sameHits compares two recalls' hits field by field.
func sameHits(a, b []Hit) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !reflect.DeepEqual(a[i], b[i]) {
			return false
		}
	}
	return true
}

// recallBoth recalls msg with the index and with the reference, each with
// its own seen, and fails on any difference in the hits or in what they
// add to seen.
func recallBoth(t *testing.T, s *Store, msg, project string, seenA, seenB map[string]bool) []Hit {
	t.Helper()
	got := s.Recall(msg, project, seenA)
	want := s.refRecall(msg, project, seenB)
	if !sameHits(got, want) {
		t.Fatalf("message %q (project %q):\nindexed   %s %s\nreference %s %s", msg, project, FormatHits(got, 0), whys(got), FormatHits(want, 0), whys(want))
	}
	if !reflect.DeepEqual(seenA, seenB) {
		t.Fatalf("message %q: seen %v, reference %v", msg, seenA, seenB)
	}
	return got
}

func whys(h []Hit) string {
	var w []string
	for _, x := range h {
		w = append(w, x.Why)
	}
	return fmt.Sprintf("%q", w)
}

// The indexed recall brings what the reference brought, in the same order,
// with the same Why, for thousands of messages over a rich memory changed
// between rounds (notes saved, changed and forgotten, machines recorded
// and forgotten, aliases added, files written and deleted by another
// program, the ssh config changed), for this project, none and another,
// with each message's own seen and a conversation's.
func TestRecallSameAsReference(t *testing.T) {
	s, extra := richStore(t)
	r := rand.New(rand.NewSource(3))
	rounds, per := 60, 250
	if testing.Short() {
		rounds = 12
	}
	compared, withHits, hits := 0, 0, 0
	convA, convB := map[string]bool{}, map[string]bool{}
	for round := 0; round < rounds; round++ {
		for i := 0; i < per; i++ {
			msg := fuzzMessage(r, extra)
			if !sameLength(msg) {
				continue // the reference cut a word's said from elsewhere (TestScanSaysNamesAsWritten)
			}
			project := []string{proj, proj, proj, "", "other-1a2b3c4d", "../x"}[r.Intn(6)]
			var got []Hit
			switch r.Intn(4) {
			case 0:
				got = recallBoth(t, s, msg, project, nil, nil)
			case 1:
				got = recallBoth(t, s, msg, project, convA, convB)
				if r.Intn(20) == 0 {
					convA, convB = map[string]bool{}, map[string]bool{} // a new conversation
				}
			default:
				got = recallBoth(t, s, msg, project, map[string]bool{}, map[string]bool{})
			}
			compared++
			if len(got) > 0 {
				withHits++
				hits += len(got)
			}
		}
		mutateMemory(t, s, r, round)
	}
	if withHits < compared/4 {
		t.Fatalf("only %d of %d messages brought anything", withHits, compared)
	}
	t.Logf("%d messages over %d rounds of changes, %d with hits (%d hits): the same as the reference", compared, rounds, withHits, hits)
}

// mutateMemory changes memory between rounds, one way a round.
func mutateMemory(t *testing.T, s *Store, r *rand.Rand, round int) {
	t.Helper()
	pick := func(list []string) string { return list[r.Intn(len(list))] }
	notes := s.Notes(All, proj)
	switch round % 12 {
	case 0:
		s.Add(Note{Kind: "host", Subject: pick([]string{"charades page", "new box", "zigbee2mqtt", "ct 131 notes", ""}),
			Text: "Saved in round " + fmt.Sprint(round) + " about " + pick(fuzzAddrs), Hosts: []string{pick(fuzzNames), pick(fuzzAddrs)}, Project: proj})
	case 1:
		if len(notes) > 0 {
			n := notes[r.Intn(len(notes))]
			sub, hosts := pick(fuzzSubjects), []string{pick(fuzzNames)}
			if _, _, err := s.Update(n.Scope, n.Project, n.ID, Patch{Subject: &sub, Hosts: &hosts}); err != nil {
				t.Fatal(err)
			}
		}
	case 2:
		if len(notes) > 0 {
			n := notes[r.Intn(len(notes))]
			if _, err := s.Forget(n.Scope, n.Project, n.ID); err != nil {
				t.Fatal(err)
			}
		}
	case 3:
		s.Record([]HostUse{{Kind: "ssh", User: "root", Address: fmt.Sprintf("192.0.2.%d", 100+round)}, {Kind: "pct", Address: "192.0.2.4", CT: fmt.Sprint(140 + round)}},
			Activity{At: time.Date(2026, 12, 20, 9, 3, 0, 0, time.Local), Commands: []string{"uptime"}})
	case 4:
		hosts := s.Hosts()
		s.AddAlias(hosts[r.Intn(len(hosts))].Key, pick([]string{"frontend2", "backup", "kelvin", "Web", "the box", "db-1"}))
	case 5:
		hosts := s.Hosts()
		if err := s.ForgetHost(hosts[r.Intn(len(hosts))].Key); err != nil {
			t.Fatal(err)
		}
	case 6: // another program writes a note
		n := Note{ID: fmt.Sprintf("20261210-%06d", round), Scope: Project, Project: proj, Kind: "note", Subject: pick(fuzzSubjects),
			Text: "Written by another Kyro about " + pick(fuzzCTs), Hosts: []string{pick(fuzzNames)}}
		os.WriteFile(filepath.Join(s.root, proj, n.ID+".md"), formatNote(n), 0o600)
		s.mu.Lock()
		delete(s.dirAt, proj) // as 30 s later, or after its folder's time changed
		s.mu.Unlock()
	case 7: // and deletes one
		if len(notes) > 0 {
			n := notes[r.Intn(len(notes))]
			dir, _ := dirOf(n.Scope, n.Project)
			os.Remove(filepath.Join(s.root, dir, n.ID+".md"))
			s.mu.Lock()
			delete(s.dirAt, dir)
			s.mu.Unlock()
		}
	case 8: // the ssh config changes
		f, err := os.OpenFile(s.o.SSHConfig, os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(f, "Host %s\n  HostName %s\n", pick([]string{"frontend", "nas2", "Web", "lxc132", "pve"}), pick([]string{"192.0.2.80", "192.0.2.50", "192.0.2.4", "nas"}))
		f.Close()
		s.sshMu.Lock()
		s.sshAt, s.sshMod = time.Time{}, time.Time{}
		s.sshMu.Unlock()
	case 9: // another program changes a note in place
		if len(notes) > 0 {
			n := notes[r.Intn(len(notes))]
			n.Subject, n.Hosts, n.Text = pick(fuzzSubjects), []string{pick(fuzzNames)}, n.Text+" Changed about "+pick(fuzzAddrs)+"."
			dir, _ := dirOf(n.Scope, n.Project)
			os.WriteFile(filepath.Join(s.root, dir, n.ID+".md"), formatNote(n), 0o600)
			s.mu.Lock()
			delete(s.dirAt, dir)
			s.mu.Unlock()
		}
	case 10: // a note moved to the other scope
		if len(notes) > 0 {
			n := notes[r.Intn(len(notes))]
			to := map[Scope]Scope{User: Project, Project: User}[n.Scope]
			if _, _, err := s.Update(n.Scope, proj, n.ID, Patch{Scope: &to}); err != nil {
				t.Fatal(err)
			}
		}
	case 11: // a record changed where it is kept with no write, as Record changed it before it wrote it till it took a copy (a write that failed left it so)
		s.mu.Lock()
		unlock, err := s.lock()
		if err != nil {
			t.Fatal(err)
		}
		files := s.refresh(hostsDir)
		var names []string
		for name := range files {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			if e := files[name]; e.host != nil && r.Intn(4) == 0 {
				e.host.Aliases = append(e.host.Aliases, pick([]string{"spare", "kelvin", "Web", "box9", "CT 777"}))
			}
		}
		unlock()
		s.mu.Unlock()
	}
}

// The same over the benchmark's memory: 2,000 notes, 200 machines, 60 ssh
// hosts.
func TestRecallSameAsReferenceLarge(t *testing.T) {
	if testing.Short() {
		t.Skip("the reference takes ~10 ms a message")
	}
	s := benchStore(t)
	r := rand.New(rand.NewSource(4))
	extra := []string{"192.0.3.32", "CT 132", "ct150", "box5", "box59", "root@box7", "ssh box12", "ct 159", "subject 77 thing",
		"Subject 1500 thing", "192.0.2.50", "192.0.0.0", "192.0.1.1", "192.0.17.17", "the box9 server"}
	compared, withHits := 0, 0
	for i := 0; i < 150; i++ {
		msg := fuzzMessage(r, extra)
		if !sameLength(msg) {
			continue
		}
		if got := recallBoth(t, s, msg, proj, map[string]bool{}, map[string]bool{}); len(got) > 0 {
			withHits++
		}
		compared++
	}
	t.Logf("%d messages, %d with hits: the same as the reference", compared, withHits)
}

// sameLength takes a byte that is not UTF-8 for the change in length it
// is (one byte, U+FFFD's three in lower case), so the equivalence tests
// leave such a message out as they leave out the Kelvin sign; and what it
// passes is a message strings.ToLower keeps every character's place in.
func TestSameLength(t *testing.T) {
	for text, want := range map[string]bool{
		"ssh to pve":                true,
		"café ж \U0001F642":         true,
		"� is U+FFFD itself":        true,
		"\xff":                      false,
		"ssh \xfe pve":              false,
		string([]byte{0xe2, 0x84}):  false, // a character cut short
		"K":                         false,
		"İ":                         false,
		"Ⱥ is longer in lower case": false,
	} {
		if got := sameLength(text); got != want {
			t.Errorf("sameLength(%q) = %v", text, got)
		}
	}
	r := rand.New(rand.NewSource(6))
	bad := []string{"\xff", "\xc3", "\xe2\x84", "K", "İ", "Ⱥ"}
	for i := 0; i < 20000; i++ {
		msg := fuzzMessage(r, bad)
		if !sameLength(msg) {
			continue
		}
		low := strings.ToLower(msg)
		if len(low) != len(msg) {
			t.Fatalf("%q: sameLength, but %d bytes in lower case", msg, len(low))
		}
		for j := 0; j < len(msg); {
			r, size := utf8.DecodeRuneInString(msg[j:])
			if low[j:j+size] != string(unicode.ToLower(r)) {
				t.Fatalf("%q: sameLength, but its lower case moves byte %d", msg, j)
			}
			j += size
		}
	}
}

// A subject a message says after a character whose lower case is longer
// or shorter (Ⱥ is longer, the Kelvin sign and İ shorter, a byte that is
// not UTF-8 is U+FFFD there): its Why is the subject as the message says
// it, read as a name said is (TestScanSaysNamesAsWritten), where it was cut
// from the lower case's place (another part of the message, when the
// lengths evened out before its end) or was the note's own subject.
func TestRecallSaysSubjectsAsWritten(t *testing.T) {
	s := Open(t.TempDir(), Options{SSHConfig: "-"})
	if _, err := s.Add(Note{Subject: "Charades page", Text: "The charades page runs in a container.", Project: proj}); err != nil {
		t.Fatal(err)
	}
	for msg, want := range map[string]string{
		"ȺȺ charades page K":           "charades page",
		"KK the CHARADES Page is slow": "CHARADES Page",
		"\xff\xfe the charades PAGE":   "charades PAGE",
		"İ charades page":              "charades page",
		"the Charades page, again":     "Charades page",
		"charAdes page KȺȺ":            "charAdes page",
	} {
		if hits := s.Recall(msg, proj, map[string]bool{}); len(hits) != 1 || hits[0].Why != want {
			t.Errorf("%q: %s", msg, whys(hits))
		}
	}
	// written, for every subject a random message holds as phrase finds
	// it: the message's own text, whose lower case is the subject.
	r := rand.New(rand.NewSource(7))
	odd := []string{"\xff", "\xc3", "K", "İ", "Ⱥ", "KȺȺ", "ſ"}
	subjects := []string{"charades page", "release checklist", "zigbee2mqtt", "ct 132", "привет мир", "kelvin", "ſtrange"}
	found := 0
	for i := 0; i < 20000; i++ {
		msg := fuzzMessage(r, append(odd, fuzzSubjects...))
		low := strings.ToLower(msg)
		for _, sub := range subjects {
			at := phrase(low, sub)
			if at < 0 {
				continue
			}
			said, ok := written(msg, at, at+len(sub))
			if !ok || strings.ToLower(said) != sub {
				t.Fatalf("%q: subject %q said %q (%v)", msg, sub, said, ok)
			}
			found++
		}
	}
	if found < 1000 {
		t.Fatalf("only %d subjects found", found)
	}
	if _, ok := written("Ⱥ", 1, 3); ok {
		t.Error("written inside a character's lower case")
	}
}

// A recall's index is made once, and again only after memory changed:
// messages with nothing changed between them make it once, whatever else
// reads memory between them (the lists, a count, a search, a machine's
// recall); one change makes it once more, with only the parts the change
// touched: a project's note that project's notes' part, a machine reached
// the machines' part, a note of yours your notes' part. Another project's
// index has its own notes' part and shares yours and the machines'.
// Counted, not timed (TestRecallUnder5ms times it).
func TestRecallIndexMadeOnce(t *testing.T) {
	s, extra := richStore(t)
	r := rand.New(rand.NewSource(5))
	messages := func(n int, project string) {
		for i := 0; i < n; i++ {
			s.Recall(fuzzMessage(r, extra), project, map[string]bool{})
			switch i % 6 { // what else a turn may read
			case 0:
				s.Hosts()
			case 1:
				s.Notes(All, project)
			case 2:
				s.Count(project)
			case 3:
				s.Search(Query{Text: "charades page", Project: project})
			case 4:
				s.RecallMachine(HostUse{Kind: "ssh", Address: "192.0.2.50"}, project, map[string]bool{})
			case 5:
				s.HasNote(HostUse{Kind: "pct", Address: "192.0.2.50", CT: "132"}, project)
				s.Stamp(All, project)
			}
		}
	}
	const n = 300
	check := func(after string, want recallMade) {
		t.Helper()
		if got := recallMadeOf(s); got != want {
			t.Fatalf("%d messages %s: made %+v, want %+v", n, after, got, want)
		}
	}
	messages(n, proj)
	check("with nothing changed", recallMade{indexes: 1, notes: 2, machines: 1})
	if _, err := s.Add(Note{Subject: "new topic", Text: "Saved between messages about 192.0.2.50.", Project: proj}); err != nil {
		t.Fatal(err)
	}
	messages(n, proj)
	check("after a project's note was saved", recallMade{indexes: 2, notes: 3, machines: 2})
	if err := s.Record([]HostUse{{Kind: "ssh", User: "root", Address: "192.0.2.70"}}, Activity{Commands: []string{"uptime"}}); err != nil {
		t.Fatal(err)
	}
	messages(n, proj)
	check("after a machine was reached", recallMade{indexes: 3, notes: 3, machines: 3})
	if _, err := s.Add(Note{Scope: User, Subject: "your topic", Text: "Yours, saved between messages."}); err != nil {
		t.Fatal(err)
	}
	messages(n, proj)
	check("after a note of yours was saved", recallMade{indexes: 4, notes: 4, machines: 4})
	const other = "other-1a2b3c4d"
	messages(n, other)
	messages(n, proj)
	check("in another project, then this one again", recallMade{indexes: 5, notes: 5, machines: 4})
	s.mu.Lock()
	a, b := s.recall.byProject[proj], s.recall.byProject[other]
	shared := a.parts[0] == b.parts[0] && a.parts[0] == s.recall.user && a.machinesIndex == b.machinesIndex && a.parts[1] != b.parts[1]
	s.mu.Unlock()
	if !shared {
		t.Fatal("two projects' indexes do not share your notes' part and the machines'")
	}
}

// Your notes are in one part every project's index shares: with 5,000
// notes of yours, a project's index of its own 50 notes costs ~10 KB
// besides it (the first project's, with your notes' part and the
// machines', ~450 KB), where each project's index held yours again (~460
// KB each, 3.7 MB for 8 projects, now ~0.5 MB). At most recallCap
// projects' indexes are kept.
func TestRecallIndexSharesYourNotes(t *testing.T) {
	if testing.Short() {
		t.Skip("5,000 notes")
	}
	s := Open(t.TempDir(), Options{SSHConfig: "-", MaxNotes: 6000})
	var user []Note
	for i := 0; i < 5000; i++ {
		user = append(user, Note{ID: fmt.Sprintf("20261201-%06d", i), Scope: User, Kind: "host", Subject: fmt.Sprintf("subject %d thing", i),
			Text:  fmt.Sprintf("Note %d says the service on 192.0.%d.%d listens on port %d and deploys with make release.", i, i%250, i%200, 3000+i),
			Hosts: []string{fmt.Sprintf("192.0.%d.%d", i%250, i%200), fmt.Sprintf("ct%d", 100+i%300), fmt.Sprintf("box%d", i%40)}})
	}
	putNotes(t, s, userDir, user)
	var projects []string
	for p := 0; p < recallCap+3; p++ {
		pr := fmt.Sprintf("proj%d-1a2b3c4d", p)
		projects = append(projects, pr)
		var notes []Note
		for i := 0; i < 50; i++ {
			notes = append(notes, Note{ID: fmt.Sprintf("20261202-%06d", i), Scope: Project, Project: pr, Kind: "project", Subject: fmt.Sprintf("p%d topic %d", p, i),
				Text: fmt.Sprintf("Project %d note %d on 192.0.9.%d.", p, i, i), Hosts: []string{fmt.Sprintf("192.0.9.%d", i)}})
		}
		putNotes(t, s, pr, notes)
	}
	for i := 0; i < 50; i++ {
		s.Record([]HostUse{{Kind: "ssh", User: "root", Address: fmt.Sprintf("192.0.3.%d", i), CT: fmt.Sprint(100 + i)}}, Activity{Commands: []string{"uptime"}})
	}
	const msg = "ssh box3 and look at 192.0.2.50 and the p1 topic 7"
	before := heapInUse()
	s.Recall(msg, projects[0], map[string]bool{})
	first := heapInUse() - before
	for _, pr := range projects[1:recallCap] {
		if hits := s.Recall(msg, pr, map[string]bool{}); len(hits) == 0 {
			t.Fatalf("%s: no hits", pr)
		}
	}
	more := heapInUse() - before - first
	t.Logf("5,000 notes of yours, 50 a project: the first project's index %d KB, each of %d more %d KB, all %d KB",
		first>>10, recallCap-1, more/int64(recallCap-1)>>10, (first+more)>>10)
	if more > first {
		t.Errorf("%d more projects' indexes take %d KB, more than the first's %d KB: each holds your notes again", recallCap-1, more>>10, first>>10)
	}
	for _, pr := range projects[recallCap:] {
		s.Recall(msg, pr, map[string]bool{})
	}
	s.mu.Lock()
	kept := len(s.recall.byProject)
	s.mu.Unlock()
	if kept > recallCap {
		t.Errorf("%d projects' indexes kept, over %d", kept, recallCap)
	}
	runtime.KeepAlive(s)
}

// putNotes puts notes in a folder of s as if it had read them from their
// files just now (5,000 files are slow to write and read on Windows).
func putNotes(t *testing.T, s *Store, dir string, notes []Note) {
	t.Helper()
	path := filepath.Join(s.root, dir)
	if err := os.MkdirAll(path, 0o700); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	files := make(map[string]*entry, len(notes))
	for _, n := range notes {
		files[n.ID+".md"] = &entry{size: 1, mod: fi.ModTime(), note: &n, meta: metaOf(n)}
	}
	s.mu.Lock()
	s.dirs[dir] = files
	s.dirAt[dir] = dirSeen{mod: fi.ModTime(), listed: time.Now()}
	s.changed(dir)
	s.mu.Unlock()
}

// heapInUse is what the heap holds after a collection.
func heapInUse() int64 {
	var m runtime.MemStats
	runtime.GC()
	runtime.GC()
	runtime.ReadMemStats(&m)
	return int64(m.HeapAlloc)
}

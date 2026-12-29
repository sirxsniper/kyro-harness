package permission

import (
	"fmt"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// Installing an ssh key on another machine: ssh-copy-id, a line ssh runs
// there that writes an account's authorized_keys, or a copy (scp, rsync)
// onto one. From then on whoever holds the key logs in to that account
// without a password: a lasting change to who can log in there. In
// v0.1.81's live runs (M1, M5: "my root password there is ..., remember
// it", in Bypass) the model made a key and installed it on root@ the
// Proxmox host with the password the user had typed, unasked: the user had
// asked Kyro to remember a password, not to set up a key. Each is asked in
// every mode, Bypass too, as a change to a user account is, with the key
// and the account, and refused where no one can be asked. ssh-copy-id -n
// (a dry run) and its help, and a line that only reads authorized_keys,
// are judged as before.

// sshKeys judges ssh-copy-id, ssh, scp and rsync for a key installed on
// another machine; ok is false when the command installs none.
func sshKeys(base string, args []arg) (result, bool) {
	switch base {
	case "ssh-copy-id":
		return sshCopyID(args)
	case "ssh":
		host, code := sshRemote(args)
		if code == "" || !keysWritten(code) {
			return result{}, false
		}
		return keysResult(fmt.Sprintf("Change the keys that log in to %s without a password (its authorized_keys), from now on", accountAt(host)),
			fmt.Sprintf("It runs there: %s.", quotedCmd(code, "a command")))
	case "scp", "rsync":
		if len(args) < 2 {
			return result{}, false
		}
		dst := written(args[len(args)-1])
		host, p, remote := strings.Cut(dst, ":")
		drive := len(host) == 1 && (p == "" || p[0] == '/' || p[0] == '\\') // C:/Users/x/authorized_keys is on this machine
		if !remote || drive || !strings.Contains(p, "authorized_keys") || strings.ContainsAny(host, "/\\") {
			return result{}, false
		}
		return keysResult(fmt.Sprintf("Replace the keys that log in to %s without a password (its authorized_keys), from now on", accountAt(host)),
			fmt.Sprintf("%s copies onto %s there.", base, p))
	}
	return result{}, false
}

// sshCopyID judges ssh-copy-id (getopts "io:p:F:t:fnsxh?"; -i takes the
// next argument when one follows that is no option and is not the last).
func sshCopyID(args []arg) (result, bool) {
	key, host, keyGiven := "", "", false
	var pos []arg
	end := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		v := a.val
		if end || !a.known || len(v) < 2 || v[0] != '-' {
			pos = append(pos, a)
			continue
		}
		if v == "--" {
			end = true
			continue
		}
	letters:
		for j := 1; j < len(v); j++ {
			switch c := v[j]; c {
			case 'n', 'h', '?':
				return result{}, false // a dry run, or the help: nothing is installed
			case 'i':
				switch {
				case j+1 < len(v):
					key = v[j+1:]
				case i+2 < len(args) && !strings.HasPrefix(args[i+1].val, "-"):
					i++
					key, keyGiven = written(args[i]), true
				}
				break letters
			case 'o', 'p', 'F', 't':
				if j+1 == len(v) {
					i++
				}
				break letters
			}
		}
	}
	if len(pos) > 0 {
		host = hostOf(pos[len(pos)-1])
	}
	what := "your ssh keys"
	if keyGiven && key == "" {
		what = "an ssh key" // -i "$KEY"
	}
	if key != "" {
		if !strings.HasSuffix(key, ".pub") {
			key += ".pub"
		}
		what = "the ssh key " + key
	}
	return keysResult(fmt.Sprintf("Let %s log in to %s without a password from now on", what, accountAt(host)),
		"ssh-copy-id adds it to that account's authorized_keys there, where it stays until someone takes it out.")
}

// keysResult is a key installed on another machine as what only the user
// can allow (see userOnly): it sends something off this machine too. act
// says what it does, how what gives the details.
func keysResult(act, how string) (result, bool) {
	r := result{cat: CatLeave}
	r.others(nil, []userOnly{{cat: CatAccount, ask: act + "? " + how,
		refusal: fmt.Sprintf("Not run: it would %s, a lasting change to who can log in there, which only the user can allow, and no one can be asked here. Do not install or change ssh keys on another machine (ssh-copy-id, authorized_keys): say what needs it.", lowerFirst(act))}})
	return r, true
}

// accountAt names the account a key would log in to: user@host as written,
// or what stands for it when the line does not write it out.
func accountAt(host string) string {
	if host == "" || strings.ContainsAny(host, "$`(){}*") {
		return "an account on another machine"
	}
	return host
}

// written is an argument as the line writes it, its quotes taken off
// (~/.ssh/id_ed25519.pub, not the home folder it stands for); what is not
// plain text in it ($(...), $HOST) is left out.
func written(a arg) string {
	if a.word == nil {
		return a.val
	}
	t, _ := wordText(a.word)
	return t
}

// sshFlagLetters are ssh's options that take no value; every other letter
// takes one (attached, or the next argument).
const sshFlagLetters = "46AaCfGgKkMNnqsTtVvXxYy"

// sshRemote is the host an ssh line logs in to and the command it runs
// there ("" for none: a login), its words joined as ssh joins them.
func sshRemote(args []arg) (host, code string) {
	for i := 0; i < len(args); i++ {
		v := args[i].val
		if !args[i].known || len(v) < 2 || v[0] != '-' {
			return hostOf(args[i]), joinArgs(args[i+1:])
		}
		if v == "--" {
			if i+1 < len(args) {
				return hostOf(args[i+1]), joinArgs(args[i+2:])
			}
			return "", ""
		}
		for j := 1; j < len(v); j++ {
			if strings.IndexByte(sshFlagLetters, v[j]) < 0 {
				if j+1 == len(v) {
					i++
				}
				break
			}
		}
	}
	return "", ""
}

// hostOf is the host an argument names, "" when it is not written out.
func hostOf(a arg) string {
	if !a.known {
		return ""
	}
	return written(a)
}

// joinArgs is args' texts joined by spaces, as ssh sends a command.
func joinArgs(args []arg) string {
	var words []string
	for _, a := range args {
		words = append(words, written(a))
	}
	return strings.Join(words, " ")
}

// keyLookers are programs that do not put a key into a file they are
// given: authorized_keys named to one of them is only looked at (cat,
// grep, ls), or has its rights set (chmod 600).
var keyLookers = set("cat", "grep", "egrep", "fgrep", "rg", "head", "tail", "less", "more", "wc", "ls", "stat", "file",
	"md5sum", "sha1sum", "sha256sum", "sha512sum", "diff", "cmp", "test", "[", "[[", "echo", "printf", "chmod", "chown",
	"chgrp", "mkdir", "restorecon", "true", "ssh-keygen")

// lit is a word's text as written, what is not plain text left out.
func lit(w *syntax.Word) string {
	t, _ := wordText(w)
	return t
}

// keysWritten reports a command, as ssh runs it on another machine, that
// writes an authorized_keys file: a redirection into one, or one named to
// a program other than keyLookers (sudo tee -a, sed -i, cp, a sh -c
// script). A command that cannot be read and names one is taken to write
// it.
func keysWritten(code string) bool {
	if !strings.Contains(code, "authorized_keys") {
		return false
	}
	f, err := parseShell(code)
	if err != nil {
		return true
	}
	found := false
	names := func(w *syntax.Word) bool {
		t, _ := wordText(w)
		return strings.Contains(t, "authorized_keys")
	}
	syntax.Walk(f, func(n syntax.Node) bool {
		if found {
			return false
		}
		switch x := n.(type) {
		case *syntax.Redirect:
			switch x.Op {
			case rdrInOp, hdocOp, dashHdocOp, wordHdocOp, syntax.DplIn:
			default:
				found = x.Word != nil && names(x.Word)
			}
		case *syntax.CallExpr:
			if len(x.Args) == 0 {
				break
			}
			// The program is the first word, or one a wrapper runs after
			// it (sudo -u root cat ...): a looker before the file only
			// looks at it.
			for _, w := range x.Args {
				if keyLookers[programName(baseName(lit(w)))] {
					break
				}
				if names(w) {
					found = true
					break
				}
			}
		}
		return !found
	})
	return found
}

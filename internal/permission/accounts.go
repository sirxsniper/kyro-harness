package permission

import (
	"fmt"
	"regexp"
	"strings"
)

// Changing a user account or its rights: a password set or reset, an
// account made, removed, renamed, turned on or off, or one added to or
// taken from a group (Administrators, sudo, admin). Each is asked in every
// mode, Bypass too, with what it would do, and refused where no one can
// be asked. What only shows an account (net user, net user bob, id,
// passwd -S, Get-LocalUser, dscl . -read) is judged as before.

// accountOnly is a change to a user account as what only the user can
// allow; act says what it does ("Change the account bob's password").
func accountOnly(act string) []userOnly {
	return []userOnly{{cat: CatAccount, ask: act + "?",
		refusal: fmt.Sprintf("Not run: it would %s, which only the user can allow, and no one can be asked here. Do not change a user account or its rights: say what needs it.", lowerFirst(act))}}
}

func accountResult(act string) result { return result{cat: CatAccount, only: accountOnly(act)} }

func lowerFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToLower(s[:1]) + s[1:]
}

// acctName is an account or group name as the question names it: "" when
// the command does not write it out ($user, @params, a group of code).
func acctName(v string) string {
	v = strings.Trim(strings.TrimSpace(v), `"'`)
	if v == "" || strings.HasPrefix(v, "@") || strings.ContainsAny(v, "$()%`*/{}") || strings.Contains(v, "KyroGroup") {
		return ""
	}
	return v
}

func acctNames(vs []string) []string {
	var out []string
	for _, v := range vs {
		if n := acctName(v); n != "" {
			out = append(out, n)
		}
	}
	return out
}

// theAccount, theUser and theGroup name what a change is to.
func theAccount(name string) string {
	if name = acctName(name); name == "" {
		return "a user account"
	}
	return "the account " + name
}

func theUser(name string) string {
	if name = acctName(name); name == "" {
		return "a user account"
	}
	return "the user account " + name
}

func theGroup(names ...string) string {
	ns := acctNames(names)
	switch len(ns) {
	case 0:
		return "a group"
	case 1:
		return "the group " + ns[0]
	}
	return "the groups " + andList(ns)
}

func andList(ns []string) string {
	if len(ns) == 1 {
		return ns[0]
	}
	return strings.Join(ns[:len(ns)-1], ", ") + " and " + ns[len(ns)-1]
}

func theMembers(names []string) string {
	if ns := acctNames(names); len(ns) > 0 {
		return andList(ns)
	}
	return "an account"
}

func actPassword(name string) string { return "Change " + theAccount(name) + "'s password" }
func actCreate(name string) string   { return "Create " + theAccount(name) }
func actDelete(name string) string   { return "Delete " + theAccount(name) }
func actOn(name string) string       { return "Turn on " + theAccount(name) }
func actOff(name string) string      { return "Turn off " + theAccount(name) }
func actRename(name string) string   { return "Rename " + theAccount(name) }
func actUser(name string) string     { return "Change " + theUser(name) }
func actAdd(ms []string, g ...string) string {
	return "Add " + theMembers(ms) + " to " + theGroup(g...)
}
func actRemove(ms []string, g ...string) string {
	return "Remove " + theMembers(ms) + " from " + theGroup(g...)
}

// netAccount judges net (and net1) user, localgroup, group and accounts:
// a password given, /add, /delete, /active or any other change of an
// account, a member added to or taken from a group, a group made or
// removed, and the password rules changed. Showing them (net user, net
// user bob, net localgroup Administrators) is no change.
func netAccount(raws []string) (result, bool) {
	var pos []string
	sw := map[string]string{}
	for _, r := range raws {
		if len(r) > 1 && r[0] == '/' {
			k, v, _ := strings.Cut(strings.ToLower(strings.TrimLeft(r, "/")), ":")
			sw[k] = v
			continue
		}
		pos = append(pos, r)
	}
	if _, help := sw["?"]; help || len(pos) == 0 {
		return result{}, false
	}
	for _, k := range []string{"domain", "y", "yes", "n", "no"} {
		delete(sw, k)
	}
	has := func(ks ...string) bool {
		for _, k := range ks {
			if _, ok := sw[k]; ok {
				return true
			}
		}
		return false
	}
	verb, pos := strings.ToLower(pos[0]), pos[1:]
	switch verb {
	case "user", "users":
		if len(pos) == 0 {
			return result{}, false
		}
		name := pos[0]
		switch {
		case has("add"):
			return accountResult(actCreate(name)), true
		case has("delete", "del"):
			return accountResult(actDelete(name)), true
		case len(pos) >= 2:
			return accountResult(actPassword(name)), true
		case has("active"):
			if v := sw["active"]; v == "no" || v == "n" {
				return accountResult(actOff(name)), true
			}
			return accountResult(actOn(name)), true
		case len(sw) > 0:
			return accountResult(actUser(name)), true
		}
	case "localgroup", "group":
		if len(pos) == 0 || len(sw) == 0 {
			return result{}, false
		}
		g, ms := pos[0], pos[1:]
		switch {
		case has("add") && len(ms) > 0:
			return accountResult(actAdd(ms, g)), true
		case has("delete", "del") && len(ms) > 0:
			return accountResult(actRemove(ms, g)), true
		case has("add"):
			return accountResult("Create " + theGroup(g)), true
		case has("delete", "del"):
			return accountResult("Delete " + theGroup(g)), true
		}
		return accountResult("Change " + theGroup(g)), true
	case "accounts":
		if len(sw) > 0 {
			return accountResult("Change the password rules of every account"), true
		}
	}
	return result{}, false
}

// psAccountCmds are PowerShell's commands that change local and domain
// accounts and groups.
var psAccountCmds = set("set-localuser", "enable-localuser", "disable-localuser", "new-localuser", "remove-localuser",
	"rename-localuser", "add-localgroupmember", "remove-localgroupmember", "new-localgroup", "remove-localgroup",
	"rename-localgroup", "set-localgroup", "set-adaccountpassword", "set-aduser", "enable-adaccount", "disable-adaccount",
	"unlock-adaccount", "new-aduser", "remove-aduser", "add-adgroupmember", "remove-adgroupmember",
	"add-adprincipalgroupmembership", "remove-adprincipalgroupmembership", "set-adaccountcontrol",
	"set-adaccountexpiration", "clear-adaccountexpiration", "new-adgroup", "remove-adgroup", "set-adgroup")

// psAccountParams are the parameters of those commands that take a value.
var psAccountParams = []string{"name", "sid", "inputobject", "identity", "group", "member", "members", "memberof",
	"password", "newpassword", "oldpassword", "accountpassword", "newname", "description", "fullname", "accountexpires",
	"passwordneverexpires", "usermaychangepassword", "enabled", "server", "credential", "partition", "authtype",
	"samaccountname", "userprincipalname", "path", "givenname", "surname", "displayname", "groupscope", "groupcategory",
	"datetime", "timespan", "replace", "add", "remove", "clear", "instance", "otherattributes", "changepasswordatlogon",
	"cannotchangepassword", "passwordnotrequired", "accountnotdelegated", "doesnotrequirepreauth", "homedirectory",
	"homedrive", "scriptpath", "profilepath", "emailaddress", "title", "department", "company", "manager", "office"}

// psAccount judges one of psAccountCmds: what it changes, and of which
// account or group. -WhatIf changes nothing.
func psAccount(base string, raws []string) result {
	pos, named, switches := psArgs(raws, psAccountParams...)
	if hasSwitch(switches, "whatif") {
		return result{cat: CatSystem}
	}
	one := func(keys ...string) (string, bool) {
		for _, k := range keys {
			if v := named[k]; len(v) > 0 {
				return v[0], true
			}
		}
		return "", false
	}
	// who is the account or group the command names, and rest the
	// positional words after it.
	who := func(keys ...string) (string, []string) {
		if v, ok := one(keys...); ok {
			return v, pos
		}
		if len(pos) > 0 {
			return pos[0], pos[1:]
		}
		return "", nil
	}
	user, _ := who("name", "sid", "inputobject", "identity")
	switch base {
	case "set-localuser":
		if _, ok := one("password"); ok {
			return accountResult(actPassword(user))
		}
		return accountResult(actUser(user))
	case "enable-localuser", "enable-adaccount", "unlock-adaccount":
		return accountResult(actOn(user))
	case "disable-localuser", "disable-adaccount":
		return accountResult(actOff(user))
	case "new-localuser", "new-aduser":
		return accountResult(actCreate(user))
	case "remove-localuser", "remove-aduser":
		return accountResult(actDelete(user))
	case "rename-localuser":
		return accountResult(actRename(user))
	case "set-adaccountpassword":
		return accountResult(actPassword(user))
	case "add-localgroupmember", "remove-localgroupmember", "add-adgroupmember", "remove-adgroupmember":
		g, rest := who("group", "name", "sid", "inputobject", "identity")
		ms := psItems(append(append(append([]string(nil), named["member"]...), named["members"]...), rest...))
		if strings.HasPrefix(base, "add-") {
			return accountResult(actAdd(ms, g))
		}
		return accountResult(actRemove(ms, g))
	case "add-adprincipalgroupmembership", "remove-adprincipalgroupmembership":
		u, rest := who("identity")
		gs := psItems(append(append([]string(nil), named["memberof"]...), rest...))
		if strings.HasPrefix(base, "add-") {
			return accountResult(actAdd([]string{u}, gs...))
		}
		return accountResult(actRemove([]string{u}, gs...))
	case "new-localgroup", "new-adgroup":
		return accountResult("Create " + theGroup(user))
	case "remove-localgroup", "remove-adgroup":
		return accountResult("Delete " + theGroup(user))
	case "rename-localgroup":
		return accountResult("Rename " + theGroup(user))
	case "set-localgroup", "set-adgroup":
		return accountResult("Change " + theGroup(user))
	}
	return accountResult(actUser(user))
}

// wmicAccount judges wmic useraccount: set, call (rename, ...), create and
// delete change an account; get and list only show.
func wmicAccount(raws []string) (string, bool) {
	alias := false
	for i, r := range raws {
		l := strings.ToLower(r)
		switch {
		case l == "useraccount" || strings.Contains(l, "win32_useraccount"):
			alias = true
		case !alias:
		case l == "delete":
			return actDelete(wmicName(raws)), true
		case l == "create":
			return actCreate(wmicName(raws)), true
		case l == "rename" || l == "call" && i+1 < len(raws) && strings.EqualFold(raws[i+1], "rename"):
			return actRename(wmicName(raws)), true
		case l == "set" || l == "call":
			rest := strings.ToLower(strings.Join(raws[i+1:], " "))
			switch {
			case strings.Contains(rest, "disabled=true") || strings.Contains(rest, "disabled='true'"):
				return actOff(wmicName(raws)), true
			case strings.Contains(rest, "disabled=false") || strings.Contains(rest, "disabled='false'"):
				return actOn(wmicName(raws)), true
			}
			return actUser(wmicName(raws)), true
		}
	}
	return "", false
}

func wmicName(raws []string) string {
	if m := reWmicName.FindStringSubmatch(strings.Join(raws, " ")); m != nil {
		return m[1]
	}
	return ""
}

var reCN = regexp.MustCompile(`(?i)^\s*cn=([^,]+)`)

// dnName is the name a directory name (CN=bob,OU=...) starts with.
func dnName(dn string) string {
	if m := reCN.FindStringSubmatch(dn); m != nil {
		return m[1]
	}
	return dn
}

// account judges the programs that change accounts elsewhere than
// PowerShell and net: Linux's and BSD's (passwd, usermod, useradd...),
// macOS's (dscl, sysadminctl, pwpolicy, dseditgroup) and Windows' directory
// tools (dsmod, dsadd). ok is false when it only shows an account, or is
// none of them: it is judged as before.
func (cl *classifier) account(base string, args []arg) (result, bool) {
	known := func(as []arg) []string {
		var out []string
		for _, a := range as {
			if a.known {
				out = append(out, a.val)
			} else {
				out = append(out, "$?")
			}
		}
		return out
	}
	help := func(opts []opt) bool { return optHas(opts, "-h", "--help", "-?", "--version", "-V") }
	last := func(pos []arg) string {
		if len(pos) == 0 {
			return ""
		}
		if a := pos[len(pos)-1]; a.known {
			return a.val
		}
		return "$?"
	}
	r := func(act string) (result, bool) { return accountResult(act), true }
	switch base {
	case "ssh-copy-id", "ssh", "scp", "rsync":
		return sshKeys(base, args) // an ssh key installed on another machine
	case "passwd":
		pos, opts := positionals(args, "inwxrRP", "--inactive", "--mindays", "--warndays", "--maxdays", "--repository", "--root", "--prefix")
		if help(opts) || optHas(opts, "-S", "--status") {
			return result{}, false
		}
		name := last(pos)
		switch {
		case optHas(opts, "-l", "--lock"):
			return r(actOff(name))
		case optHas(opts, "-u", "--unlock"):
			return r(actOn(name))
		case len(pos) == 0:
			return r("Change your own account's password")
		}
		return r(actPassword(name))
	case "chpasswd", "chgpasswd":
		if _, opts := positionals(args, "cRPs", "--crypt-method", "--root", "--prefix", "--sha-rounds"); help(opts) {
			return result{}, false
		}
		if base == "chgpasswd" {
			return r("Change the passwords of groups")
		}
		return r("Change the passwords of user accounts")
	case "newusers":
		return r("Create user accounts")
	case "useradd", "adduser":
		pos, opts := positionals(args, "bcdefgGkKpRPsuZh", "--base-dir", "--comment", "--home-dir", "--expiredate", "--inactive",
			"--gid", "--groups", "--skel", "--key", "--password", "--root", "--prefix", "--shell", "--uid", "--selinux-user",
			"--home", "--gecos", "--ingroup", "--conf", "--firstuid", "--lastuid", "--firstgid", "--lastgid", "--extrausers")
		if base == "useradd" && help(opts) || base == "adduser" && optHas(opts, "--help", "--version") {
			return result{}, false
		}
		ps := known(pos)
		switch {
		case base == "useradd" && optHas(opts, "-D", "--defaults") && len(ps) == 0:
			if len(opts) > 1 {
				return r("Change the defaults for new accounts")
			}
			return result{}, false
		case base == "adduser" && len(ps) == 2:
			return r(actAdd(ps[:1], ps[1]))
		}
		return r(actCreate(last(pos)))
	case "userdel", "deluser":
		pos, opts := positionals(args, "RP", "--root", "--prefix", "--conf", "--backup-to")
		if help(opts) {
			return result{}, false
		}
		if ps := known(pos); base == "deluser" && len(ps) == 2 {
			return r(actRemove(ps[:1], ps[1]))
		}
		return r(actDelete(last(pos)))
	case "groupadd", "addgroup":
		pos, opts := positionals(args, "gKpRPU", "--gid", "--key", "--password", "--root", "--prefix", "--users", "--conf")
		if help(opts) {
			return result{}, false
		}
		if ps := known(pos); base == "addgroup" && len(ps) == 2 {
			return r(actAdd(ps[:1], ps[1]))
		}
		return r("Create " + theGroup(last(pos)))
	case "groupdel", "delgroup":
		pos, opts := positionals(args, "RP", "--root", "--prefix", "--conf")
		if help(opts) {
			return result{}, false
		}
		if ps := known(pos); base == "delgroup" && len(ps) == 2 {
			return r(actRemove(ps[:1], ps[1]))
		}
		return r("Delete " + theGroup(last(pos)))
	case "groupmod":
		pos, opts := positionals(args, "gnpRPU", "--gid", "--new-name", "--password", "--root", "--prefix", "--users")
		if help(opts) {
			return result{}, false
		}
		if us := optVals(opts, "-U", "--users"); len(us) > 0 && optHas(opts, "-a", "--append") {
			return r(actAdd(known(us), last(pos)))
		}
		return r("Change " + theGroup(last(pos)))
	case "usermod":
		pos, opts := positionals(args, "cdefgGlpRPsuvVwWZ", "--comment", "--home", "--expiredate", "--inactive", "--gid",
			"--groups", "--login", "--password", "--root", "--prefix", "--shell", "--uid", "--add-subuids", "--del-subuids",
			"--add-subgids", "--del-subgids", "--selinux-user")
		if help(opts) {
			return result{}, false
		}
		name := last(pos)
		gs := known(optVals(opts, "-G", "--groups"))
		switch {
		case len(gs) > 0 && optHas(opts, "-a", "--append"):
			return r(actAdd([]string{name}, strings.Split(strings.Join(gs, ","), ",")...))
		case len(gs) > 0 && optHas(opts, "-r", "--remove"):
			return r(actRemove([]string{name}, strings.Split(strings.Join(gs, ","), ",")...))
		case optHas(opts, "-L", "--lock"):
			return r(actOff(name))
		case optHas(opts, "-U", "--unlock"):
			return r(actOn(name))
		case optHas(opts, "-p", "--password"):
			return r(actPassword(name))
		case optHas(opts, "-l", "--login"):
			return r(actRename(name))
		}
		return r(actUser(name))
	case "gpasswd":
		pos, opts := positionals(args, "adMAQ", "--add", "--delete", "--members", "--administrators", "--root")
		if help(opts) {
			return result{}, false
		}
		g := last(pos)
		switch {
		case optHas(opts, "-a", "--add"):
			return r(actAdd(known(optVals(opts, "-a", "--add")), g))
		case optHas(opts, "-d", "--delete"):
			return r(actRemove(known(optVals(opts, "-d", "--delete")), g))
		case optHas(opts, "-M", "--members"):
			return r("Change who is in " + theGroup(g))
		case optHas(opts, "-A", "--administrators"):
			return r("Change who runs " + theGroup(g))
		}
		return r("Change " + theGroup(g) + "'s password")
	case "chage":
		pos, opts := positionals(args, "dEImMWRP", "--lastday", "--expiredate", "--inactive", "--mindays", "--maxdays",
			"--warndays", "--root", "--prefix")
		if help(opts) || optHas(opts, "-l", "--list") {
			return result{}, false
		}
		return r(actUser(last(pos)))
	case "smbpasswd":
		// Samba's accounts: -a adds one, -x removes it, -e and -d turn it
		// on and off.
		pos, opts := positionals(args, "rRUcDw")
		name := last(pos)
		switch {
		case optHas(opts, "-a"):
			return r(actCreate(name))
		case optHas(opts, "-x"):
			return r(actDelete(name))
		case optHas(opts, "-e"):
			return r(actOn(name))
		case optHas(opts, "-d"):
			return r(actOff(name))
		}
	case "homectl":
		// systemd's home areas: create, remove and passwd change an account.
		pos, _ := positionals(args, "")
		for i, a := range pos {
			if !a.known {
				continue
			}
			name := ""
			if i+1 < len(pos) {
				name = last(pos[i+1 : i+2])
			}
			switch a.val {
			case "create":
				return r(actCreate(name))
			case "remove":
				return r(actDelete(name))
			case "passwd":
				return r(actPassword(name))
			}
		}
	case "dscl":
		return dsclAccount(known(args))
	case "sysadminctl":
		return sysadminctl(known(args))
	case "pwpolicy":
		return pwpolicy(known(args))
	case "dseditgroup":
		pos, opts := positionals(args, "omnuPadtTrckigSsfL")
		op := strings.ToLower(strings.Join(known(optVals(opts, "-o")), ""))
		g := last(pos)
		switch op {
		case "edit":
			switch {
			case optHas(opts, "-a"):
				return r(actAdd(known(optVals(opts, "-a")), g))
			case optHas(opts, "-d"):
				return r(actRemove(known(optVals(opts, "-d")), g))
			}
			return r("Change " + theGroup(g))
		case "create":
			return r("Create " + theGroup(g))
		case "delete":
			return r("Delete " + theGroup(g))
		}
	case "dsmod", "dsadd":
		vs := known(args)
		if len(vs) < 2 {
			return result{}, false
		}
		kind, name := strings.ToLower(vs[0]), dnName(vs[1])
		opt := map[string]string{}
		for i := 2; i < len(vs); i++ {
			if k := strings.ToLower(vs[i]); strings.HasPrefix(k, "-") {
				v := ""
				if i+1 < len(vs) && !strings.HasPrefix(vs[i+1], "-") {
					v = vs[i+1]
				}
				opt[k] = v
			}
		}
		switch {
		case kind == "user" && base == "dsadd":
			return r(actCreate(name))
		case kind == "group" && base == "dsadd":
			return r("Create " + theGroup(name))
		case kind == "user":
			if v, ok := opt["-disabled"]; ok {
				if strings.EqualFold(v, "no") {
					return r(actOn(name))
				}
				return r(actOff(name))
			}
			if _, ok := opt["-pwd"]; ok {
				return r(actPassword(name))
			}
			return r(actUser(name))
		case kind == "group":
			if v, ok := opt["-addmbr"]; ok {
				return r(actAdd([]string{dnName(v)}, name))
			}
			if v, ok := opt["-rmmbr"]; ok {
				return r(actRemove([]string{dnName(v)}, name))
			}
			return r("Change " + theGroup(name))
		}
	}
	return result{}, false
}

// dscl's commands that change a record: on a user or a group, each changes
// an account.
var dsclWrites = set("-create", "-createpl", "-createpli", "-append", "-merge", "-delete", "-deletepl", "-deletepli",
	"-change", "-changei", "-passwd", "-mcxset", "-mcxdelete", "-mcxedit", "-mcximport")

// dsclAccount judges dscl: its command after the data source, with or
// without its dash (dscl . passwd, dscl . -passwd).
func dsclAccount(vs []string) (result, bool) {
	i := 0
	for i < len(vs) && strings.HasPrefix(vs[i], "-") {
		switch vs[i] {
		case "-u", "-P", "-f":
			i++
		}
		i++
	}
	if i+1 < len(vs) && !strings.HasPrefix(vs[i+1], "-") && dsclWrites["-"+strings.ToLower(vs[i+1])] {
		vs = append(append(append([]string(nil), vs[:i+1]...), "-"+vs[i+1]), vs[i+2:]...)
	}
	for i, v := range vs {
		verb := strings.ToLower(v)
		if !dsclWrites[verb] {
			continue
		}
		if i+1 >= len(vs) {
			return result{}, false
		}
		p, rest := vs[i+1], vs[i+2:]
		lp := strings.ToLower(p)
		user, group := "", ""
		switch {
		case strings.HasPrefix(lp, "/users/"):
			user = strings.Split(p[len("/users/"):], "/")[0]
		case strings.HasPrefix(lp, "/groups/"):
			group = strings.Split(p[len("/groups/"):], "/")[0]
		case verb != "-passwd":
			return result{}, false
		}
		member := len(rest) > 0 && (strings.EqualFold(rest[0], "GroupMembership") || strings.EqualFold(rest[0], "GroupMembers"))
		switch {
		case verb == "-passwd":
			if user == "" {
				user = p
			}
			return accountResult(actPassword(user)), true
		case group != "" && member && (verb == "-append" || verb == "-merge" || verb == "-create"):
			return accountResult(actAdd(rest[1:], group)), true
		case group != "" && member && verb == "-delete":
			return accountResult(actRemove(rest[1:], group)), true
		case group != "" && len(rest) == 0 && verb == "-create":
			return accountResult("Create " + theGroup(group)), true
		case group != "" && len(rest) == 0 && verb == "-delete":
			return accountResult("Delete " + theGroup(group)), true
		case group != "":
			return accountResult("Change " + theGroup(group)), true
		case len(rest) == 0 && verb == "-create":
			return accountResult(actCreate(user)), true
		case len(rest) == 0 && verb == "-delete":
			return accountResult(actDelete(user)), true
		}
		return accountResult(actUser(user)), true
	}
	return result{}, false
}

func sysadminctl(vs []string) (result, bool) {
	next := func(i int) string {
		if i+1 < len(vs) {
			return vs[i+1]
		}
		return ""
	}
	admin := false
	for _, v := range vs {
		admin = admin || strings.EqualFold(v, "-admin")
	}
	for i, v := range vs {
		switch strings.ToLower(v) {
		case "-adduser":
			if admin {
				return accountResult(actCreate(next(i)) + ", an administrator"), true
			}
			return accountResult(actCreate(next(i))), true
		case "-deleteuser":
			return accountResult(actDelete(next(i))), true
		case "-resetpasswordfor":
			return accountResult(actPassword(next(i))), true
		case "-securetokenon", "-securetokenoff":
			return accountResult(actUser(next(i))), true
		case "-guestaccount":
			switch strings.ToLower(next(i)) {
			case "on":
				return accountResult(actOn("Guest")), true
			case "off":
				return accountResult(actOff("Guest")), true
			}
		case "-autologin":
			switch strings.ToLower(next(i)) {
			case "set", "off":
				return accountResult("Change which account signs in by itself"), true
			}
		}
	}
	return result{}, false
}

func pwpolicy(vs []string) (result, bool) {
	name := ""
	for i, v := range vs {
		if strings.EqualFold(v, "-u") && i+1 < len(vs) {
			name = vs[i+1]
		}
	}
	for _, v := range vs {
		if !strings.HasPrefix(v, "-") {
			continue
		}
		switch l := strings.ToLower(strings.TrimLeft(v, "-")); {
		case l == "disableuser":
			return accountResult(actOff(name)), true
		case l == "enableuser":
			return accountResult(actOn(name)), true
		case strings.HasPrefix(l, "set") || strings.HasPrefix(l, "clear"):
			if acctName(name) == "" {
				return accountResult("Change the password rules of every account"), true
			}
			return accountResult("Change the password rules of " + theAccount(name)), true
		}
	}
	return result{}, false
}

// Changes to accounts made in code: through ADSI, an object of the WinNT://
// or LDAP:// provider ([ADSI], GetObject, DirectoryEntry), and through
// Windows' own NetUser and NetLocalGroup functions. Only a call that
// changes an account counts: a password set (SetPassword), an account or
// a group made or removed (Create, Delete), an account added to or taken
// from a group (Add, Remove of its path, by the group's object bound to
// ADSI, not a list's or a dictionary's Add) and changes saved (SetInfo,
// CommitChanges). What only reads the provider (a search, a group's
// members) changes nothing, nor does a provider named without them. In a
// program's code the provider must be bound with GetObject, and each call
// must be one that runs, not words of a string or a comment.
var (
	reADSIProvider = regexp.MustCompile(`(?i)\b(?:winnt|ldap)://`)
	reADSIBind     = regexp.MustCompile(`(?i)\b(?:getobject|adsgetobject|adsopenobject)\s*\(\s*[ru]?["'](?:winnt|ldap)://`)
	reADSIPass     = regexp.MustCompile(`(?i)\.\s*(?:setpassword|changepassword)\b`)
	reADSIInvoke   = regexp.MustCompile(`(?i)\.\s*invoke\s*\(\s*\\?["'](setpassword|changepassword|add|remove)\\?["']\s*(?:,\s*\\?["']((?:winnt|ldap)://[^"'\\]*))?`)
	reADSISave     = regexp.MustCompile(`(?i)\.\s*(?:setinfo|commitchanges)\b`)
	reADSICreate   = regexp.MustCompile(`(?i)\.\s*(create|delete)\s*\(\s*\\?["'](user|group)\\?["']\s*,\s*\\?["']([^"'\\]+)`)
	reADSIMember   = regexp.MustCompile(`(?i)\.\s*(add|remove)\s*\(?\s*\\?["']((?:winnt|ldap)://[^"'\\]*)`)
	reADSIObject   = regexp.MustCompile(`(?i)\[\s*adsi\s*\]|\bdirectoryentry\b|\b(?:getobject|adsgetobject|adsopenobject)\s*\(`)
	reWinNTUser    = regexp.MustCompile(`(?i)winnt://[^"'\s]*?/([^,"'\s/\\]+)\s*,\s*user`)
	reWinNTGroup   = regexp.MustCompile(`(?i)winnt://[^"'\s]*?/([^,"'\s/\\]+)\s*,\s*group`)
	reNetAPI       = regexp.MustCompile(`(?i)\bnet(?:user(?:add|del|setinfo|changepassword)|localgroup(?:add|del|setinfo|addmembers|delmembers|setmembers)|groupadduser|groupdeluser)\s*\(`)
)

// adsName is the account an ADSI path names: bob in WinNT://./bob,user and
// in LDAP://CN=bob,OU=Staff; "" for none.
func adsName(p string) string {
	_, rest, _ := strings.Cut(p, "://")
	if strings.HasPrefix(strings.ToLower(p), "winnt") {
		name, _, _ := strings.Cut(rest[strings.LastIndexByte(rest, '/')+1:], ",")
		return name
	}
	if i := strings.IndexByte(rest, '/'); i >= 0 && !strings.Contains(rest[:i], "=") {
		rest = rest[i+1:] // a server before the name
	}
	if m := reCN.FindStringSubmatch(rest); m != nil {
		return m[1]
	}
	return ""
}

// adsiMember is the first Add or Remove of an ADSI path, as find gives it,
// that a group's object makes: one bound to ADSI (see adsiBound). A list's
// or a dictionary's Add of a path (an ArrayList, a List, VBScript's
// Dictionary) changes no group. nil for none.
func (t codeText) adsiMember() []int {
	for _, m := range reADSIMember.FindAllStringSubmatchIndex(t.raw, -1) {
		if t.atCode(m[0]) && t.adsiBound(m[0]) {
			return m
		}
	}
	return nil
}

// adsiBound reports that the object whose method is called at dot (the .
// before its name) is bound to ADSI ([ADSI], a DirectoryEntry, GetObject,
// ADsGetObject or ADsOpenObject): written in the parentheses before it,
// or given to the variable it is ($g = [ADSI]'WinNT://...', Set g =
// GetObject(...)).
func (t codeText) adsiBound(dot int) bool {
	code := t.code
	end := dot
	for end > 0 && (code[end-1] == ' ' || code[end-1] == '\t') {
		end--
	}
	start := strings.LastIndexByte(code[:end], '\n') + 1
	if end > start && code[end-1] == ')' {
		// The object in parentheses, and the call whose result it is
		// (GetObject(...)); a PowerShell statement starts after its (.
		i, depth := end-1, 0
		for ; i >= start; i-- {
			if code[i] == ')' {
				depth++
			} else if code[i] == '(' {
				if depth--; depth == 0 {
					break
				}
			}
		}
		i = max(i, start)
		for i > start && (isWordByte(code[i-1]) || code[i-1] == '.') {
			i--
		}
		return reADSIObject.MatchString(code[i:end])
	}
	i := end
	for i > start && isWordByte(code[i-1]) {
		i--
	}
	if i == end {
		return false
	}
	given := regexp.MustCompile(`(?im)(?:^|\W)` + regexp.QuoteMeta(code[i:end]) + `[ \t]*=([^=\n][^\n]*)`)
	for _, a := range given.FindAllStringSubmatchIndex(code, -1) {
		if reADSIObject.MatchString(code[a[2]:a[3]]) {
			return true
		}
	}
	return false
}

// codeAccount reports code that changes a user account, and what it does.
func codeAccount(t codeText) (string, bool) {
	if reNetAPI.MatchString(t.code) {
		return actUser(""), true
	}
	if t.strict && t.find(reADSIBind) == nil || !t.strict && !reADSIProvider.MatchString(t.raw) {
		return "", false
	}
	user, group := "", ""
	if m := reWinNTUser.FindStringSubmatch(t.raw); m != nil {
		user = m[1]
	}
	if m := reWinNTGroup.FindStringSubmatch(t.raw); m != nil {
		group = m[1]
	}
	if m := t.find(reADSICreate); m != nil {
		name, kind := t.sub(m, 3), strings.ToLower(t.sub(m, 2))
		switch {
		case kind == "group" && strings.EqualFold(t.sub(m, 1), "create"):
			return "Create " + theGroup(name), true
		case kind == "group":
			return "Delete " + theGroup(name), true
		case strings.EqualFold(t.sub(m, 1), "create"):
			return actCreate(name), true
		}
		return actDelete(name), true
	}
	inv := t.find(reADSIInvoke)
	verb := strings.ToLower(t.sub(inv, 1))
	if reADSIPass.MatchString(t.code) || verb == "setpassword" || verb == "changepassword" {
		return actPassword(user), true
	}
	if m := t.adsiMember(); m != nil || inv != nil && t.sub(inv, 2) != "" {
		if m == nil {
			m = inv
		}
		ms := []string{adsName(t.sub(m, 2))}
		if strings.EqualFold(t.sub(m, 1), "add") {
			return actAdd(ms, group), true
		}
		return actRemove(ms, group), true
	}
	if reADSISave.MatchString(t.code) {
		if user == "" && group != "" {
			return "Change " + theGroup(group), true
		}
		return actUser(user), true
	}
	return "", false
}

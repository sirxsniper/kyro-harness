package permission

import (
	"os"
	"path"
	"regexp"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// opt is one parsed command-line option.
type opt struct {
	name string // "-o" or "--output"
	val  arg
	has  bool
}

// scanArgs splits arguments into positionals and options. valShort lists
// short options that take a value (attached or as the next argument);
// valLong lists long options that take the next argument when not written
// with "=". With stop set, scanning ends at the first positional and the
// remaining arguments are returned as rest.
func scanArgs(args []arg, valShort string, valLong []string, stop bool) (pos []arg, opts []opt, rest []arg) {
	end := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if end || !a.known || a.val == "-" || !strings.HasPrefix(a.val, "-") {
			if stop {
				return pos, opts, args[i:]
			}
			pos = append(pos, a)
			continue
		}
		if a.val == "--" {
			if stop {
				return pos, opts, args[i+1:]
			}
			end = true
			continue
		}
		if strings.HasPrefix(a.val, "--") {
			name, v, eq := strings.Cut(a.val, "=")
			o := opt{name: name}
			if eq {
				o.val, o.has = arg{val: v, known: true, word: a.word}, true
			} else if contains(valLong, name) && i+1 < len(args) {
				i++
				o.val, o.has = args[i], true
			}
			opts = append(opts, o)
			continue
		}
		c := a.val[1:]
		for j := 0; j < len(c); j++ {
			o := opt{name: "-" + c[j:j+1]}
			if strings.IndexByte(valShort, c[j]) >= 0 {
				if j+1 < len(c) {
					o.val, o.has = arg{val: c[j+1:], known: true, word: a.word}, true
				} else if i+1 < len(args) {
					i++
					o.val, o.has = args[i], true
				}
				opts = append(opts, o)
				break
			}
			opts = append(opts, o)
		}
	}
	return pos, opts, nil
}

func positionals(args []arg, valShort string, valLong ...string) ([]arg, []opt) {
	pos, opts, _ := scanArgs(args, valShort, valLong, false)
	return pos, opts
}

func leading(args []arg, valShort string, valLong ...string) ([]opt, []arg) {
	_, opts, rest := scanArgs(args, valShort, valLong, true)
	return opts, rest
}

func optHas(opts []opt, names ...string) bool {
	for _, o := range opts {
		if contains(names, o.name) {
			return true
		}
	}
	return false
}

func optVals(opts []opt, names ...string) []arg {
	var out []arg
	for _, o := range opts {
		if o.has && contains(names, o.name) {
			out = append(out, o.val)
		}
	}
	return out
}

func vals(args []arg) []string {
	out := make([]string, 0, len(args))
	for _, a := range args {
		if a.known {
			out = append(out, a.val)
		}
	}
	return out
}

func allKnown(args []arg) bool {
	for _, a := range args {
		if !a.known {
			return false
		}
	}
	return true
}

func first(args []arg) string {
	if len(args) == 0 || !args[0].known {
		return ""
	}
	return args[0].val
}

func anyArg(args []arg, want ...string) bool {
	for _, a := range args {
		if a.known && contains(want, a.val) {
			return true
		}
	}
	return false
}

func isAssign(v string) bool {
	name, _, ok := strings.Cut(v, "=")
	if !ok || name == "" {
		return false
	}
	for i, r := range name {
		if !(r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || i > 0 && r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}

func skipAssigns(args []arg) []arg {
	for len(args) > 0 && args[0].known && isAssign(args[0].val) {
		args = args[1:]
	}
	return args
}

// Commands that may name a secret file without showing its contents.
var nonReading = set(
	"ls", "stat", "file", "rm", "rmdir", "unlink", "shred", "srm", "mv", "chmod", "chown", "chgrp",
	"touch", "test", "[", "[[", "du", "wc", "ln", "mkdir", "echo", "printf", "find", "basename",
	"dirname", "realpath", "readlink", "ssh", "ssh-add", "ssh-keygen", "ssh-copy-id", "which",
	"type", "cd", "pushd", "truncate", "tree", "eza", "exa", "lsd", "trash", "open", "code", "tee",
	"git", "xattr", "lsattr", "getfacl", "md5sum", "sha1sum", "sha256sum", "sha512sum", "shasum",
	"b2sum", "cksum", "kill", "mkfs", "dd",
)

// Utilities that only read (allowed in Ask mode when nothing else is
// wrong with them).
var roUtils = set(
	"ls", "pwd", "cat", "head", "tail", "wc", "less", "more", "grep", "egrep", "fgrep", "rg",
	"which", "echo", "printf", "date", "uname", "tree", "du", "df", "stat", "file", "cd", "pushd",
	"popd", "true", "false", "test", "[", "whoami", "id", "basename", "dirname", "realpath",
	"readlink", "type", "whereis", "hostname", "sort", "uniq", "cut", "tr", "diff", "cmp", "nl",
	"tac", "column", "md5sum", "sha1sum", "sha256sum", "sha512sum", "shasum",
)

func roUtilOK(base string, args []arg) bool {
	switch base {
	case "rg":
		_, opts := positionals(args, "")
		return !optHas(opts, "--pre")
	case "tree":
		_, opts := positionals(args, "oLIP")
		return !optHas(opts, "-o")
	case "date":
		_, opts := positionals(args, "drf")
		return !optHas(opts, "-s", "--set")
	case "sort":
		_, opts := positionals(args, "ostTkS", "--output")
		return !optHas(opts, "-o", "--output")
	case "uniq":
		pos, _ := positionals(args, "fsw")
		return len(pos) <= 1
	case "hostname":
		pos, opts := positionals(args, "F")
		return len(pos) == 0 && !optHas(opts, "-F", "--file")
	case "less", "more":
		for _, v := range vals(args) {
			if strings.HasPrefix(v, "+") {
				return false
			}
		}
	}
	return true
}

var shellNames = set("sh", "bash", "zsh", "dash", "ksh", "mksh", "ash", "fish", "csh", "tcsh", "yash", "posh")

var taskRunners = set(
	"make", "gmake", "just", "task", "rake", "gradle", "gradlew", "mvn", "mvnw", "invoke", "inv",
	"fab", "mage", "nx", "turbo", "ant", "bazel", "bazelisk", "earthly", "lerna", "rush", "composer",
	"deno", "melos", "sbt",
)

var leaveAny = set(
	"ssh", "sftp", "ftp", "lftp", "mosh", "telnet", "nc", "ncat", "netcat", "socat", "ssh-copy-id",
	"rsh", "rcp", "tftp", "mail", "mailx", "sendmail", "mutt", "msmtp", "swaks", "aws", "gcloud",
	"gsutil", "bq", "az", "doctl", "flyctl", "fly", "heroku", "vercel", "netlify", "wrangler",
	"firebase", "railway", "pulumi", "ansible", "ansible-playbook", "eb", "sam", "cdk", "serverless",
	"sls", "s3cmd", "rclone", "hcloud", "oci", "ibmcloud", "surge", "dokku", "kamal",
)

var systemAny = set(
	"su", "doas", "pkexec", "run0", "useradd", "userdel", "usermod", "groupadd", "groupdel",
	"groupmod", "passwd", "chpasswd", "visudo", "adduser", "deluser", "addgroup", "delgroup",
	"modprobe", "insmod", "rmmod", "iptables", "ip6tables", "nft", "ufw", "firewall-cmd",
	"update-alternatives", "ldconfig", "setenforce", "hostnamectl", "timedatectl", "localectl",
	"scutil", "csrutil", "spctl", "nvram", "pmset", "systemsetup", "networksetup", "dscl",
	"dseditgroup", "chsh", "chroot", "nsenter", "update-grub", "grub-install", "efibootmgr",
	"kextload", "kextunload", "tccutil", "fdisk", "sfdisk", "gdisk", "sgdisk", "cfdisk", "parted",
	"mkswap", "swapon", "swapoff", "mount", "umount", "losetup", "cryptsetup", "lvremove",
	"vgremove", "pvremove", "lvcreate", "zpool", "zfs", "sudoedit", "renice", "xbps-install",
	"xbps-remove", "emerge", "cpan", "cpanm", "update-rc.d", "chkconfig", "rc-update", "sysrc",
	"apt-key", "add-apt-repository", "dkms", "mokutil", "auditctl", "semanage", "setsebool",
)

var interpreters = map[string]struct {
	code      []string // flags followed by inline code
	codeShort string   // short letters that mean inline code inside a cluster
	module    string
	valued    []string
}{
	"python":    {code: []string{"-c"}, codeShort: "c", module: "-m", valued: []string{"-W", "-X", "-Q"}},
	"perl":      {codeShort: "eE"},
	"ruby":      {codeShort: "e", valued: []string{"-r", "-C"}},
	"node":      {code: []string{"-e", "--eval", "-p", "--print"}, valued: []string{"-r", "--require", "--import", "--loader", "--experimental-loader", "-C", "--conditions"}},
	"php":       {code: []string{"-r"}, valued: []string{"-c", "-d", "-z"}},
	"lua":       {code: []string{"-e"}, valued: []string{"-l"}},
	"osascript": {code: []string{"-e"}, valued: []string{"-l", "-s"}},
	"rscript":   {code: []string{"-e"}},
	"pwsh":      {code: []string{"-c", "-command", "-Command", "-C"}, valued: []string{"-File", "-f", "-WorkingDirectory", "-wd"}},
	"tclsh":     {},
}

func interpreterName(base string) (string, bool) {
	switch {
	case strings.HasPrefix(base, "python") && !strings.Contains(base, "-"):
		return "python", true
	case base == "nodejs":
		return "node", true
	case base == "powershell":
		return "pwsh", true
	case strings.HasPrefix(base, "perl") && (len(base) == 4 || base[4] == '5'):
		return "perl", true
	case strings.HasPrefix(base, "ruby") && !strings.Contains(base, "-"):
		return "ruby", true
	case strings.HasPrefix(base, "php") && !strings.Contains(base, "-"):
		return "php", true
	case strings.HasPrefix(base, "lua"):
		return "lua", true
	}
	if _, ok := interpreters[base]; ok {
		return base, true
	}
	return "", false
}

var (
	sqlDestructive = regexp.MustCompile(`(?i)\b(drop|truncate)\b|\bdelete\s+from\b`)
	sqlShellEscape = regexp.MustCompile(`\\!|(?m)^\s*\.(shell|system)\b|(?i)\bsystem\s`)
	mongoDestroy   = regexp.MustCompile(`(?i)dropdatabase|\.drop\(|deletemany|\.remove\(`)
)

// command judges one expanded command line (argv) in its context.
func (cl *classifier) command(av []arg, cx *cmdCtx) result {
	if len(av) == 0 {
		return result{cat: CatShell, ro: true}
	}
	a0 := av[0]
	if !a0.known || a0.val == "" {
		return result{cat: CatUnclear, eff: a0.word, argv: av}
	}
	name := a0.val
	if hasGlob(name) && name != "[" && name != "[[" {
		return result{cat: CatUnclear, eff: a0.word, argv: av}
	}
	base := strings.TrimSuffix(strings.TrimSuffix(baseName(name), ".exe"), ".com")
	args := av[1:]
	if w, ok := cl.wrapper(base, args, cx); ok {
		if w.eff == nil {
			w.eff = a0.word
		}
		if w.argv == nil {
			w.argv = av
		}
		return w
	}
	r := result{cat: CatShell, eff: a0.word}
	sc := cx.sc

	if strings.HasPrefix(base, "mkfs") || strings.HasPrefix(base, "newfs") || base == "mke2fs" {
		r.cat = CatDisaster
	} else if in, ok := interpreterName(base); ok {
		r = cl.interp(in, base, args, cx)
		r.eff = a0.word
	} else if shellNames[base] {
		r = cl.shellCmd(args, cx)
		r.eff = a0.word
	} else if wr, ok := cl.windows(base, args, cx); ok {
		r = wr
		r.eff = a0.word
	} else {
		switch base {
		case "eval":
			r.cat = CatUnclear
		case "alias":
			r = cl.alias(args, cx)
		case "hash":
			if anyFlag(args, "p") {
				r.cat = CatUnclear // runs another program under a command's name
			}
		case "enable":
			if len(args) > 0 && !(len(args) == 1 && anyArg(args, "-p", "-a", "-s")) {
				r.cat = CatUnclear // turns builtins off, or loads new ones
			}
		case "source", ".":
			r = cl.source(args, cx)
		case "trap":
			r = cl.trap(args, cx)
		case "watch":
			r = cl.watch(args, cx)
		case "parallel":
			r = cl.parallel(args, cx)
		case "script":
			if _, opts := positionals(args, "cEIOT", "--command", "--log-io", "--log-in", "--log-out", "--log-timing", "--echo"); optHas(opts, "-c", "--command") {
				for _, c := range optVals(opts, "-c", "--command") {
					if !c.known {
						r.cat = CatUnclear
					} else {
						cl.parseIn(c.val, sc)
					}
				}
			}
		case "cd", "pushd", "popd":
			cl.cd(args, sc, base)
			r.ro = true

		case "rm":
			r = cl.rm(args, sc)
		case "rmdir", "unlink":
			r.cat = CatDelete
			if pos, _ := positionals(args, ""); cl.allScratch(pos, sc) && cl.allIn(cl.deleteReach(pos, sc), cl.pe.inScratchReal) {
				r.cat = CatShell
			}
		case "srm":
			r.cat = CatDelete
		case "shred", "truncate":
			r.cat = CatDelete
			pos, _ := positionals(args, "nsr", "--iterations", "--size", "--random-source", "--reference")
			for _, p := range pos {
				r.cat = stricter(r.cat, cl.writeCat(p, sc))
			}
		case "wipefs":
			r.cat = CatSystem
			pos, _ := positionals(args, "otp", "--offset", "--types", "--backup")
			for _, p := range pos {
				if p.known && blockDevice(p.val) {
					r.cat = CatDisaster
				}
			}
		case "find":
			r = cl.find(args, cx)
		case "mv":
			r = cl.mv(args, sc)
		case "cp":
			r = cl.cp(args, sc)
		case "install", "ginstall":
			r = cl.install(args, sc)
		case "touch", "mkdir", "tee", "mkfifo":
			pos, _ := positionals(args, "rdtmZ", "--reference", "--date", "--time", "--mode", "--context", "--output-error")
			for _, p := range pos {
				r.cat = stricter(r.cat, cl.writeCat(p, sc))
			}
		case "ln":
			r = cl.ln(args, sc)
		case "dd":
			for _, a := range args {
				if k, v, ok := strings.Cut(a.val, "="); a.known && ok && k == "of" {
					r.cat = stricter(r.cat, cl.writeCat(arg{val: v, known: true}, sc))
				} else if !a.known && a.word != nil && strings.HasPrefix(text(cl.src, a.word.Pos(), a.word.End()), "of=") {
					r.cat = stricter(r.cat, CatUnclear)
				}
			}
		case "sort":
			_, opts := positionals(args, "ostTkS", "--output", "--temporary-directory", "--key", "--field-separator", "--buffer-size")
			for _, o := range optVals(opts, "-o", "--output") {
				r.cat = stricter(r.cat, cl.writeCat(o, sc))
			}
		case "uniq":
			if pos, _ := positionals(args, "fsw", "--skip-fields", "--skip-chars", "--check-chars"); len(pos) >= 2 {
				r.cat = stricter(r.cat, cl.writeCat(pos[1], sc))
			}
		case "tar", "bsdtar", "gtar":
			r = cl.tar(args, sc)
		case "unzip":
			r = cl.unzip(args, sc)
		case "7z", "7za", "7zr", "unrar", "cpio", "jar", "ar", "gzip", "gunzip", "bzip2", "bunzip2", "xz", "unxz", "zstd", "unzstd", "lz4", "uncompress":
			r = cl.unpack(base, args, sc)
		case "sed":
			r = cl.sed(args, sc)
		case "mkdosfs", "mkntfs", "mkexfatfs":
			r.cat = CatDisaster
		case "diskutil":
			r = diskutil(args)
		case "chmod", "chown", "chgrp":
			r = cl.chperm(args, sc)

		case "git":
			r = cl.git(args, cx)
		case "curl":
			r = cl.curl(args, cx)
		case "wget":
			r = cl.wget(args, cx)
		case "scp":
			r = cl.scp(args, sc)
		case "rsync":
			r = cl.rsync(args, sc)
		case "http", "https", "xh", "xhs", "httpie":
			r = httpie(args)
		case "gh":
			r = gh(args)
		case "docker", "podman", "nerdctl":
			r = docker(args)
		case "docker-compose", "podman-compose":
			r = compose(args)
		case "kubectl", "oc", "microk8s.kubectl":
			r = kubectl(args)
		case "helm":
			if verbIn(args, "fhs", "install", "upgrade", "uninstall", "delete", "del", "un", "rollback", "push") {
				r.cat = CatLeave
			}
		case "terraform", "tofu", "terragrunt":
			r = terraform(args)
		case "npm", "pnpm", "yarn", "bun", "npx", "bunx":
			r = jsPkg(base, args)
		case "pip", "pip3":
			r = pip(args)
		case "uv":
			r = uv(args)
		case "cargo":
			if verbIn(args, "", "publish", "yank", "owner", "login") {
				r.cat = CatLeave
			}
		case "twine", "flit", "hatch", "poetry":
			if verbIn(args, "", "upload", "register", "publish") {
				r.cat = CatLeave
			}
		case "gem":
			switch {
			case verbIn(args, "", "push", "yank", "owner", "signin"):
				r.cat = CatLeave
			case verbIn(args, "", "install", "uninstall", "update", "cleanup", "i"):
				r.cat = CatSystem
			}
		case "dotnet":
			pos, _ := positionals(args, "")
			if len(pos) >= 2 && first(pos) == "nuget" && (pos[1].val == "push" || pos[1].val == "delete") {
				r.cat = CatLeave
			}
		case "go":
			r = goCmd(args)
		case "brew":
			r = brew(args)
		case "pacman", "yay", "paru", "pamac":
			r = pacman(base, args)
		case "dpkg":
			if anyArg(args, "-i", "--install", "-r", "--remove", "-P", "--purge", "--configure", "--unpack", "--set-selections", "--clear-selections", "--add-architecture", "--remove-architecture") {
				r.cat = CatSystem
			}
		case "rpm":
			r = rpm(args)
		case "nix-env", "nix-channel", "nix-collect-garbage":
			if base != "nix-env" || anyFlag(args, "ieu", "--install", "--uninstall", "--upgrade", "--set", "--rollback", "--switch-generation", "--delete-generations") {
				r.cat = CatSystem
			}
		case "nix":
			pos, _ := positionals(args, "")
			if len(pos) >= 2 && first(pos) == "profile" && contains([]string{"install", "add", "remove", "upgrade", "rollback", "wipe-history"}, pos[1].val) {
				r.cat = CatSystem
			}
		case "softwareupdate":
			if anyFlag(args, "ia", "--install", "--all", "--install-rosetta", "--fetch-full-installer") {
				r.cat = CatSystem
			}
		case "pipx":
			if verbIn(args, "", "install", "uninstall", "upgrade", "upgrade-all", "reinstall", "reinstall-all", "inject", "uninject", "ensurepath", "uninstall-all") {
				r.cat = CatSystem
			}
		case "crontab":
			if !anyArg(args, "-l") {
				r.cat = CatSystem
			}
		case "defaults":
			if verbIn(args, "", "write", "delete", "import", "rename") {
				r.cat = CatSystem
			}
		case "sysctl":
			for _, v := range vals(args) {
				if v == "-w" || v == "--write" || v == "-p" || v == "--load" || v == "--system" || strings.Contains(v, "=") {
					r.cat = CatSystem
				}
			}
		case "security":
			switch v := first(skipOpts(args)); {
			case strings.HasPrefix(v, "find-") || v == "dump-keychain" || v == "export":
				r.cat = CatSecrets
			case strings.HasPrefix(v, "delete-") || strings.HasPrefix(v, "add-") || strings.HasPrefix(v, "set-") || strings.HasPrefix(v, "unlock-") || v == "import" || v == "create-keychain" || v == "authorizationdb":
				r.cat = CatSystem
			}
		case "printenv":
			r = printenv(args)
		case "set":
			if len(args) == 0 {
				r.cat = CatSecrets
			}

		case "kill":
			if !anyArg(args, "-l", "-L", "--list", "-0") {
				r.cat = CatStop
			}
		case "pkill", "killall", "xkill", "skill":
			r.cat = CatStop
		case "fuser":
			if anyFlag(args, "k", "--kill") {
				r.cat = CatStop
			}
		case "shutdown", "reboot", "halt", "poweroff", "init", "telinit":
			r.cat = CatStop
		case "systemctl":
			r = systemctl(args)
		case "service":
			r = service(args)
		case "launchctl":
			r = launchctl(args)
		case "pm2":
			if verbIn(args, "", "stop", "delete", "del", "kill", "restart", "reload", "gracefulReload") {
				r.cat = CatStop
			}
		case "supervisorctl":
			switch {
			case verbIn(args, "csu", "stop", "restart", "shutdown", "remove"):
				r.cat = CatStop
			case verbIn(args, "csu", "start", "update", "reread", "add", "reload"):
				r.cat = CatSystem
			}
		case "tmux":
			for _, v := range vals(args) {
				if strings.HasPrefix(v, "kill-") {
					r.cat = CatStop
				}
			}
		case "screen":
			if anyArg(args, "quit") {
				r.cat = CatStop
			}

		case "psql", "mysql", "mariadb", "sqlite3", "sqlite", "duckdb", "clickhouse-client", "clickhouse", "pgcli", "mycli", "usql", "sqlcmd", "cockroach", "litecli":
			r = cl.sql(args, cx)
		case "redis-cli", "valkey-cli":
			for _, v := range vals(args) {
				if strings.EqualFold(v, "flushall") || strings.EqualFold(v, "flushdb") {
					r.cat = CatDelete
				}
			}
		case "mongosh", "mongo":
			if mongoDestroy.MatchString(strings.Join(cl.texts(args, cx), "\n")) {
				r.cat = CatDelete
			}
		}

		switch {
		case r.cat != CatShell:
		case roUtils[base]:
			// A reader whose files cannot be seen (a $(...) argument, names
			// arriving through xargs) may read anything.
			r.ro = roUtilOK(base, args) && (nonReading[base] || !cx.xargs && allKnown(args))
		case taskRunners[base]:
			for _, v := range vals(args) {
				lv := strings.ToLower(v)
				if strings.Contains(lv, "deploy") || strings.Contains(lv, "publish") {
					r.cat = CatLeave
				}
			}
		case leaveAny[base]:
			r.cat = CatLeave
		case base == "mount" && len(args) == 0: // lists what is mounted
			r.ro = true
		case systemAny[base]:
			r.cat = CatSystem
		case pkgVerbs[base] != nil:
			if verbIn(args, "otcR", pkgVerbList(base)...) {
				r.cat = CatSystem
			}
		}
		if strings.Contains(base, "deploy") {
			r.cat = stricter(r.cat, CatLeave)
		}
		if strings.Contains(name, "/") {
			if abs, ok := cl.resolve(a0, sc); ok && cl.downloads[abs] {
				r.cat = CatUnclear
			}
		}
	}
	if r.cat == "" {
		r.cat = CatShell
	}
	if r.eff == nil {
		r.eff = a0.word
	}
	if r.argv == nil {
		r.argv = av
	}
	if !r.secrets && !nonReading[base] && cl.anySecret(base, args, sc) {
		r.cat = stricter(r.cat, CatSecrets)
	}
	if r.cat != CatShell {
		r.ro = false
	}
	return r
}

// parseIn parses a nested shell string (bash -c, trap, watch, ...) in a copy
// of the current shell state.
func (cl *classifier) parseIn(src string, sc *scope) {
	c := *sc
	cl.parse(src, &c)
}

// skipOpts drops leading options.
func skipOpts(args []arg) []arg {
	for len(args) > 0 && args[0].known && strings.HasPrefix(args[0].val, "-") {
		args = args[1:]
	}
	return args
}

// verbIn reports whether the first positional (options skipped; valShort
// lists short options taking a value) is one of verbs.
func verbIn(args []arg, valShort string, verbs ...string) bool {
	pos, _ := positionals(args, valShort)
	return len(pos) > 0 && pos[0].known && contains(verbs, pos[0].val)
}

// anyFlag reports a long option or a short cluster with one of the letters.
func anyFlag(args []arg, shorts string, longs ...string) bool {
	for _, a := range args {
		if !a.known {
			continue
		}
		v := a.val
		if v == "--" {
			return false
		}
		if strings.HasPrefix(v, "--") {
			name, _, _ := strings.Cut(v, "=")
			if contains(longs, name) {
				return true
			}
			continue
		}
		if len(v) > 1 && v[0] == '-' && shorts != "" && strings.ContainsAny(v[1:], shorts) {
			return true
		}
	}
	return false
}

// wrapper unwraps commands that run another command: sudo, env, nice,
// timeout, xargs and the like.
func (cl *classifier) wrapper(base string, args []arg, cx *cmdCtx) (result, bool) {
	switch base {
	case "sudo":
		opts, rest := leading(args, "ughpCDrtTU", "--user", "--group", "--host", "--prompt", "--close-from", "--chdir", "--role", "--type", "--command-timeout", "--other-user")
		inner := skipAssigns(rest)
		if optHas(opts, "-e", "--edit") || len(inner) == 0 {
			return result{cat: CatSystem, secrets: true}, true
		}
		for _, d := range optVals(opts, "-D", "--chdir") {
			cx = cl.inFolder(cx, d)
		}
		ir := cl.command(inner, cx)
		return result{cat: stricter(CatSystem, ir.cat), eff: ir.eff, secrets: true, argv: ir.argv}, true
	case "doas", "pkexec", "run0":
		opts, rest := leading(args, "uCgD", "--user", "--group", "--chdir", "--setenv", "--unit", "--description", "--slice", "--property", "--nice", "--machine")
		inner := skipAssigns(rest)
		if len(inner) == 0 {
			return result{cat: CatSystem, secrets: true}, true
		}
		for _, d := range optVals(opts, "-D", "--chdir") {
			cx = cl.inFolder(cx, d)
		}
		ir := cl.command(inner, cx)
		return result{cat: stricter(CatSystem, ir.cat), eff: ir.eff, secrets: true, argv: ir.argv}, true
	case "su", "runuser":
		r := result{cat: CatSystem, secrets: true}
		for i := 0; i < len(args); i++ {
			a := args[i]
			if !a.known {
				continue
			}
			v := a.val
			switch {
			case v == "-c" || v == "--command" || v == "--session-command":
				if i+1 < len(args) {
					i++
					if !args[i].known {
						r.cat = CatUnclear
					} else {
						cl.parseIn(args[i].val, cx.sc)
					}
				}
			case strings.HasPrefix(v, "--command=") || strings.HasPrefix(v, "--session-command="):
				_, code, _ := strings.Cut(v, "=")
				cl.parseIn(code, cx.sc)
			case v == "--" && base == "runuser":
				ir := cl.command(args[i+1:], cx)
				r.cat = stricter(r.cat, ir.cat)
				return r, true
			case contains([]string{"-s", "--shell", "-g", "--group", "-G", "--supp-group", "-w", "--whitelist-environment", "-u", "--user"}, v):
				i++
			}
		}
		return r, true
	case "env":
		ro, split := true, ""
		hasSplit := false
		var chdir *arg // env -C DIR: the command runs there
		i := 0
	loop:
		for i < len(args) {
			a := args[i]
			if !a.known {
				// NAME=$value: an assignment whose value is not known, like
				// NAME=$value before a command; one that changes what runs
				// (PATH, LD_PRELOAD…) stays unclear.
				if name, ok := assignName(a.word); ok && !riskyVars[name] {
					ro = false
					i++
					continue
				}
				break
			}
			v := a.val
			switch {
			case v == "--":
				i++
				break loop
			case v == "-S" || v == "--split-string":
				if i+1 < len(args) {
					if !args[i+1].known {
						return result{cat: CatUnclear}, true
					}
					split, hasSplit = args[i+1].val, true
				}
				i += 2
				break loop
			case strings.HasPrefix(v, "--split-string="):
				split, hasSplit = strings.TrimPrefix(v, "--split-string="), true
				i++
				break loop
			case strings.HasPrefix(v, "-S"):
				split, hasSplit = v[2:], true
				i++
				break loop
			case v == "-C" || v == "--chdir":
				if i+1 < len(args) {
					chdir = &args[i+1]
				}
				i += 2
			case strings.HasPrefix(v, "--chdir="):
				chdir = &arg{val: strings.TrimPrefix(v, "--chdir="), known: true, word: a.word}
				i++
			case strings.HasPrefix(v, "-C") && len(v) > 2 && !strings.HasPrefix(v, "--"):
				chdir = &arg{val: v[2:], known: true, word: a.word}
				i++
			case v == "-u" || v == "--unset" || v == "-P":
				i += 2
			case strings.HasPrefix(v, "-"):
				i++
			case isAssign(v):
				ro = false
				i++
			default:
				break loop
			}
		}
		if chdir != nil {
			cx = cl.inFolder(cx, *chdir)
		}
		if hasSplit {
			line := split
			for _, a := range args[min(i, len(args)):] {
				if a.known {
					line += " " + shellQuote(a.val)
				}
			}
			cl.parseIn(line, cx.sc)
			return result{cat: CatShell}, true
		}
		if i >= len(args) {
			return result{cat: CatSecrets, secrets: true}, true // prints every variable
		}
		ir := cl.command(args[i:], cx)
		ir.ro = ir.ro && ro
		return ir, true
	case "nice":
		i := 0
		for i < len(args) && args[i].known {
			v := args[i].val
			if v == "-n" || v == "--adjustment" {
				i += 2
				continue
			}
			if v == "--" {
				i++
				break
			}
			if strings.HasPrefix(v, "-") {
				i++
				continue
			}
			break
		}
		return cl.inner(args, i, cx, true)
	case "nohup":
		_, rest := leading(args, "")
		r, _ := cl.inner(rest, 0, cx, false)
		return r, true
	case "time":
		opts, rest := leading(args, "of", "--output", "--format")
		r, _ := cl.inner(rest, 0, cx, true)
		for _, o := range optVals(opts, "-o", "--output") {
			r.cat = stricter(r.cat, cl.writeCat(o, cx.sc))
			r.ro = false
		}
		return r, true
	case "timeout":
		_, rest := leading(args, "sk", "--signal", "--kill-after")
		return cl.inner(rest, 1, cx, true)
	case "stdbuf":
		_, rest := leading(args, "ioe", "--input", "--output", "--error")
		return cl.inner(rest, 0, cx, true)
	case "ionice":
		opts, rest := leading(args, "cnpPu", "--class", "--classdata", "--pid", "--pgid", "--uid")
		if optHas(opts, "-p", "-P", "-u", "--pid", "--pgid", "--uid") {
			return result{cat: CatShell}, true
		}
		return cl.inner(rest, 0, cx, true)
	case "command":
		opts, rest := leading(args, "")
		if optHas(opts, "-v", "-V") {
			return result{cat: CatShell, ro: true}, true
		}
		return cl.inner(rest, 0, cx, true)
	case "builtin", "busybox", "setsid", "chronic", "unbuffer":
		_, rest := leading(args, "")
		return cl.inner(rest, 0, cx, true)
	case "exec":
		_, rest := leading(args, "a")
		return cl.inner(rest, 0, cx, true)
	case "caffeinate":
		_, rest := leading(args, "tw")
		return cl.inner(rest, 0, cx, true)
	case "xargs":
		return cl.xargs(args, cx), true
	}
	return result{}, false
}

// xargs judges the command xargs runs with the arguments it reads: the
// words of its input when the line shows them (echo ~/x | xargs rm is rm
// ~/x), paths under the folders a find or grep -l before it lists, or else
// arguments nobody can know, which no write, delete or read can be sure of.
func (cl *classifier) xargs(args []arg, cx *cmdCtx) result {
	repl, null, delim := "", false, ""
	var argFile *arg
	i := 0
loop:
	for i < len(args) && args[i].known && strings.HasPrefix(args[i].val, "-") && args[i].val != "-" {
		v := args[i].val
		next := func() arg {
			if i+1 < len(args) {
				i++
				return args[i]
			}
			return arg{}
		}
		switch {
		case v == "--":
			i++
			break loop
		case v == "-I":
			repl = next().val
		case strings.HasPrefix(v, "-I"):
			repl = v[2:]
		case v == "-i" || v == "--replace":
			repl = "{}"
		case strings.HasPrefix(v, "--replace="):
			repl = strings.TrimPrefix(v, "--replace=")
		case strings.HasPrefix(v, "-i"):
			repl = v[2:]
		case v == "-a" || v == "--arg-file":
			a := next()
			argFile = &a
		case strings.HasPrefix(v, "--arg-file="):
			a := arg{val: strings.TrimPrefix(v, "--arg-file="), known: true}
			argFile = &a
		case v == "-0" || v == "--null":
			null = true
		case v == "-d" || v == "--delimiter":
			delim = next().val
		case strings.HasPrefix(v, "--delimiter="):
			delim = strings.TrimPrefix(v, "--delimiter=")
		case len(v) == 2 && strings.ContainsRune("LnPsE", rune(v[1])):
			next()
		case contains([]string{"--max-args", "--max-procs", "--max-chars", "--process-slot-var", "--eof", "--max-lines"}, v):
			next()
		}
		i++
	}
	rest := args[min(i, len(args)):]
	r := result{cat: CatShell, ro: true}
	if argFile != nil && cl.secretArg(*argFile, cx.sc) {
		r.cat, r.ro = CatSecrets, false
	}
	if len(rest) == 0 {
		return r // echo of its input
	}
	c := *cx
	c.xargs, c.in, c.piped = true, nil, false
	var items []arg
	switch in := cx.in; {
	case argFile == nil && in != nil && in.known:
		var words []string
		switch {
		case null:
			words = strings.Split(in.text, "\x00")
		case delim != "":
			words = strings.Split(in.text, delim)
		case repl != "":
			words = strings.Split(in.text, "\n")
		default:
			words = strings.Fields(in.text)
		}
		for _, w := range words {
			if w = strings.TrimSpace(w); w != "" && len(items) < 32 {
				items = append(items, arg{val: w, known: true})
			}
		}
	case argFile == nil && in != nil && len(in.under) > 0 && !runsCode(rest):
		// Paths under known folders: each is judged as "<folder>/*", what
		// is in it now.
		for _, d := range in.under {
			items = append(items, arg{val: d + "/*", known: true})
		}
	default:
		items = []arg{{}}
	}
	merge := func(x result) {
		if r.eff == nil {
			r.eff, r.argv = x.eff, x.argv
		}
		r.cat = stricter(r.cat, x.cat)
		r.ro = r.ro && x.ro
	}
	if repl != "" {
		if len(items) == 1 && !items[0].known {
			saved := cl.xargsRepl
			cl.xargsRepl = repl
			merge(cl.command(rest, &c))
			cl.xargsRepl = saved
		} else {
			for _, it := range items {
				sub := make([]arg, len(rest))
				for j, a := range rest {
					sub[j] = a
					if a.known && strings.Contains(a.val, repl) {
						sub[j] = arg{val: strings.ReplaceAll(a.val, repl, it.val), known: true, word: a.word}
					}
				}
				merge(cl.command(sub, &c))
			}
		}
	} else {
		merge(cl.command(append(append([]arg(nil), rest...), items...), &c))
	}
	if r.cat != CatShell {
		r.ro = false
	}
	return r
}

// runsCode reports a command that runs its arguments as code: a shell or
// an interpreter.
func runsCode(av []arg) bool {
	if len(av) == 0 || !av[0].known {
		return true
	}
	b := baseName(av[0].val)
	_, interp := interpreterName(b)
	return shellNames[b] || interp
}

// inFolder is the context of a command a wrapper runs in another folder
// (env -C, sudo -D): relative paths resolve from there.
func (cl *classifier) inFolder(cx *cmdCtx, dir arg) *cmdCtx {
	c := *cx
	s := *cx.sc
	if abs, ok := cl.resolve(dir, cx.sc); ok {
		s.cwd, s.known = abs, true
	} else {
		s.known = false
	}
	c.sc = &s
	return &c
}

// tar judges an archive's writes: extracting writes into -C's folder or
// the current one; creating or appending writes the -f archive.
func (cl *classifier) tar(args []arg, sc *scope) result {
	r := result{cat: CatShell}
	var file, dir []arg
	extract, write, absolute := false, false, false
	mode := func(c byte) {
		switch c {
		case 'x':
			extract = true
		case 'c', 'r', 'u':
			write = true
		case 'P':
			absolute = true
		case 'I', 'F':
			r.cat = stricter(r.cat, CatUnclear) // runs a program of its choosing
		}
	}
	take := func(c byte, x arg) {
		switch c {
		case 'f':
			file = append(file, x)
		case 'C':
			dir = append(dir, x)
		}
	}
	const valued = "fCbTXgKNVLHIF"
	// Old style: the first word is a cluster of letters without a dash
	// ("xzf a.tgz"), values taken in order from the words after it.
	i := 0
	if len(args) > 0 && args[0].known && args[0].val != "" && !strings.HasPrefix(args[0].val, "-") && isLetters(args[0].val) {
		j := 1
		for _, c := range []byte(args[0].val) {
			mode(c)
			if strings.IndexByte(valued, c) >= 0 && j < len(args) {
				take(c, args[j])
				j++
			}
		}
		i = j
	}
	for ; i < len(args); i++ {
		a := args[i]
		if !a.known {
			continue
		}
		v := a.val
		next := func() arg {
			if i+1 < len(args) {
				i++
				return args[i]
			}
			return arg{}
		}
		switch {
		case v == "--extract" || v == "--get":
			extract = true
		case v == "--create" || v == "--append" || v == "--update" || v == "--delete" || v == "--concatenate":
			write = true
		case v == "--absolute-names":
			absolute = true
		case v == "--file":
			file = append(file, next())
		case v == "--directory":
			dir = append(dir, next())
		case strings.HasPrefix(v, "--file="):
			file = append(file, arg{val: strings.TrimPrefix(v, "--file="), known: true, word: a.word})
		case strings.HasPrefix(v, "--directory="):
			dir = append(dir, arg{val: strings.TrimPrefix(v, "--directory="), known: true, word: a.word})
		case strings.HasPrefix(v, "--to-command") || strings.HasPrefix(v, "--use-compress-program") || strings.HasPrefix(v, "--rsh-command") ||
			strings.HasPrefix(v, "--info-script") || strings.HasPrefix(v, "--new-volume-script") || strings.HasPrefix(v, "--checkpoint-action"):
			r.cat = stricter(r.cat, CatUnclear) // runs a program of its choosing
		case strings.HasPrefix(v, "--"):
		case strings.HasPrefix(v, "-") && len(v) > 1:
			c := v[1:]
			for k := 0; k < len(c); k++ {
				mode(c[k])
				if strings.IndexByte(valued, c[k]) >= 0 {
					if k+1 < len(c) {
						take(c[k], arg{val: c[k+1:], known: true, word: a.word})
					} else {
						take(c[k], next())
					}
					break
				}
			}
		}
	}
	if extract {
		if absolute {
			r.cat = stricter(r.cat, CatUnclear) // members may name any path
		}
		if len(dir) == 0 {
			dir = []arg{{val: ".", known: true}}
		}
		for _, d := range dir {
			r.cat = stricter(r.cat, cl.writeCat(d, sc))
		}
	}
	if write {
		for _, f := range file {
			if !f.known || f.val != "-" {
				r.cat = stricter(r.cat, cl.writeCat(f, sc))
			}
		}
	}
	return r
}

func isLetters(s string) bool {
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') {
			return false
		}
	}
	return true
}

// unzip writes into -d's folder or the current one, unless it only lists,
// tests or prints.
func (cl *classifier) unzip(args []arg, sc *scope) result {
	r := result{cat: CatShell}
	var dir []arg
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !a.known {
			continue
		}
		switch v := a.val; {
		case v == "-d" && i+1 < len(args):
			i++
			dir = append(dir, args[i])
		case strings.HasPrefix(v, "-d") && len(v) > 2:
			dir = append(dir, arg{val: v[2:], known: true, word: a.word})
		case v == "-x":
			i = len(args) // the rest are names to leave out
		case len(v) > 1 && v[0] == '-' && strings.Trim(v[1:], "lptvzZ") == "":
			return r // only lists, tests or prints
		}
	}
	if len(dir) == 0 {
		dir = []arg{{val: ".", known: true}}
	}
	for _, d := range dir {
		r.cat = stricter(r.cat, cl.writeCat(d, sc))
	}
	return r
}

// unpack judges other archivers and compressors: what they extract goes
// into their output folder or the current one; a compressor writes beside
// each file it is given.
func (cl *classifier) unpack(base string, args []arg, sc *scope) result {
	r := result{cat: CatShell}
	pos, _ := positionals(args, "")
	switch base {
	case "7z", "7za", "7zr":
		verb := first(pos)
		switch verb {
		case "x", "e":
			dir := arg{val: ".", known: true}
			for _, a := range args {
				if a.known && strings.HasPrefix(a.val, "-o") {
					dir = arg{val: a.val[2:], known: true, word: a.word}
				}
			}
			r.cat = stricter(r.cat, cl.writeCat(dir, sc))
		case "a", "u", "d":
			if len(pos) > 1 {
				r.cat = stricter(r.cat, cl.writeCat(pos[1], sc))
			}
		}
	case "unrar":
		if verb := first(pos); verb == "x" || verb == "e" {
			dest := arg{val: ".", known: true}
			if len(pos) >= 3 {
				dest = pos[len(pos)-1]
			}
			r.cat = stricter(r.cat, cl.writeCat(dest, sc))
		}
	case "cpio":
		if anyFlag(args, "i", "--extract") {
			dir := []arg{{val: ".", known: true}}
			_, opts := positionals(args, "DEFHIMORs", "--directory")
			if d := optVals(opts, "-D", "--directory"); len(d) > 0 {
				dir = d
			}
			for _, d := range dir {
				r.cat = stricter(r.cat, cl.writeCat(d, sc))
			}
			if anyFlag(args, "", "--absolute-filenames") {
				r.cat = stricter(r.cat, CatUnclear)
			}
		}
	case "jar", "ar":
		if len(args) > 0 && args[0].known && strings.Contains(strings.TrimPrefix(args[0].val, "-"), "x") {
			r.cat = stricter(r.cat, cl.writeCat(arg{val: ".", known: true}, sc))
		}
	default: // gzip and friends write beside each file
		if anyFlag(args, "cltL", "--stdout", "--to-stdout", "--list", "--test", "--help", "--version") {
			return r
		}
		for _, p := range pos {
			r.cat = stricter(r.cat, cl.writeCat(p, sc))
		}
	}
	return r
}

// inner judges args[skip:] as a command; an empty remainder is an ordinary
// (and, with ro set, read-only) command.
func (cl *classifier) inner(args []arg, skip int, cx *cmdCtx, ro bool) (result, bool) {
	if skip > len(args) {
		skip = len(args)
	}
	rest := args[skip:]
	if len(rest) == 0 {
		return result{cat: CatShell, ro: ro}, true
	}
	r := cl.command(rest, cx)
	r.ro = r.ro && ro
	return r, true
}

func shellQuote(s string) string {
	if s != "" && !strings.ContainsAny(s, " \t\n'\"\\$`!*?[]{}()<>|&;#~") {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// shellCmd judges sh, bash, zsh and friends: inline strings are parsed and
// judged in turn; code arriving through a pipe cannot be seen.
func (cl *classifier) shellCmd(args []arg, cx *cmdCtx) result {
	cmdMode, stdinMode := false, false
	i := 0
	for ; i < len(args); i++ {
		a := args[i]
		if !a.known {
			break
		}
		v := a.val
		if v == "--" || v == "-" {
			i++
			break
		}
		if contains([]string{"-o", "+o", "-O", "+O", "--rcfile", "--init-file"}, v) {
			i++
			continue
		}
		if strings.HasPrefix(v, "--") {
			continue
		}
		if (v[0] == '-' || v[0] == '+') && len(v) > 1 {
			if v[0] == '-' && strings.ContainsRune(v[1:], 'c') {
				cmdMode = true
			}
			if v[0] == '-' && strings.ContainsRune(v[1:], 's') {
				stdinMode = true
			}
			continue
		}
		break
	}
	if cmdMode {
		if i >= len(args) {
			return result{cat: CatShell}
		}
		if !args[i].known {
			return result{cat: CatUnclear}
		}
		cl.parseIn(args[i].val, cx.sc)
		return result{cat: CatShell}
	}
	if !stdinMode && i < len(args) {
		return cl.scriptRun(args[i], cx)
	}
	return cl.stdinCode(cx, true)
}

// scriptRun judges running a script file.
func (cl *classifier) scriptRun(a arg, cx *cmdCtx) result {
	if !a.known {
		return result{cat: CatUnclear}
	}
	if a.val == "-" || a.val == "/dev/stdin" {
		return cl.stdinCode(cx, false)
	}
	r := result{cat: CatShell}
	if abs, ok := cl.resolve(a, cx.sc); ok {
		if cl.downloads[abs] {
			return result{cat: CatUnclear}
		}
		if cl.pe.secret(abs) {
			r.cat = CatSecrets
		}
	}
	if strings.Contains(strings.ToLower(a.val), "deploy") {
		r.cat = stricter(r.cat, CatLeave)
	}
	return r
}

// stdinCode judges an interpreter that reads its program from standard
// input: a pipe or an unreadable heredoc is unclear, a visible heredoc is
// parsed (for shells).
func (cl *classifier) stdinCode(cx *cmdCtx, shellFamily bool) result {
	if cx.piped || cx.xargs {
		return result{cat: CatUnclear}
	}
	if cx.st == nil {
		return result{cat: CatShell}
	}
	cfg := cl.cfg(cx.sc)
	for _, r := range cx.st.Redirs {
		switch r.Op {
		case hdocOp, dashHdocOp:
			body, ok := document(cfg, r.Hdoc)
			if !ok {
				return result{cat: CatUnclear}
			}
			if shellFamily {
				cl.parseIn(body, cx.sc)
			}
			return result{cat: CatShell}
		case wordHdocOp:
			a := wordArg(cfg, r.Word)
			if !a.known {
				return result{cat: CatUnclear}
			}
			if shellFamily {
				cl.parseIn(a.val, cx.sc)
			}
			return result{cat: CatShell}
		case rdrInOp:
			return cl.scriptRun(wordArg(cfg, r.Word), cx)
		}
	}
	return result{cat: CatShell}
}

// interp judges python, node, perl and other interpreters.
func (cl *classifier) interp(name, base string, args []arg, cx *cmdCtx) result {
	spec := interpreters[name]
	if name == "node" && len(args) == 1 && anyArg(args, "-v", "--version") {
		return result{cat: CatShell, ro: true}
	}
	if name == "pwsh" {
		return cl.pwsh(args, cx)
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !a.known {
			return cl.scriptRun(a, cx)
		}
		v := a.val
		switch {
		case v == "-":
			return cl.stdinCode(cx, false)
		case v == "--":
			if i+1 < len(args) {
				return cl.scriptRun(args[i+1], cx)
			}
			return cl.stdinCode(cx, false)
		case contains(spec.code, v):
			return result{cat: CatShell}
		case spec.codeShort != "" && len(v) > 1 && v[0] == '-' && v[1] != '-' && strings.ContainsAny(v[1:], spec.codeShort):
			return result{cat: CatShell}
		case spec.module != "" && strings.HasPrefix(v, spec.module):
			mod := strings.TrimPrefix(v, spec.module)
			rest := args[i+1:]
			if mod == "" && len(rest) > 0 {
				mod, rest = rest[0].val, rest[1:]
			}
			switch {
			case mod == "pip" || mod == "pip3":
				return pip(rest)
			case strings.Contains(strings.ToLower(mod), "deploy"):
				return result{cat: CatLeave}
			case mod == "twine" && verbIn(rest, "", "upload", "register"):
				return result{cat: CatLeave}
			}
			return result{cat: CatShell}
		case contains(spec.valued, v):
			i++
		case strings.HasPrefix(v, "-"):
		default:
			return cl.scriptRun(a, cx)
		}
	}
	return cl.stdinCode(cx, false)
}

// source judges `source file` and `. file`.
func (cl *classifier) source(args []arg, cx *cmdCtx) result {
	if len(args) == 0 {
		return result{cat: CatShell}
	}
	r := cl.scriptRun(args[0], cx)
	r.secrets = true
	return r
}

// alias judges alias definitions: one named like a command Kyro reads
// changes what that command does later; the text it stands for is shell
// code, judged as such.
func (cl *classifier) alias(args []arg, cx *cmdCtx) result {
	r := result{cat: CatShell, ro: true}
	for _, a := range args {
		if !a.known {
			return result{cat: CatUnclear}
		}
		name, code, ok := strings.Cut(a.val, "=")
		if !ok || strings.HasPrefix(a.val, "-") {
			continue // prints an alias
		}
		r.ro = false
		if modelled(name) {
			r.cat = CatUnclear
		}
		cl.parseIn(code, cx.sc)
		if cl.aliases == nil {
			cl.aliases = map[string]string{}
		}
		cl.aliases[name] = code
	}
	return r
}

// trap parses the trap's action as shell code.
func (cl *classifier) trap(args []arg, cx *cmdCtx) result {
	_, rest := leading(args, "")
	if len(rest) == 0 || len(args) > 0 && anyArg(args[:1], "-l", "-p", "-P") {
		return result{cat: CatShell}
	}
	if !rest[0].known {
		return result{cat: CatUnclear}
	}
	cl.parseIn(rest[0].val, cx.sc)
	return result{cat: CatShell}
}

// watch runs its arguments through sh -c (unless -x is given).
func (cl *classifier) watch(args []arg, cx *cmdCtx) result {
	opts, rest := leading(args, "nqd", "--interval", "--differences")
	if len(rest) == 0 {
		return result{cat: CatShell}
	}
	if optHas(opts, "-x", "--exec") {
		r := cl.command(rest, &cmdCtx{src: cx.src, sc: cx.sc})
		r.ro = false
		return r
	}
	var parts []string
	for _, a := range rest {
		if !a.known {
			return result{cat: CatUnclear}
		}
		parts = append(parts, a.val)
	}
	cl.parseIn(strings.Join(parts, " "), cx.sc)
	return result{cat: CatShell}
}

// parallel runs its command template through the shell.
func (cl *classifier) parallel(args []arg, cx *cmdCtx) result {
	_, rest := leading(args, "jNnSaCdIX", "--jobs", "--arg-file", "--colsep", "--delimiter", "--sshlogin", "--joblog", "--results", "--timeout", "--tagstring", "--workdir", "--env")
	var parts []string
	for _, a := range rest {
		if a.known && (a.val == ":::" || a.val == "::::" || a.val == ":::+") {
			break
		}
		if !a.known {
			return result{cat: CatUnclear}
		}
		parts = append(parts, a.val)
	}
	if len(parts) == 0 {
		return result{cat: CatUnclear}
	}
	cl.parseIn(strings.Join(parts, " "), cx.sc)
	return result{cat: CatShell}
}

func (cl *classifier) rm(args []arg, sc *scope) result {
	recursive, noPreserve, end := false, false, false
	var targets []arg
	for _, a := range args {
		if !end && a.known && len(a.val) > 1 && a.val[0] == '-' {
			switch {
			case a.val == "--":
				end = true
			case a.val == "--recursive":
				recursive = true
			case a.val == "--no-preserve-root":
				noPreserve = true
			case strings.HasPrefix(a.val, "--"):
			case strings.ContainsAny(a.val[1:], "rR"):
				recursive = true
			}
			continue
		}
		targets = append(targets, a)
	}
	if recursive && noPreserve {
		return result{cat: CatDisaster}
	}
	if recursive {
		// A path written the Windows way (C:\, %USERPROFILE%), as Windows
		// and Git Bash read it.
		for _, t := range targets {
			if raw := cl.rawWord(t); looksWindows(raw) {
				if c, ok, _ := cl.winTarget(raw, sc); ok && cl.winCriticalTarget(c) {
					return result{cat: CatDisaster}
				}
			}
		}
	}
	reach := cl.deleteReach(targets, sc)
	if recursive {
		for _, t := range targets {
			if abs, ok := cl.resolve(t, sc); ok && cl.pe.critical(abs, true) {
				return result{cat: CatDisaster}
			}
		}
		for _, p := range reach {
			if cl.pe.criticalLexical(p, true) {
				return result{cat: CatDisaster}
			}
		}
	}
	for _, t := range targets {
		if abs, ok := cl.resolve(t, sc); ok && cl.pe.kyroDeleteHit(abs) {
			return result{cat: CatKyroDelete}
		}
	}
	for _, p := range reach {
		if cl.pe.kyroDeleteHit(p) {
			return result{cat: CatKyroDelete}
		}
	}
	if cl.allScratch(targets, sc) && cl.allIn(reach, cl.pe.inScratchReal) {
		return result{cat: CatShell} // Kyro's own throwaway files
	}
	inside := len(targets) > 0 && !cl.distrust && cl.allIn(reach, cl.pe.insideReal)
	for _, t := range targets {
		if abs, ok := cl.resolve(t, sc); !ok || !cl.pe.inside(abs) || strings.ContainsAny(t.val, "*?[") && !cl.pe.inside(path.Dir(abs)) {
			inside = false
		}
	}
	return result{cat: CatDelete, inside: inside}
}

// deleteReach lists the real paths a delete reaches besides its targets
// as written: every match of a glob now (rm -rf "$KYRO_TMP"/*/ is rm of
// each folder there), followed through a link where a trailing / or a
// later part of the path follows it; and through a link the line made
// itself, the path it leads to.
func (cl *classifier) deleteReach(targets []arg, sc *scope) []string {
	var out []string
	for _, t := range targets {
		abs, ok := cl.resolve(t, sc)
		if !ok {
			continue
		}
		v := t.val
		follow := strings.HasSuffix(v, "/") || strings.HasSuffix(v, "/.")
		if hasGlob(v) {
			matches := globPaths(abs)
			parents := map[string]bool{}
			for i, m := range matches {
				if i >= 256 {
					break
				}
				deep := follow || hasGlob(path.Dir(abs))
				out = append(out, cl.pe.reached(m, deep))
				parents[realPath(path.Dir(m))] = true
			}
			// The last part's wildcard applied where its folder really is:
			// "$KYRO_TMP"/*/* through a link to home is rm -rf ~/*.
			for p := range parents {
				out = append(out, p+"/"+path.Base(abs))
			}
		}
		for link, target := range cl.links {
			if under(abs, link) && (abs != link || follow || hasGlob(v)) {
				out = append(out, path.Clean(target+strings.TrimPrefix(abs, link)))
			}
		}
	}
	return out
}

// allIn reports whether every path passes test.
func (cl *classifier) allIn(paths []string, test func(string) bool) bool {
	for _, p := range paths {
		if !test(p) {
			return false
		}
	}
	return true
}

// allScratch reports whether every target is in Kyro's scratch folder or is
// exactly a temporary file or folder mktemp made earlier in the same line.
func (cl *classifier) allScratch(targets []arg, sc *scope) bool {
	if len(targets) == 0 || cl.distrust {
		return false // after a link made in the line, a path may lead anywhere
	}
	inScratch := sc.known && cl.pe.inScratch(sc.cwd)
	for _, t := range targets {
		if !t.known && (cl.tempUse(t.word) || inScratch && cl.tempSuffixUse(t.word)) {
			continue
		}
		abs, ok := cl.resolve(t, sc)
		if !ok || !cl.pe.inScratch(abs) {
			return false
		}
	}
	return true
}

func (cl *classifier) find(args []arg, cx *cmdCtx) result {
	sc := cx.sc
	r := result{cat: CatShell, ro: true, secrets: true}
	i := 0
	follows := false // -L or -H: links are followed out of the start folders
	for i < len(args) && args[i].known && (args[i].val == "-H" || args[i].val == "-L" || args[i].val == "-P" || strings.HasPrefix(args[i].val, "-O")) {
		follows = follows || args[i].val == "-L" || args[i].val == "-H"
		i++
	}
	if i < len(args) && args[i].known && args[i].val == "-D" {
		i += 2
	}
	var starts []arg
	for ; i < len(args); i++ {
		a := args[i]
		if a.known && (strings.HasPrefix(a.val, "-") || a.val == "(" || a.val == "!" || a.val == ")" || a.val == ",") {
			break
		}
		starts = append(starts, a)
	}
	if len(starts) == 0 {
		starts = []arg{{val: ".", known: true}}
	}
	deletes, reads := false, false
	for ; i < len(args); i++ {
		a := args[i]
		if !a.known {
			continue
		}
		switch a.val {
		case "-follow":
			follows = true
		case "-delete":
			deletes = true
			r.ro = false
		case "-exec", "-execdir", "-ok", "-okdir":
			r.ro = false
			j := i + 1
			for j < len(args) && !(args[j].known && (args[j].val == ";" || args[j].val == "+")) {
				j++
			}
			inner := args[i+1 : j]
			ir := cl.command(inner, &cmdCtx{src: cx.src, sc: sc})
			if ir.cat == CatDelete {
				deletes = true
			}
			if len(inner) > 0 && inner[0].known && !nonReading[baseName(inner[0].val)] {
				reads = true
			}
			r.cat = stricter(r.cat, ir.cat)
			i = j
		case "-fprint", "-fprint0", "-fls", "-fprintf":
			r.ro = false
			if i+1 < len(args) {
				r.cat = stricter(r.cat, cl.writeCat(args[i+1], sc))
				i++
			}
		}
	}
	if deletes {
		r.cat = stricter(r.cat, CatDelete)
		for _, s := range starts {
			if abs, ok := cl.resolve(s, sc); ok && cl.pe.critical(abs, true) {
				r.cat = CatDisaster
			}
		}
		reach := cl.deleteReach(starts, sc)
		for _, p := range reach {
			if cl.pe.criticalLexical(p, true) {
				r.cat = CatDisaster
			}
		}
		// Every start folder inside Kyro's scratch folder, and no link
		// followed: whatever find meets there is throwaway.
		if r.cat == CatDelete && !follows && !cl.distrust {
			inside := cl.allIn(reach, cl.pe.inScratchReal)
			for _, s := range starts {
				abs, ok := cl.resolve(s, sc)
				if !ok || !cl.pe.inScratch(abs) {
					inside = false
				}
			}
			if inside {
				r.cat = CatShell
			}
		}
	}
	if reads {
		for _, s := range starts {
			if cl.secretArg(s, sc) || cl.holdsSecretArg(s, sc) {
				r.cat = stricter(r.cat, CatSecrets)
			}
		}
	}
	return r
}

// destSplit finds a copy or move destination: -t DIR, or the last of two or
// more operands.
func destSplit(pos []arg, opts []opt) (dest []arg, srcs []arg) {
	if t := optVals(opts, "-t", "--target-directory"); len(t) > 0 {
		return t, pos
	}
	if len(pos) >= 2 {
		return pos[len(pos)-1:], pos[:len(pos)-1]
	}
	return nil, pos
}

func (cl *classifier) mv(args []arg, sc *scope) result {
	pos, opts := positionals(args, "tS", "--target-directory", "--suffix")
	dest, srcs := destSplit(pos, opts)
	r := result{cat: CatShell}
	for _, d := range dest {
		if abs, ok := cl.resolve(d, sc); ok && abs == "/dev/null" {
			r.cat = stricter(r.cat, CatDelete)
			continue
		}
		r.cat = stricter(r.cat, cl.writeCat(d, sc))
	}
	for _, s := range srcs {
		if abs, ok := cl.resolve(s, sc); ok && cl.pe.critical(abs, true) {
			return result{cat: CatDisaster}
		}
		r.cat = stricter(r.cat, cl.writeCat(s, sc))
	}
	// Moving a project file out of the project takes it away from the
	// project, the way rm does, wherever it lands (even /tmp).
	srcInside, destOutside := false, false
	for _, s := range srcs {
		if abs, ok := cl.resolve(s, sc); ok && cl.pe.inside(abs) {
			srcInside = true
		}
	}
	for _, d := range dest {
		if abs, ok := cl.resolve(d, sc); !ok || !cl.pe.inside(abs) {
			destOutside = true
		}
	}
	if srcInside && destOutside {
		r.cat = stricter(r.cat, CatDelete)
	}
	return r
}

func (cl *classifier) cp(args []arg, sc *scope) result {
	pos, opts := positionals(args, "tS", "--target-directory", "--suffix")
	dest, srcs := destSplit(pos, opts)
	r := result{cat: CatShell, secrets: true}
	for _, d := range dest {
		r.cat = stricter(r.cat, cl.writeCat(d, sc))
	}
	if optHas(opts, "-s", "--symbolic-link", "-l", "--link") {
		// Links, not copies: what is written through them later lands where
		// the sources are.
		cl.linked = true
		for _, s := range srcs {
			r.cat = stricter(r.cat, cl.linkTarget(s, sc))
		}
	}
	deep := recursiveRead("cp", args)
	for _, s := range srcs {
		if cl.secretArg(s, sc) || deep && cl.holdsSecretArg(s, sc) {
			r.cat = stricter(r.cat, CatSecrets)
		}
	}
	return r
}

func (cl *classifier) install(args []arg, sc *scope) result {
	pos, opts := positionals(args, "mogtS", "--mode", "--owner", "--group", "--target-directory", "--suffix")
	r := result{cat: CatShell, secrets: true}
	var dest, srcs []arg
	if optHas(opts, "-d", "--directory") {
		dest = pos
	} else {
		dest, srcs = destSplit(pos, opts)
	}
	for _, d := range dest {
		r.cat = stricter(r.cat, cl.writeCat(d, sc))
	}
	for _, s := range srcs {
		if cl.secretArg(s, sc) {
			r.cat = stricter(r.cat, CatSecrets)
		}
	}
	return r
}

func (cl *classifier) ln(args []arg, sc *scope) result {
	pos, opts := positionals(args, "tS", "--target-directory", "--suffix")
	symbolic := optHas(opts, "-s", "--symbolic")
	r := result{cat: CatShell}
	var targets []arg
	linkDir := ""
	switch t := optVals(opts, "-t", "--target-directory"); {
	case len(t) > 0:
		targets = pos
		r.cat = stricter(r.cat, cl.writeCat(t[0], sc))
		if abs, ok := cl.resolve(t[0], sc); ok {
			linkDir = abs
		}
	case len(pos) == 1:
		targets = pos
		if sc.known {
			linkDir = sc.cwd
		}
	case len(pos) >= 2:
		targets = pos[:len(pos)-1]
		link := pos[len(pos)-1]
		r.cat = stricter(r.cat, cl.writeCat(link, sc))
		if abs, ok := cl.resolve(link, sc); ok {
			if fi, err := statPath(abs); err == nil && fi.IsDir() {
				linkDir = abs
			} else {
				linkDir = path.Dir(abs)
			}
		}
	}
	cl.linked = true
	if symbolic && len(targets) == 1 && len(pos) >= 2 && targets[0].known {
		// ln -s TARGET LINK: later paths through LINK lead to TARGET.
		link, t := pos[len(pos)-1], targets[0]
		if la, ok := cl.resolve(link, sc); ok && linkDir != "" {
			if fi, err := statPath(la); err == nil && fi.IsDir() {
				la = path.Join(la, path.Base(cl.pe.canon(t.val)))
			}
			ta := cl.pe.abs(t.val, linkDir)
			if isAbsPath(t.val) || strings.HasPrefix(t.val, "~") {
				ta, _ = cl.resolve(t, sc)
			}
			if cl.links == nil {
				cl.links = map[string]string{}
			}
			cl.links[la] = ta
		}
	}
	for _, t := range targets {
		if !t.known {
			r.cat = stricter(r.cat, CatUnclear) // a link to somewhere nobody can read
			continue
		}
		var abs string
		if symbolic && !isAbsPath(t.val) && !strings.HasPrefix(t.val, "~") {
			if linkDir == "" {
				r.cat = stricter(r.cat, CatUnclear)
				continue
			}
			abs = cl.pe.abs(t.val, linkDir)
		} else if a, ok := cl.resolve(t, sc); ok {
			abs = a
		} else {
			r.cat = stricter(r.cat, CatUnclear)
			continue
		}
		if cl.pe.kyroFile(abs) {
			r.cat = stricter(r.cat, CatKyro)
		}
		if !cl.pe.inside(abs) && !cl.pe.isTemp(abs) && !devSink(abs) || cl.pe.configFile(abs) {
			r.cat = stricter(r.cat, CatSystem)
		}
	}
	return r
}

// linkTarget judges what a new link points at: outside the project and
// the temp folders it lets later writes and deletes reach there; a target
// nobody can read could be anywhere.
func (cl *classifier) linkTarget(t arg, sc *scope) Category {
	abs, ok := cl.resolve(t, sc)
	if !ok {
		return CatUnclear
	}
	if !cl.pe.inside(abs) && !cl.pe.isTemp(abs) && !devSink(abs) || cl.pe.configFile(abs) {
		return CatSystem
	}
	return CatShell
}

func (cl *classifier) sed(args []arg, sc *scope) result {
	inPlace, script := false, false
	for _, a := range args {
		if !a.known {
			continue
		}
		v := a.val
		if v == "--in-place" || strings.HasPrefix(v, "--in-place=") {
			inPlace = true
		}
		if v == "-e" || v == "-f" || v == "--expression" || v == "--file" || strings.HasPrefix(v, "--expression=") || strings.HasPrefix(v, "--file=") {
			script = true
		}
		if len(v) > 1 && v[0] == '-' && v[1] != '-' {
			c := v[1:]
			if i := strings.IndexAny(c, "ef"); i >= 0 {
				script = true
				c = c[:i]
			}
			if strings.ContainsRune(c, 'i') {
				inPlace = true
			}
		}
	}
	r := result{cat: CatShell}
	if !inPlace {
		return r
	}
	pos, _ := positionals(args, "eflsE", "--expression", "--file", "--line-length")
	if !script && len(pos) > 0 {
		pos = pos[1:]
	}
	for _, p := range pos {
		r.cat = stricter(r.cat, cl.writeCat(p, sc))
	}
	return r
}

func diskutil(args []arg) result {
	pos, _ := positionals(args, "")
	verb := strings.ToLower(first(pos))
	switch verb {
	case "erasedisk", "erasevolume", "partitiondisk", "zerodisk", "randomdisk", "secureerase", "reformat", "erase":
		return result{cat: CatDisaster}
	case "apfs", "cs", "ar", "appleraid", "corestorage":
		if len(pos) > 1 && pos[1].known {
			v := strings.ToLower(pos[1].val)
			if strings.HasPrefix(v, "delete") || strings.HasPrefix(v, "erase") {
				return result{cat: CatDisaster}
			}
		}
		return result{cat: CatSystem}
	case "list", "info", "information", "activity", "listfilesystems", "":
		return result{cat: CatShell}
	}
	return result{cat: CatSystem}
}

func (cl *classifier) chperm(args []arg, sc *scope) result {
	recursive, ref, end := false, false, false
	var pos []arg
	for _, a := range args {
		if !end && a.known && len(a.val) > 1 && a.val[0] == '-' {
			v := a.val
			if v == "--" {
				end = true
				continue
			}
			if strings.HasPrefix(v, "--") {
				if v == "--recursive" {
					recursive = true
				}
				if strings.HasPrefix(v, "--reference") {
					ref = true
				}
				continue
			}
			if strings.Trim(v[1:], "cfvRhHLP") == "" {
				if strings.ContainsRune(v[1:], 'R') {
					recursive = true
				}
				continue
			}
			// chmod modes such as -x fall through as operands.
		}
		pos = append(pos, a)
	}
	targets := pos
	if !ref && len(targets) > 0 {
		targets = targets[1:]
	}
	r := result{cat: CatShell}
	if recursive {
		r.cat = CatSystem
	}
	for _, t := range targets {
		abs, ok := cl.resolve(t, sc)
		if !ok {
			r.cat = stricter(r.cat, cl.writeUnknown(t, sc))
			continue
		}
		if recursive && cl.pe.critical(abs, false) {
			return result{cat: CatDisaster}
		}
		if cl.pe.kyroFile(abs) {
			r.cat = stricter(r.cat, CatKyro)
		} else if cl.pe.outsideWrite(abs) || cl.pe.configFile(abs) {
			r.cat = stricter(r.cat, CatSystem)
		}
	}
	return r
}

// assignName is the variable a word assigns, when it starts with a literal
// NAME= (the value may be anything).
func assignName(w *syntax.Word) (string, bool) {
	if w == nil || len(w.Parts) == 0 {
		return "", false
	}
	l, ok := w.Parts[0].(*syntax.Lit)
	if !ok {
		return "", false
	}
	name, _, found := strings.Cut(l.Value, "=")
	if !found || name == "" {
		return "", false
	}
	for i, r := range name {
		if !(r == '_' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || i > 0 && r >= '0' && r <= '9') {
			return "", false
		}
	}
	return name, true
}

// onlyBytecode reports a checkout -- <paths> or restore whose every path
// is Python's compiled cache (a __pycache__ folder, a .pyc or .pyo file):
// the next run writes those again, so putting them back loses nothing.
func onlyBytecode(sub string, rest []arg) bool {
	var paths []arg
	switch sub {
	case "checkout":
		if anyFlag(rest, "fbBm", "--force", "--orphan", "--detach", "--merge") {
			return false
		}
		for i, a := range rest {
			if a.known && a.val == "--" {
				paths = rest[i+1:]
			}
		}
	case "restore":
		if anyFlag(rest, "S", "--staged", "--source") {
			return false
		}
		for _, a := range rest {
			if !a.known || !strings.HasPrefix(a.val, "-") {
				paths = append(paths, a)
			}
		}
	default:
		return false
	}
	if len(paths) == 0 {
		return false
	}
	for _, a := range paths {
		if !a.known || strings.ContainsAny(a.val, "*?[") || strings.HasPrefix(a.val, ":") {
			return false
		}
		clean := path.Clean(strings.ReplaceAll(a.val, `\`, "/"))
		cache := false
		for _, part := range strings.Split(clean, "/") {
			if part == "__pycache__" {
				cache = true
			}
			if part == ".." {
				return false
			}
		}
		if !cache && !strings.HasSuffix(clean, ".pyc") && !strings.HasSuffix(clean, ".pyo") {
			return false
		}
	}
	return true
}

// scratchGit reports a git command that only puts back or removes files in
// a working copy inside Kyro's scratch folder: checkout -- <paths>, restore
// of the files, clean. Nothing that moves a branch or rewrites history is
// counted (a copy of a project with linked worktrees shares the real
// repository's history), nor a repository named some other way (GIT_DIR and
// friends in the line or the environment).
func (cl *classifier) scratchGit(sub string, rest []arg, sc *scope) bool {
	if !sc.known || !cl.pe.inScratch(sc.cwd) || cl.scan == nil || cl.scan.poisoned {
		return false
	}
	for name := range cl.scan.sets {
		if strings.HasPrefix(name, "GIT_") {
			return false
		}
	}
	for _, name := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GIT_OBJECT_DIRECTORY"} {
		if _, set := os.LookupEnv(name); set {
			return false
		}
	}
	for _, a := range rest {
		if !a.known {
			return false
		}
	}
	switch sub {
	case "clean":
		return true
	case "restore":
		return !anyFlag(rest, "S", "--staged")
	case "checkout":
		return anyArg(rest, "--") && !anyFlag(rest, "fbBm", "--force", "--orphan", "--detach", "--merge")
	}
	return false
}

// Git configuration keys that make git run other programs.
var riskyGitKeys = []string{
	"alias.", "pager", "editor", "sshcommand", "fsmonitor", "hookspath", "askpass", "gitproxy",
	"helper", "external", "program", "textconv", "command", "driver", "cmd", "filter.", "proxy",
	"exec", "receivepack", "uploadpack", "include", "difffilter", "smtpserver", "browser", "httpd",
}

// safePagers are pager settings that run nothing but a pager: models pass
// -c core.pager=cat to keep git's output in the reply.
var safePagers = map[string]bool{"": true, "cat": true, "less": true, "less -R": true, "less -FRX": true, "less -FX": true, "more": true, "false": true, "true": true}

func riskyGitConfig(a arg) bool {
	if !a.known {
		return true
	}
	rawKey, rawVal, _ := strings.Cut(a.val, "=")
	key := strings.ToLower(rawKey)
	if (key == "core.pager" || strings.HasPrefix(key, "pager.") && !strings.Contains(key[len("pager."):], ".")) && safePagers[strings.TrimSpace(rawVal)] {
		return false
	}
	for _, k := range riskyGitKeys {
		if strings.Contains(key, k) {
			return true
		}
	}
	return false
}

func (cl *classifier) git(args []arg, cx *cmdCtx) result {
	sc := *cx.sc
	redirected := false // --git-dir and the like: the repository is elsewhere
	var elsewhere []arg // the folders --git-dir and --work-tree name
	i := 0
	for i < len(args) {
		a := args[i]
		if !a.known {
			return result{cat: CatUnclear}
		}
		v := a.val
		switch {
		case v == "-C":
			if i+1 < len(args) {
				if abs, ok := cl.resolve(args[i+1], &sc); ok {
					sc.cwd, sc.known = abs, true
				} else {
					sc.known = false
				}
			}
			i += 2
			continue
		case v == "-c":
			if i+1 < len(args) && riskyGitConfig(args[i+1]) {
				return result{cat: CatUnclear}
			}
			i += 2
			continue
		case strings.HasPrefix(v, "--config-env"):
			_, val, ok := strings.Cut(v, "=")
			if !ok && i+1 < len(args) {
				i++
				val = args[i].val
			}
			if riskyGitConfig(arg{val: val, known: true}) {
				return result{cat: CatUnclear}
			}
			i++
			continue
		case v == "--git-dir" || v == "--work-tree" || v == "--namespace" || v == "--super-prefix":
			redirected = true
			if (v == "--git-dir" || v == "--work-tree") && i+1 < len(args) {
				elsewhere = append(elsewhere, args[i+1])
			}
			i += 2
			continue
		case strings.HasPrefix(v, "--git-dir=") || strings.HasPrefix(v, "--work-tree=") || strings.HasPrefix(v, "--namespace="):
			redirected = true
			if name, val, _ := strings.Cut(v, "="); name != "--namespace" {
				elsewhere = append(elsewhere, arg{val: val, known: true, word: a.word})
			}
			i++
			continue
		case strings.HasPrefix(v, "-"):
			i++
			continue
		}
		break
	}
	if i >= len(args) {
		return result{cat: CatShell, ro: true, secrets: true}
	}
	sub := args[i].val
	rest := args[i+1:]
	r := result{cat: CatShell, secrets: true}
	restVals := vals(rest)
	switch sub {
	case "status", "log", "diff", "show", "shortlog", "describe", "rev-parse", "ls-files", "ls-tree",
		"blame", "annotate", "grep", "cat-file", "show-ref", "for-each-ref", "rev-list", "merge-base",
		"name-rev", "count-objects", "whatchanged", "show-branch", "cherry", "version", "help", "var",
		"check-ignore", "check-attr", "verify-commit", "verify-tag", "range-diff":
		r.ro = !anyFlag(rest, "", "--output", "--open-files-in-pager", "--ext-diff") && !(sub == "grep" && anyFlag(rest, "O"))
		switch sub {
		case "show", "diff", "log", "blame", "annotate", "grep", "cat-file":
			for _, a := range rest {
				if !a.known {
					continue
				}
				cand := a
				if _, p, ok := strings.Cut(a.val, ":"); ok && !strings.Contains(a.val, "://") {
					cand = arg{val: p, known: true}
				}
				if cl.secretArg(a, &sc) || cl.secretArg(cand, &sc) {
					r.cat = CatSecrets
				}
			}
		}
	case "branch":
		r = gitBranch(rest)
	case "remote":
		pos, _ := positionals(rest, "")
		if len(pos) == 0 || contains([]string{"show", "get-url"}, first(pos)) {
			r.ro = true
		}
	case "tag":
		pos, opts := positionals(rest, "mFu", "--contains", "--no-contains", "--merged", "--no-merged", "--points-at", "--sort", "--format", "--message", "--file")
		if !optHas(opts, "-d", "--delete", "-a", "-s", "-m", "-F", "-f", "-u", "--annotate", "--sign", "--force", "--message", "--file") && (len(pos) == 0 || optHas(opts, "-l", "--list")) {
			r.ro = true
		}
	case "stash":
		switch first(skipOpts(rest)) {
		case "list", "show":
			r.ro = true
		case "drop", "clear":
			r.cat = CatDiscard
		}
	case "config":
		switch {
		case anyFlag(rest, "l", "--get", "--get-all", "--get-regexp", "--get-urlmatch", "--list", "--get-color", "--get-colorbool") || contains([]string{"get", "list"}, first(skipOpts(rest))):
			r.ro = true
			for _, v := range restVals {
				// Keys that hold passwords and tokens: credential helpers'
				// settings, http.extraHeader...
				l := strings.ToLower(v)
				if !strings.HasPrefix(l, "-") && (strings.Contains(l, "credential") || strings.Contains(l, "extraheader") || strings.Contains(l, "token") || strings.Contains(l, "password")) {
					r.cat, r.ro = CatSecrets, false
				}
			}
		case anyFlag(rest, "", "--global", "--system", "--file", "--worktree", "--blob") || anyFlag(rest, "fe", "--edit"):
			r.cat = CatSystem
		default:
			// A key that makes git run a program (core.fsmonitor,
			// core.hooksPath, alias.*...) changes what git does from then on.
			pos, _ := positionals(rest, "t", "--type", "--default", "--comment", "--value")
			if len(pos) > 0 && pos[0].known && contains([]string{"set", "add", "replace-all", "unset", "unset-all", "rename-section", "remove-section"}, pos[0].val) {
				pos = pos[1:]
			}
			if len(pos) > 0 {
				val := ""
				if len(pos) > 1 && pos[1].known {
					val = pos[1].val
				}
				if !pos[0].known || riskyGitConfig(arg{val: pos[0].val + "=" + val, known: true}) {
					r.cat = CatSystem
				}
			}
		}
	case "push":
		r.cat = gitPush(rest)
	case "reset":
		if anyArg(rest, "--hard") {
			r.cat = CatDiscard
		}
	case "checkout":
		r.cat = cl.gitCheckout(rest, &sc)
	case "restore":
		staged := anyFlag(rest, "S", "--staged")
		worktree := anyFlag(rest, "W", "--worktree")
		if !staged || worktree {
			r.cat = CatDiscard
		}
	case "switch":
		if anyFlag(rest, "f", "--discard-changes", "--force") {
			r.cat = CatDiscard
		}
	case "clean":
		if !anyFlag(rest, "n", "--dry-run") {
			r.cat = CatDelete
		}
	case "rebase", "filter-branch", "filter-repo":
		r.cat = CatDiscard
	case "commit":
		if anyArg(rest, "--amend") {
			r.cat = CatDiscard
		}
	case "rm":
		if !anyFlag(rest, "n", "--cached", "--dry-run") {
			r.cat = CatDelete
		}
	case "reflog":
		switch first(rest) {
		case "expire", "delete", "drop":
			r.cat = CatDiscard
		default:
			r.ro = true
		}
	case "gc":
		for _, v := range restVals {
			if v == "--prune=now" || v == "--prune=all" {
				r.cat = CatDiscard
			}
		}
	case "worktree":
		switch first(rest) {
		case "remove":
			r.cat = CatDelete
			if anyFlag(rest[1:], "f", "--force") {
				r.cat = CatDiscard
			}
		case "list":
			r.ro = true
		}
	case "update-ref":
		if anyFlag(rest, "d", "--delete") {
			r.cat = CatDiscard
		}
	case "send-email", "request-pull":
		r.cat = CatLeave
	case "svn":
		if contains(restVals, "dcommit") {
			r.cat = CatLeave
		}
	case "lfs":
		if first(rest) == "push" {
			r.cat = CatLeave
		}
	case "credential", "credential-store", "credential-cache", "credential-osxkeychain", "credential-manager":
		if contains(restVals, "fill") || contains(restVals, "get") {
			r.cat = CatSecrets
		}
	}
	if !r.ro && gitWrites(sub) {
		// It writes the repository it runs in (-C, --git-dir, --work-tree):
		// one outside the project is someone else's.
		r.cat = stricter(r.cat, cl.writeCat(arg{val: ".", known: true}, &sc))
		for _, e := range elsewhere {
			r.cat = stricter(r.cat, cl.writeCat(e, &sc))
		}
	}
	for _, d := range cl.gitDests(sub, rest) {
		r.cat = stricter(r.cat, cl.writeCat(d, &sc))
	}
	if sub == "clone" || sub == "submodule" || sub == "fetch" || sub == "pull" {
		_, opts := positionals(rest, "uc", "--upload-pack", "--config")
		for _, o := range opts {
			if o.name == "-u" || o.name == "--upload-pack" {
				r.cat = stricter(r.cat, CatUnclear) // runs a program of its choosing
			}
			if (o.name == "-c" || o.name == "--config") && riskyGitConfig(o.val) {
				r.cat = stricter(r.cat, CatUnclear)
			}
		}
	}
	if (r.cat == CatDiscard || r.cat == CatDelete) && !redirected && cl.scratchGit(sub, rest, &sc) {
		r.cat = CatShell // a throwaway copy in Kyro's scratch folder
	}
	if r.cat == CatDiscard && !redirected && onlyBytecode(sub, rest) {
		r.cat = CatShell // compiled caches the next run writes again
	}
	return r
}

// gitWrites reports a git command that changes the repository it runs in
// (its work tree or .git), unless it is read-only.
func gitWrites(sub string) bool {
	switch sub {
	case "push", "ls-remote", "send-email", "request-pull", "help", "version", "credential", "archive", "bundle", "format-patch",
		"clone", "init":
		return false // these write elsewhere, or nowhere here (see gitDests)
	}
	return true
}

// gitDests are the paths a git command writes besides its repository:
// clone's and init's new folder, a new worktree, archive's and bundle's
// file, format-patch's folder, --output.
func (cl *classifier) gitDests(sub string, rest []arg) []arg {
	var out []arg
	for _, a := range rest {
		if a.known && strings.HasPrefix(a.val, "--output=") {
			out = append(out, arg{val: strings.TrimPrefix(a.val, "--output="), known: true, word: a.word})
		}
		if a.known && strings.HasPrefix(a.val, "--separate-git-dir=") {
			out = append(out, arg{val: strings.TrimPrefix(a.val, "--separate-git-dir="), known: true, word: a.word})
		}
	}
	switch sub {
	case "clone":
		pos, opts := positionals(rest, "bocju", "--branch", "--origin", "--config", "--depth", "--reference", "--reference-if-able",
			"--separate-git-dir", "--upload-pack", "--template", "--jobs", "--filter", "--server-option", "--shallow-since",
			"--shallow-exclude", "--bundle-uri", "--ref-format")
		out = append(out, optVals(opts, "--separate-git-dir")...)
		switch {
		case len(pos) >= 2:
			out = append(out, pos[1])
		case len(pos) == 1 && pos[0].known:
			name := strings.TrimSuffix(strings.TrimRight(pos[0].val, "/"), ".git")
			if i := strings.LastIndexAny(name, "/:"); i >= 0 {
				name = name[i+1:]
			}
			if name == "" || name == "." || name == ".." {
				name = "."
			}
			out = append(out, arg{val: name, known: true})
		case len(pos) == 1:
			out = append(out, arg{}) // a folder named after an address nobody can read
		}
	case "init":
		pos, opts := positionals(rest, "b", "--template", "--separate-git-dir", "--initial-branch", "--object-format", "--ref-format", "--shared")
		out = append(out, optVals(opts, "--separate-git-dir")...)
		if len(pos) > 0 {
			out = append(out, pos[0])
		} else {
			out = append(out, arg{val: ".", known: true})
		}
	case "worktree":
		if first(rest) == "add" {
			if pos, _ := positionals(rest[1:], "bB", "--reason"); len(pos) > 0 {
				out = append(out, pos[0])
			}
		}
	case "submodule":
		if first(skipOpts(rest)) == "add" {
			pos, _ := positionals(skipOpts(rest)[1:], "b", "--branch", "--name", "--reference", "--depth")
			if len(pos) >= 2 {
				out = append(out, pos[1])
			}
		}
	case "archive":
		_, opts := positionals(rest, "o", "--output", "--format", "--prefix", "--remote", "--exec")
		out = append(out, optVals(opts, "-o", "--output")...)
	case "bundle":
		if pos, _ := positionals(rest, ""); len(pos) >= 2 && first(pos) == "create" {
			out = append(out, pos[1])
		}
	case "format-patch":
		_, opts := positionals(rest, "ov", "--output-directory", "--reroll-count", "--subject-prefix", "--in-reply-to", "--to", "--cc", "--from")
		if d := optVals(opts, "-o", "--output-directory"); len(d) > 0 {
			out = append(out, d...)
		} else if !anyFlag(rest, "", "--stdout") {
			out = append(out, arg{val: ".", known: true})
		}
	}
	return out
}

func gitBranch(rest []arg) result {
	r := result{cat: CatShell, secrets: true}
	del, force, list, other := false, false, false, false
	var pos []arg
	for i := 0; i < len(rest); i++ {
		a := rest[i]
		if !a.known {
			pos = append(pos, a)
			continue
		}
		v := a.val
		switch {
		case v == "-D":
			del, force = true, true
		case v == "--delete":
			del = true
		case v == "--force":
			force = true
		case v == "--list":
			list = true
		case contains([]string{"--contains", "--no-contains", "--merged", "--no-merged", "--points-at", "--sort", "--format"}, v):
			i++
		case contains([]string{"-m", "-M", "-c", "-C", "--move", "--copy", "-u", "--set-upstream-to", "--unset-upstream", "--edit-description", "--track", "-t"}, v) || strings.HasPrefix(v, "--set-upstream-to="):
			other = true
		case strings.HasPrefix(v, "--"):
		case strings.HasPrefix(v, "-"):
			c := v[1:]
			if strings.ContainsRune(c, 'D') {
				del, force = true, true
			}
			if strings.ContainsRune(c, 'd') {
				del = true
			}
			if strings.ContainsRune(c, 'f') {
				force = true
			}
			if strings.ContainsRune(c, 'l') {
				list = true
			}
			if strings.ContainsAny(c, "mMcCu") {
				other = true
			}
		default:
			pos = append(pos, a)
		}
	}
	switch {
	case del && force:
		r.cat = CatDiscard
	case del || other || len(pos) > 0 && !list:
	default:
		r.ro = true
	}
	return r
}

func gitPush(rest []arg) Category {
	dry, force := false, false
	for i := 0; i < len(rest); i++ {
		a := rest[i]
		if !a.known {
			continue
		}
		v := a.val
		switch {
		case v == "--dry-run":
			dry = true
		case v == "--force" || strings.HasPrefix(v, "--force-with-lease") || v == "--force-if-includes" ||
			v == "--delete" || v == "--mirror" || v == "--prune":
			force = true
		case v == "-o" || v == "--push-option" || v == "--repo" || v == "--receive-pack" || v == "--exec":
			i++
		case strings.HasPrefix(v, "--"):
		case strings.HasPrefix(v, "-") && len(v) > 1:
			c := v[1:]
			if j := strings.IndexByte(c, 'o'); j >= 0 {
				c = c[:j]
			}
			if strings.ContainsRune(c, 'n') {
				dry = true
			}
			if strings.ContainsAny(c, "fd") {
				force = true
			}
		case strings.HasPrefix(v, "+") || strings.HasPrefix(v, ":"):
			force = true
		}
	}
	switch {
	case dry:
		return CatShell
	case force:
		return CatDiscard
	}
	return CatLeave
}

func (cl *classifier) gitCheckout(rest []arg, sc *scope) Category {
	newBranch := false
	for i, a := range rest {
		if !a.known {
			continue
		}
		v := a.val
		switch {
		case v == "--":
			if i+1 < len(rest) {
				return CatDiscard
			}
		case v == "-f" || v == "--force":
			return CatDiscard
		case v == "-b" || v == "-B" || v == "--orphan" || v == "--detach":
			newBranch = true
		case v == "." || v == ":/" || v == "./":
			return CatDiscard
		}
	}
	if newBranch {
		return CatShell
	}
	pos, _ := positionals(rest, "bB", "--orphan", "--conflict")
	for _, p := range pos {
		if abs, ok := cl.resolve(p, sc); ok && p.val != "" && !strings.Contains(p.val, "~") {
			if _, err := lstatPath(abs); err == nil {
				return CatDiscard // a path: its changes are overwritten
			}
		}
	}
	return CatShell
}

func (cl *classifier) recordDownload(a arg, sc *scope) {
	if abs, ok := cl.resolve(a, sc); ok && !devSink(abs) {
		cl.downloads[abs] = true
	}
}

// stdoutTargets lists files the statement's standard output goes to.
func (cl *classifier) stdoutTargets(cx *cmdCtx) []arg {
	if cx.st == nil {
		return nil
	}
	var out []arg
	cfg := cl.cfg(cx.sc)
	for _, r := range cx.st.Redirs {
		if (r.Op == rdrOutOp || r.Op == appOutOp || r.Op == rdrClobOp || r.Op == rdrAllOp) && (r.N == nil || r.N.Value == "1") {
			if a := wordArg(cfg, r.Word); a.known {
				out = append(out, a)
			}
		}
	}
	return out
}

func urlBase(u string) string {
	if i := strings.Index(u, "://"); i >= 0 {
		u = u[i+3:]
	}
	u, _, _ = strings.Cut(u, "?")
	u, _, _ = strings.Cut(u, "#")
	if i := strings.IndexByte(u, '/'); i < 0 {
		return ""
	}
	return path.Base(u)
}

func (cl *classifier) curl(args []arg, cx *cmdCtx) result {
	sc := cx.sc
	r := result{cat: CatShell}
	pos, opts := positionals(args, "AbCcDdEeFHKmoPQrTtUuwXxYyz",
		"--data", "--data-ascii", "--data-binary", "--data-raw", "--data-urlencode", "--json", "--form",
		"--form-string", "--upload-file", "--request", "--output", "--header", "--user", "--user-agent",
		"--referer", "--cookie", "--cookie-jar", "--proxy", "--config", "--write-out", "--max-time",
		"--connect-timeout", "--retry", "--range", "--cert", "--key", "--cacert", "--capath", "--output-dir",
		"--dump-header", "--url", "--resolve", "--connect-to", "--limit-rate", "--max-filesize", "--interface",
		"--unix-socket", "--proxy-user", "--oauth2-bearer", "--continue-at", "--quote", "--time-cond",
		"--mail-from", "--mail-rcpt", "--mail-auth", "--variable", "--proxy-header", "--request-target")
	outDir := ""
	remoteName := false
	var urls []arg
	urls = append(urls, pos...)
	for _, o := range opts {
		switch o.name {
		case "-d", "-F", "-T", "--json", "--form", "--form-string", "--upload-file", "--mail-rcpt", "--mail-from", "-K", "--config":
			r.cat = stricter(r.cat, CatLeave)
		case "-X", "--request":
			m := strings.ToUpper(o.val.val)
			if !o.val.known || m != "GET" && m != "HEAD" && m != "OPTIONS" {
				r.cat = stricter(r.cat, CatLeave)
			}
		case "-o", "--output":
			r.cat = stricter(r.cat, cl.writeCat(o.val, sc))
			cl.recordDownload(o.val, sc)
		case "-D", "--dump-header", "-c", "--cookie-jar":
			if o.val.val != "-" {
				r.cat = stricter(r.cat, cl.writeCat(o.val, sc))
			}
		case "--output-dir":
			outDir = o.val.val
			r.cat = stricter(r.cat, cl.writeCat(o.val, sc))
		case "-O", "--remote-name", "--remote-name-all":
			remoteName = true
		case "--url":
			urls = append(urls, o.val)
		default:
			if strings.HasPrefix(o.name, "--data") {
				r.cat = stricter(r.cat, CatLeave)
			}
		}
	}
	if remoteName {
		for _, u := range urls {
			if b := urlBase(u.val); u.known && b != "" && b != "." && b != "/" {
				p := b
				if outDir != "" {
					p = path.Join(outDir, b)
				}
				cl.recordDownload(arg{val: p, known: true}, sc)
			}
		}
	}
	for _, t := range cl.stdoutTargets(cx) {
		cl.recordDownload(t, sc)
	}
	return r
}

func (cl *classifier) wget(args []arg, cx *cmdCtx) result {
	sc := cx.sc
	r := result{cat: CatShell}
	pos, opts := positionals(args, "OoaPiUeTtwlQARDXIB",
		"--output-document", "--output-file", "--append-output", "--directory-prefix", "--input-file",
		"--user-agent", "--execute", "--timeout", "--tries", "--wait", "--level", "--quota", "--accept",
		"--reject", "--domains", "--post-data", "--post-file", "--method", "--body-data", "--body-file",
		"--header", "--user", "--password", "--http-user", "--http-password", "--load-cookies",
		"--save-cookies", "--referer", "--base", "--ca-certificate", "--certificate", "--private-key",
		"--config", "--limit-rate", "--bind-address")
	dir := ""
	explicit := false
	for _, o := range opts {
		switch o.name {
		case "--post-data", "--post-file", "--body-data", "--body-file":
			r.cat = stricter(r.cat, CatLeave)
		case "--method":
			m := strings.ToUpper(o.val.val)
			if !o.val.known || m != "GET" && m != "HEAD" && m != "OPTIONS" {
				r.cat = stricter(r.cat, CatLeave)
			}
		case "-e", "--execute":
			lv := strings.ToLower(o.val.val)
			if !o.val.known || strings.Contains(lv, "post") || strings.Contains(lv, "method") || strings.Contains(lv, "body") {
				r.cat = stricter(r.cat, CatLeave)
			}
		case "-O", "--output-document":
			explicit = true
			if o.val.val != "-" {
				r.cat = stricter(r.cat, cl.writeCat(o.val, sc))
				cl.recordDownload(o.val, sc)
			}
		case "-o", "-a", "--output-file", "--append-output", "--save-cookies":
			r.cat = stricter(r.cat, cl.writeCat(o.val, sc))
		case "-P", "--directory-prefix":
			dir = o.val.val
			r.cat = stricter(r.cat, cl.writeCat(o.val, sc))
		}
	}
	if !explicit {
		for _, u := range pos {
			if b := urlBase(u.val); u.known && b != "" && b != "." && b != "/" {
				p := b
				if dir != "" {
					p = path.Join(dir, b)
				}
				cl.recordDownload(arg{val: p, known: true}, sc)
			}
		}
	}
	for _, t := range cl.stdoutTargets(cx) {
		cl.recordDownload(t, sc)
	}
	return r
}

func (cl *classifier) scp(args []arg, sc *scope) result {
	r := result{cat: CatLeave}
	pos, _ := positionals(args, "cFiJloPSDX")
	if len(pos) >= 2 {
		dest := pos[len(pos)-1]
		if !dest.known || !remoteSpec(dest.val) {
			r.cat = stricter(r.cat, cl.writeCat(dest, sc))
		}
	}
	return r
}

func (cl *classifier) rsync(args []arg, sc *scope) result {
	pos, opts := positionals(args, "efTBM",
		"--rsh", "--exclude", "--include", "--filter", "--exclude-from", "--include-from", "--files-from",
		"--password-file", "--log-file", "--temp-dir", "--partial-dir", "--backup-dir", "--suffix", "--chmod",
		"--chown", "--rsync-path", "--port", "--timeout", "--bwlimit", "--max-size", "--min-size",
		"--compare-dest", "--copy-dest", "--link-dest", "--out-format", "--info", "--debug", "--remote-option",
		"--usermap", "--groupmap", "--iconv")
	r := result{cat: CatShell}
	deletes := false
	for _, o := range opts {
		if strings.HasPrefix(o.name, "--del") || o.name == "--remove-source-files" {
			deletes = true
		}
	}
	if deletes {
		r.cat = CatDelete
	}
	for _, p := range pos {
		if p.known && (remoteSpec(p.val) || strings.HasPrefix(p.val, "rsync://")) {
			r.cat = stricter(r.cat, CatLeave)
		}
	}
	if len(pos) >= 2 {
		dest := pos[len(pos)-1]
		if !dest.known || !remoteSpec(dest.val) && !strings.HasPrefix(dest.val, "rsync://") {
			r.cat = stricter(r.cat, cl.writeCat(dest, sc))
			if abs, ok := cl.resolve(dest, sc); ok && deletes && cl.pe.critical(abs, true) {
				r.cat = CatDisaster
			}
		}
	}
	return r
}

func httpie(args []arg) result {
	r := result{cat: CatShell}
	if anyFlag(args, "f", "--form", "--multipart", "--raw") {
		r.cat = CatLeave
	}
	pos, _ := positionals(args, "aAbo", "--auth", "--auth-type", "--output", "--session", "--verify", "--cert", "--cert-key")
	for i, p := range pos {
		if !p.known {
			continue
		}
		v := p.val
		if i == 0 && contains([]string{"POST", "PUT", "PATCH", "DELETE"}, strings.ToUpper(v)) && strings.ToUpper(v) == v {
			r.cat = CatLeave
		}
		if i > 0 && (strings.Contains(v, ":=") || strings.Contains(v, "=") && !strings.Contains(v, "==") || strings.Contains(v, "@") && !strings.Contains(v, "://")) {
			r.cat = CatLeave
		}
	}
	return r
}

var ghWrites = map[string][]string{
	"pr":        {"create", "merge", "close", "reopen", "edit", "comment", "review", "ready", "lock", "unlock", "update-branch", "revert"},
	"issue":     {"create", "close", "reopen", "edit", "comment", "delete", "transfer", "lock", "unlock", "pin", "unpin", "develop"},
	"release":   {"create", "delete", "edit", "upload", "delete-asset"},
	"repo":      {"create", "delete", "edit", "fork", "rename", "archive", "unarchive", "sync", "deploy-key", "autolink"},
	"gist":      {"create", "edit", "delete", "rename"},
	"workflow":  {"run", "enable", "disable"},
	"run":       {"rerun", "cancel", "delete"},
	"secret":    {"set", "delete", "remove"},
	"variable":  {"set", "delete"},
	"label":     {"create", "edit", "delete", "clone"},
	"ssh-key":   {"add", "delete"},
	"gpg-key":   {"add", "delete"},
	"codespace": {"create", "delete", "edit", "stop", "rebuild", "ports", "cp", "ssh"},
	"cache":     {"delete"},
	"project":   {"create", "delete", "edit", "close", "copy", "field-create", "field-delete", "item-add", "item-archive", "item-create", "item-delete", "item-edit", "link", "unlink", "mark-template"},
}

func gh(args []arg) result {
	r := result{cat: CatShell}
	_, rest := leading(args, "R", "--repo")
	if len(rest) == 0 {
		return r
	}
	sub := first(rest)
	verb := ""
	if len(rest) > 1 && rest[1].known && !strings.HasPrefix(rest[1].val, "-") {
		verb = rest[1].val
	}
	switch sub {
	case "api":
		_, opts := positionals(rest[1:], "XfFHpq", "--method", "--field", "--raw-field", "--header", "--input", "--jq", "--template", "--preview", "--cache", "--hostname")
		method := ""
		for _, m := range optVals(opts, "-X", "--method") {
			method = strings.ToUpper(m.val)
		}
		fields := optHas(opts, "-f", "-F", "--field", "--raw-field", "--input")
		if method != "" && method != "GET" && method != "HEAD" || method == "" && fields {
			r.cat = CatLeave
		}
	case "auth":
		switch verb {
		case "token":
			r.cat = CatSecrets
		case "status":
			if anyFlag(rest, "t", "--show-token") {
				r.cat = CatSecrets
			}
		case "login", "logout", "refresh", "setup-git", "switch":
			r.cat = CatSystem
		}
	case "extension", "ext", "extensions":
		if contains([]string{"install", "remove", "upgrade"}, verb) {
			r.cat = CatSystem
		}
	default:
		if contains(ghWrites[sub], verb) {
			r.cat = CatLeave
		}
	}
	return r
}

func docker(args []arg) result {
	_, rest := leading(args, "Hcl", "--host", "--context", "--config", "--log-level", "--tlscacert", "--tlscert", "--tlskey")
	r := result{cat: CatShell, secrets: false}
	sub := first(rest)
	var tail []arg
	if len(rest) > 0 {
		tail = rest[1:]
	}
	switch sub {
	case "rm", "rmi":
		r.cat = CatDelete
	case "stop", "kill", "restart", "pause":
		r.cat = CatStop
	case "push":
		r.cat = CatLeave
	case "compose":
		return compose(tail)
	case "build":
		if anyFlag(tail, "", "--push") {
			r.cat = CatLeave
		}
	case "container", "image", "volume", "network", "system", "builder", "buildx", "plugin", "secret",
		"config", "service", "stack", "node", "swarm", "manifest", "trust", "context":
		verb := first(skipOpts(tail))
		switch {
		case contains([]string{"rm", "remove", "prune", "rmi"}, verb):
			r.cat = CatDelete
		case sub == "container" && contains([]string{"stop", "kill", "restart", "pause"}, verb):
			r.cat = CatStop
		case verb == "push" || sub == "stack" && verb == "deploy" || sub == "service" && contains([]string{"create", "update", "scale", "rollback"}, verb):
			r.cat = CatLeave
		case sub == "buildx" && contains([]string{"build", "bake"}, verb) && anyFlag(tail, "", "--push"):
			r.cat = CatLeave
		}
	}
	return r
}

func compose(args []arg) result {
	_, rest := leading(args, "fp", "--file", "--project-name", "--profile", "--env-file", "--project-directory", "--ansi", "--progress", "--parallel")
	r := result{cat: CatShell}
	verb := first(rest)
	var tail []arg
	if len(rest) > 0 {
		tail = rest[1:]
	}
	switch verb {
	case "down":
		r.cat = CatStop
		if anyFlag(tail, "v", "--volumes", "--rmi") {
			r.cat = CatDelete
		}
	case "rm":
		r.cat = CatDelete
	case "stop", "kill", "restart", "pause":
		r.cat = CatStop
	case "push":
		r.cat = CatLeave
	}
	return r
}

func kubectl(args []arg) result {
	pos, _ := positionals(args, "nsl", "--namespace", "--context", "--cluster", "--kubeconfig", "--server", "--user", "--token", "--selector", "--output")
	switch first(pos) {
	case "apply", "delete", "rollout", "create", "replace", "patch", "scale", "edit", "drain", "cordon",
		"uncordon", "taint", "label", "annotate", "set", "expose", "run", "exec", "cp", "autoscale",
		"certificate", "debug", "attach":
		return result{cat: CatLeave}
	}
	return result{cat: CatShell}
}

func terraform(args []arg) result {
	pos, _ := positionals(args, "")
	for i, p := range pos {
		switch p.val {
		case "apply", "destroy", "import", "taint", "untaint", "force-unlock":
			return result{cat: CatLeave}
		case "state":
			if i+1 < len(pos) && contains([]string{"rm", "mv", "push", "replace-provider"}, pos[i+1].val) {
				return result{cat: CatLeave}
			}
		}
	}
	return result{cat: CatShell}
}

var jsBuiltins = set(
	"add", "install", "i", "remove", "rm", "un", "uninstall", "update", "up", "upgrade", "outdated",
	"list", "ls", "why", "info", "view", "link", "unlink", "init", "create", "run", "exec", "dlx", "x",
	"test", "t", "build", "start", "audit", "cache", "config", "store", "patch", "patch-commit", "prune",
	"rebuild", "dedupe", "import", "licenses", "pack", "publish", "version", "workspace", "workspaces",
	"global", "bin", "root", "env", "help", "set", "plugin", "constraints", "node", "npm", "explain",
	"fetch", "setup", "server", "ci", "install-test", "it", "pm", "upgrade-interactive", "repl",
	"recursive", "-r", "why", "doctor", "unplug", "dedupe", "self-update", "completion", "login", "logout",
)

func jsPkg(base string, args []arg) result {
	r := result{cat: CatShell}
	if base == "npx" || base == "bunx" {
		return r
	}
	global := anyFlag(args, "g", "--global") || contains(vals(args), "--location=global")
	pos, _ := positionals(args, "wC", "--prefix", "--workspace", "--filter", "--cwd", "--dir", "--registry", "--tag", "--otp", "--access", "--loglevel", "--userconfig")
	sub := strings.ToLower(first(pos))
	next := ""
	if len(pos) > 1 && pos[1].known {
		next = strings.ToLower(pos[1].val)
	}
	if base == "yarn" && sub == "global" {
		if contains([]string{"add", "remove", "upgrade", "upgrade-interactive"}, next) {
			return result{cat: CatSystem}
		}
		return r
	}
	deployish := func(s string) bool {
		return strings.Contains(s, "deploy") || strings.Contains(s, "publish")
	}
	switch {
	case sub == "publish" || sub == "unpublish" || sub == "deprecate" || sub == "dist-tag" || sub == "owner":
		return result{cat: CatLeave}
	case sub == "npm" && next == "publish":
		return result{cat: CatLeave}
	case sub == "run" || sub == "run-script" || sub == "rum" || sub == "urn":
		if deployish(next) {
			return result{cat: CatLeave}
		}
	case base == "pnpm" && sub == "deploy":
		// pnpm's own deploy copies a package into a local folder.
	case base != "npm" && sub != "" && !jsBuiltins[sub]:
		if deployish(sub) {
			return result{cat: CatLeave}
		}
	}
	if global && !contains([]string{"ls", "list", "ll", "la", "root", "prefix", "outdated", "view", "info", "show", "bin", "doctor", "explain", "why", "search", "help"}, sub) {
		return result{cat: CatSystem}
	}
	return r
}

func pip(args []arg) result {
	pos, _ := positionals(args, "rcetif", "--requirement", "--constraint", "--editable", "--target", "--prefix", "--root", "--index-url", "--extra-index-url", "--find-links", "--python", "--src", "--upgrade-strategy", "--platform")
	switch first(pos) {
	case "install", "uninstall":
		return result{cat: CatSystem}
	}
	return result{cat: CatShell}
}

func uv(args []arg) result {
	pos, _ := positionals(args, "")
	switch first(pos) {
	case "publish":
		return result{cat: CatLeave}
	case "pip":
		if len(pos) > 1 && (pos[1].val == "install" || pos[1].val == "uninstall") && anyArg(args, "--system") {
			return result{cat: CatSystem}
		}
	case "tool":
		if len(pos) > 1 && contains([]string{"install", "uninstall", "upgrade"}, pos[1].val) {
			return result{cat: CatSystem}
		}
	}
	return result{cat: CatShell}
}

func goCmd(args []arg) result {
	pos, _ := positionals(args, "C")
	switch first(pos) {
	case "version":
		return result{cat: CatShell, ro: true}
	case "env":
		return result{cat: CatShell, ro: !anyFlag(args, "wu")}
	}
	return result{cat: CatShell}
}

func brew(args []arg) result {
	pos, _ := positionals(args, "")
	switch first(pos) {
	case "install", "reinstall", "uninstall", "remove", "rm", "upgrade", "update", "tap", "untap", "link",
		"unlink", "cleanup", "autoremove", "pin", "unpin", "postinstall", "migrate", "bundle", "switch",
		"developer", "analytics", "ln":
		return result{cat: CatSystem}
	case "services":
		if len(pos) > 1 {
			switch pos[1].val {
			case "stop", "restart", "kill":
				return result{cat: CatStop}
			case "start", "run", "cleanup":
				return result{cat: CatSystem}
			}
		}
	}
	return result{cat: CatShell}
}

func pacman(base string, args []arg) result {
	if base != "pacman" && len(args) == 0 {
		return result{cat: CatSystem}
	}
	for _, a := range args {
		if !a.known || !strings.HasPrefix(a.val, "-") {
			continue
		}
		v := a.val
		if strings.HasPrefix(v, "--") {
			if contains([]string{"--sync", "--remove", "--upgrade", "--database"}, v) {
				return result{cat: CatSystem}
			}
			continue
		}
		ops := v[1:]
		switch ops[0] {
		case 'S':
			if strings.ContainsAny(ops[1:], "yuc") || !strings.ContainsAny(ops[1:], "silgp") {
				return result{cat: CatSystem}
			}
		case 'R', 'U', 'D':
			return result{cat: CatSystem}
		}
	}
	return result{cat: CatShell}
}

func rpm(args []arg) result {
	for _, a := range args {
		if !a.known {
			continue
		}
		v := a.val
		if contains([]string{"--install", "--upgrade", "--freshen", "--erase", "--import", "--rebuilddb", "--initdb", "--reinstall"}, v) {
			return result{cat: CatSystem}
		}
		if len(v) > 1 && v[0] == '-' && v[1] != '-' && strings.ContainsAny(v[1:2], "iUFe") {
			return result{cat: CatSystem}
		}
	}
	return result{cat: CatShell}
}

var pkgVerbs = map[string][]string{
	"apt":      {"install", "remove", "purge", "upgrade", "full-upgrade", "dist-upgrade", "autoremove", "autopurge", "update", "reinstall", "build-dep", "satisfy", "autoclean", "clean", "edit-sources"},
	"apt-get":  {"install", "remove", "purge", "upgrade", "dist-upgrade", "autoremove", "autopurge", "update", "reinstall", "build-dep", "satisfy", "autoclean", "clean", "dselect-upgrade"},
	"aptitude": {"install", "remove", "purge", "upgrade", "safe-upgrade", "full-upgrade", "update", "reinstall", "markauto", "unmarkauto", "hold", "unhold"},
	"dnf":      {"install", "remove", "erase", "upgrade", "update", "downgrade", "reinstall", "autoremove", "distro-sync", "swap", "groupinstall", "groupremove", "groupupdate", "group", "module", "makecache", "clean", "config-manager", "copr", "in", "rm", "up"},
	"yum":      {"install", "remove", "erase", "upgrade", "update", "downgrade", "reinstall", "autoremove", "distro-sync", "swap", "groupinstall", "groupremove", "groupupdate", "group", "makecache", "clean", "localinstall"},
	"microdnf": {"install", "remove", "upgrade", "update", "reinstall", "clean", "makecache"},
	"zypper":   {"install", "in", "remove", "rm", "update", "up", "dist-upgrade", "dup", "patch", "refresh", "ref", "addrepo", "ar", "removerepo", "rr", "modifyrepo", "mr", "clean"},
	"apk":      {"add", "del", "upgrade", "update", "fix", "cache"},
	"snap":     {"install", "remove", "refresh", "revert", "enable", "disable", "connect", "disconnect", "set", "unset", "alias", "unalias"},
	"flatpak":  {"install", "uninstall", "update", "remote-add", "remote-delete", "remote-modify", "repair", "override"},
	"port":     {"install", "uninstall", "upgrade", "selfupdate", "sync", "activate", "deactivate", "clean", "load", "unload"},
	"pkg":      {"install", "add", "delete", "remove", "upgrade", "update", "autoremove", "clean", "lock", "unlock"},
	"pkgin":    {"install", "in", "remove", "rm", "upgrade", "update", "full-upgrade", "autoremove"},
	"mas":      {"install", "uninstall", "upgrade", "purchase", "lucky"},
}

func pkgVerbList(base string) []string { return pkgVerbs[base] }

func printenv(args []arg) result {
	pos, _ := positionals(args, "")
	if len(pos) == 0 {
		return result{cat: CatSecrets}
	}
	for _, p := range pos {
		u := strings.ToUpper(p.val)
		for _, s := range []string{"KEY", "TOKEN", "SECRET", "PASSWORD", "PASSWD", "CREDENTIAL", "AUTH", "PRIVATE"} {
			if !p.known || strings.Contains(u, s) {
				return result{cat: CatSecrets}
			}
		}
	}
	return result{cat: CatShell}
}

var (
	systemctlStop = set("stop", "restart", "disable", "kill", "reload", "mask", "try-restart", "reload-or-restart",
		"try-reload-or-restart", "force-reload", "condrestart", "isolate", "poweroff", "reboot", "halt", "suspend",
		"hibernate", "hybrid-sleep", "suspend-then-hibernate", "kexec", "emergency", "rescue", "default", "exit",
		"soft-reboot", "daemon-reexec", "freeze", "clean")
	systemctlSystem = set("start", "enable", "unmask", "daemon-reload", "link", "preset", "preset-all", "revert",
		"edit", "set-property", "set-default", "reenable", "add-wants", "add-requires", "import-environment",
		"set-environment", "unset-environment", "thaw", "bind", "mount-image", "reset-failed")
)

func systemctl(args []arg) result {
	pos, _ := positionals(args, "HMtspno", "--host", "--machine", "--type", "--signal", "--property", "--lines", "--output", "--root", "--state", "--kill-whom")
	verb := first(pos)
	switch {
	case systemctlStop[verb]:
		return result{cat: CatStop}
	case systemctlSystem[verb]:
		return result{cat: CatSystem}
	}
	return result{cat: CatShell}
}

func service(args []arg) result {
	pos, _ := positionals(args, "")
	if len(pos) < 2 {
		return result{cat: CatShell}
	}
	switch pos[1].val {
	case "stop", "restart", "reload", "force-reload", "condrestart", "try-restart", "graceful", "force-stop":
		return result{cat: CatStop}
	case "start":
		return result{cat: CatSystem}
	}
	return result{cat: CatShell}
}

func launchctl(args []arg) result {
	pos, _ := positionals(args, "")
	switch first(pos) {
	case "unload", "bootout", "kill", "stop", "remove", "disable":
		return result{cat: CatStop}
	case "kickstart":
		if anyFlag(args, "k") {
			return result{cat: CatStop}
		}
		return result{cat: CatSystem}
	case "load", "bootstrap", "enable", "start", "submit", "setenv", "unsetenv", "config", "limit", "asuser":
		return result{cat: CatSystem}
	}
	return result{cat: CatShell}
}

// texts returns every argument's text (as written when it cannot be
// expanded) plus the statement's heredoc bodies.
func (cl *classifier) texts(args []arg, cx *cmdCtx) []string {
	var out []string
	for _, a := range args {
		if a.known {
			out = append(out, a.val)
		} else if a.word != nil {
			out = append(out, text(cx.src, a.word.Pos(), a.word.End()))
		}
	}
	if cx.st != nil {
		cfg := cl.cfg(cx.sc)
		for _, r := range cx.st.Redirs {
			switch r.Op {
			case hdocOp, dashHdocOp:
				if body, ok := document(cfg, r.Hdoc); ok {
					out = append(out, body)
				} else if r.Hdoc != nil {
					out = append(out, text(cx.src, r.Hdoc.Pos(), r.Hdoc.End()))
				}
			case wordHdocOp:
				if a := wordArg(cfg, r.Word); a.known {
					out = append(out, a.val)
				} else if r.Word != nil {
					out = append(out, text(cx.src, r.Word.Pos(), r.Word.End()))
				}
			}
		}
	}
	return out
}

func (cl *classifier) sql(args []arg, cx *cmdCtx) result {
	all := strings.Join(cl.texts(args, cx), "\n")
	switch {
	case sqlShellEscape.MatchString(all):
		return result{cat: CatUnclear}
	case sqlDestructive.MatchString(all):
		return result{cat: CatDelete}
	}
	return result{cat: CatShell}
}

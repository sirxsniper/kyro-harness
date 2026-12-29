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
	"tac", "column", "md5sum", "sha1sum", "sha256sum", "sha512sum", "shasum", "sleep",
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

// dataWords are programs whose operands are data, not a command they run:
// a pattern searched for (ag rm src/), a page looked up (man shutdown), a
// message shown (notify-send "git push done").
var dataWords = set("ag", "ack", "ugrep", "pt", "sift", "rga", "semgrep", "ast-grep", "man", "info", "tldr", "whatis",
	"apropos", "pydoc", "pydoc3", "locate", "plocate", "cheat", "notify-send", "logger", "cowsay", "say")

// dataRuns are, for some of those and other readers, the options whose
// value is a command they run: the short ones first, as letters, then the
// long ones.
var dataRuns = map[string][]string{"man": {"PH", "--pager", "--html"}, "ag": {"", "--pager"}, "ack": {"", "--pager"},
	"ugrep": {"", "--filter", "--pager", "--view"}, "rga": {"", "--pre", "--rga-adapters"}, "rg": {"", "--pre"},
	"bat": {"", "--pager"}}

// cutShort adds to longs each long option of args that one of them starts
// with, as getopt reads --pag for --pager.
func cutShort(args []arg, longs []string) []string {
	out := append([]string(nil), longs...)
	for _, a := range args {
		name, _, _ := strings.Cut(a.val, "=")
		for _, l := range longs {
			if a.known && len(name) > 3 && strings.HasPrefix(name, "--") && strings.HasPrefix(l, name) {
				out = append(out, name)
			}
		}
	}
	return out
}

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

// interpSpec is how an interpreter takes inline code, a module and option
// values.
type interpSpec struct {
	code      []string // flags followed by inline code
	codeShort string   // short letters that mean inline code inside a cluster
	module    string
	valued    []string
}

var interpreters = map[string]interpSpec{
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
	case base == "py" || base == "pyw": // Windows' Python launcher
		return "python", true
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

// gnuNames are GNU tools under the names macOS package managers give them
// (gtimeout, grm, gfind): each runs as the tool without the g.
var gnuNames = set("grm", "grmdir", "gunlink", "gshred", "gtruncate", "gfind", "gxargs", "gmv", "gcp", "ginstall",
	"gtouch", "gmkdir", "gtee", "gmkfifo", "gln", "gdd", "gsort", "guniq", "gtar", "gsed", "gchmod", "gchown", "gchgrp",
	"gmktemp", "genv", "gnice", "gnohup", "gtime", "gtimeout", "gstdbuf", "gsplit", "gcsplit", "gkill", "gchroot", "gcat",
	"ghead", "gtail", "gwc", "gls", "ggrep", "gegrep", "gfgrep", "gecho", "gprintf", "gdate", "gdu", "gdf", "gstat",
	"gbasename", "gdirname", "grealpath", "greadlink", "gcut", "gtr", "gnl", "gtac", "gmd5sum", "gsha1sum",
	"gsha256sum", "gsha512sum", "gpwd", "gtrue", "gfalse", "gwhoami", "guname")

// vimNames are other names of vi, vim and ex, each with the one it runs
// as; vim.tiny, vim.basic, nvim.appimage and the like are vim and nvim too.
var vimNames = map[string]string{"gvim": "vim", "gview": "view", "evim": "vim", "eview": "view", "mvim": "vim",
	"rgvim": "rvim", "rgview": "view", "rview": "view", "gvimdiff": "vimdiff", "nvi": "vi", "nex": "ex", "nview": "view",
	"elvis": "vi", "vile": "vi", "vimx": "vim"}

// programName is the program base runs as, for the names in gnuNames and
// vimNames, byobu, which runs tmux (or screen), and ug, ugrep with its
// settings file read.
func programName(base string) string {
	switch {
	case base == "ug" || base == "ug+" || base == "ugrep+":
		return "ugrep"
	case gnuNames[base]:
		return base[1:]
	case vimNames[base] != "":
		return vimNames[base]
	case base == "byobu" || base == "byobu-tmux":
		return "tmux"
	case base == "byobu-screen":
		return "screen"
	case strings.HasPrefix(base, "vim.") || strings.HasPrefix(base, "vi.") || strings.HasPrefix(base, "nvim."):
		return strings.Split(base, ".")[0]
	}
	return base
}

// command judges one expanded command line (argv) in its context.
func (cl *classifier) command(av []arg, cx *cmdCtx) result {
	cl.enter()
	defer cl.leave()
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
	prog := name
	if cl.ps && a0.word != nil {
		// In PowerShell and cmd \ escapes nothing: it parts the folders of
		// the program's path (C:\Windows\System32\taskkill.exe).
		if raw := cl.rawWord(a0); strings.Contains(raw, `\`) {
			prog = strings.ReplaceAll(raw, `\`, "/")
		}
	}
	base := programName(strings.TrimSuffix(strings.TrimSuffix(baseName(prog), ".exe"), ".com"))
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
	} else if wr, ok := cl.windows(base, prog, args, cx); ok {
		r = wr
		r.eff = a0.word
	} else if dr, ok := cl.desktopTool(base, args, cx); ok {
		r = dr
		r.eff = a0.word
	} else if ar, ok := cl.account(base, args); ok {
		r = ar
		r.eff = a0.word
	} else {
		unknown := false
		switch base {
		case "eval":
			r.cat = CatUnclear
			if len(args) > 0 && allKnown(args) {
				cl.parse(strings.Join(vals(args), " "), sc) // the text it runs, written out
			}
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
		case "mapfile", "readarray":
			r = cl.mapfile(args, cx)
		case "watch":
			r = cl.watch(args, cx)
		case "parallel":
			r = cl.parallel(args, cx)
		case "script":
			r = cl.script(args, cx)
		case "ed", "red":
			r = cl.ed(args, cx)
		case "ex", "vi", "vim", "nvim", "view", "rvim", "vimdiff":
			r = cl.vim(base, args, cx)
		case "split", "gsplit":
			r = cl.split(args, cx)
		case "csplit", "gcsplit":
			r = cl.csplit(args, sc)
		case "awk", "gawk", "mawk", "nawk":
			r = cl.awk(base, args, sc)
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
				r.meet(cl.writeCat(p, sc))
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
			// The options that take the next word: touch's file or time,
			// mkdir's and mkfifo's mode; tee has none.
			short, long := "m", []string{"--mode"}
			switch base {
			case "touch":
				short, long = "rdt", []string{"--reference", "--date", "--time"}
			case "tee":
				short, long = "", nil
			}
			pos, _ := positionals(args, short, long...)
			how := planAsFile
			if base == "mkdir" {
				how = planDir
			}
			cl.writesAs(how, func() {
				for _, p := range pos {
					r.meet(cl.writeCat(p, sc))
				}
			})
		case "ln":
			r = cl.ln(args, sc)
		case "dd":
			for _, a := range args {
				if k, v, ok := strings.Cut(a.val, "="); a.known && ok && k == "of" {
					r.meet(cl.writeCat(arg{val: v, known: true}, sc))
				} else if !a.known && (a.list || a.word != nil && !ddKeyed(a.word)) {
					r.meet(CatUnclear) // may be of=...
				}
			}
		case "sort":
			_, opts := positionals(args, "ostTkS", "--output", "--temporary-directory", "--key", "--field-separator", "--buffer-size")
			for _, o := range optVals(opts, "-o", "--output") {
				r.meet(cl.writeCat(o, sc))
			}
			if cl.optionLike(args, "ostTkS", "--output", "--temporary-directory", "--key", "--field-separator", "--buffer-size",
				"--files0-from", "--compress-program", "--batch-size", "--parallel", "--random-source") {
				r.meet(CatUnclear) // may be -o FILE
			}
		case "uniq":
			if pos, _ := positionals(args, "fsw", "--skip-fields", "--skip-chars", "--check-chars"); len(pos) >= 2 {
				r.meet(cl.writeCat(pos[1], sc))
			}
		case "tar", "bsdtar", "gtar":
			r = cl.tar(args, sc)
		case "unzip":
			r = cl.unzip(args, sc)
		case "zip":
			r = cl.zip(args, sc)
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
			switch {
			case verbIn(args, "", "publish", "yank", "owner", "login"):
				r.cat = CatLeave
			case verbIn(args, "", "watch"):
				// cargo watch runs cargo with each -x it is given (-x check
				// runs cargo check), through a shell, and the commands the
				// rest give it (-s "make").
				i := 0
				for args[i].val != "watch" {
					i++
				}
				var rest []arg
				for j := i + 1; j < len(args); j++ {
					a, x := args[j], arg{}
					switch v := a.val; {
					case !a.known:
					case (v == "-x" || v == "--exec") && j+1 < len(args) && args[j+1].known:
						j++
						x = args[j]
					case strings.HasPrefix(v, "--exec="):
						x = arg{val: strings.TrimPrefix(v, "--exec="), known: true}
					case strings.HasPrefix(v, "-x") && len(v) > 2:
						x = arg{val: strings.TrimPrefix(v[2:], "="), known: true} // -x=check is -x check
					}
					if !x.known {
						rest = append(rest, a)
						continue
					}
					cl.shellIn("cargo "+x.val, cx)
				}
				r.meet(cl.launched(base, rest, cx))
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
		case "kyro":
			// They put another version of Kyro in place, an older one too,
			// remove it with its keys and sessions, or change its sign-ins.
			if verbIn(args, "", "update", "uninstall", "login", "logout") || changesOwn(args) || skillYes(args) {
				r.cat = CatKyro
			} else if first(args) == "worktree" {
				r.cat = worktreeVerb(args[1:])
			}
			if loosensRun(args) {
				r.meet(CatUnclear)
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
			switch {
			case cl.ps && !cl.cmd: // PowerShell's kill is Stop-Process
				r.cat, r.stops = CatStop, cl.psStops(cl.rawArgs(args), cx)
			case !anyArg(args, "-l", "-L", "--list", "-0"):
				r.cat, r.stops = CatStop, killStops(args, hostOS == "windows")
			}
		case "pkill":
			r.cat, r.stops = CatStop, pkillStops(args)
		case "killall":
			r.cat, r.stops = CatStop, killallStops(args)
		case "xkill", "skill":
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
			r = cl.tmux(args, cx)
		case "screen":
			r = cl.screen(args, cx)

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
		default:
			// A program Kyro has no model for or a task runner, which may run
			// a command it is given (see launched); not a function the line
			// defines, which Kyro reads itself.
			unknown = (!modelled(base) || taskRunners[base]) && !cl.funcCall(a0, cx)
			if spec := dataRuns[base]; spec != nil {
				// A pager, browser, filter or preprocessor: run as PAGER is.
				// ugrep's filters are a list of exts:command, split at commas.
				names := cutShort(args, spec[1:])
				_, opts := positionals(args, spec[0], names...)
				for _, c := range spec[0] {
					names = append(names, "-"+string(c))
				}
				for _, o := range opts {
					if !o.has || !contains(names, o.name) {
						continue
					}
					runs := []arg{o.val}
					if base == "ugrep" && strings.HasPrefix("--filter", o.name) && o.val.known {
						runs = nil
						for _, f := range strings.Split(o.val.val, ",") {
							if _, c, ok := strings.Cut(f, ":"); ok {
								runs = append(runs, arg{val: c, known: true})
							}
						}
					}
					for _, v := range runs {
						r.meet(cl.varCode("PAGER", v, cx))
					}
				}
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
			r.meet(CatLeave)
		}
		if unknown {
			r.meet(cl.launched(base, args, cx))
		}
		if strings.Contains(name, "/") {
			if abs, ok := cl.resolve(a0, sc); ok && cl.downloads[abs] {
				r.cat = CatUnclear
			}
		}
	}
	if kind := scriptKind(prog); kind == "ahk" && (strings.Contains(prog, "/") || cl.cmd) {
		r.merge(cl.ahkScript(arg{val: prog, known: true}, cx)) // AutoHotkey runs it
	} else if kind != "" && (strings.Contains(prog, "/") || cl.cmd) {
		// a script run by its path, or by its name in cmd's folder
		r.others(cl.scriptOthers(arg{val: prog, known: true}, kind, cx))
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
		r.meet(CatSecrets)
	}
	if !listSafe(base, args) {
		r.meet(CatUnclear)
	}
	if r.cat != CatShell {
		r.ro = false
	}
	return r
}

// changesOwn reports a kyro mcp or kyro plugin command that changes Kyro's
// own settings, sign-ins or plugins (add, remove): the same as writing
// settings.json, so it is asked every time. Only those that show or try them
// are not.
func changesOwn(args []arg) bool {
	if len(args) == 0 || !contains([]string{"mcp", "plugin", "plugins"}, args[0].val) {
		return false
	}
	for _, a := range args[1:] {
		if a.known && strings.HasPrefix(a.val, "-") && a.val != "--" {
			continue
		}
		return !a.known || !contains([]string{"list", "ls", "doctor", "test", "help"}, a.val)
	}
	return false
}

// skillYes reports a kyro skill (or skills) command that installs,
// updates, removes, rolls back, links or turns on programs with -y or
// --yes: kyro skill then asks nothing (and takes the link as the user's),
// so it is asked every time, as kyro plugin add is. Without -y it asks on
// its own terminal, and where none is (a tool call) it stops, installing
// nothing; listing, finding and turning a skill on or off ask nothing.
func skillYes(args []arg) bool {
	if len(args) == 0 || !contains([]string{"skill", "skills"}, args[0].val) {
		return false
	}
	verb, yes := "", false
	for _, a := range args[1:] {
		switch {
		case !a.known:
			if verb == "" {
				verb = "?"
			}
		case a.val == "-y" || a.val == "--yes" || strings.HasPrefix(a.val, "--yes="):
			yes = true
		case strings.HasPrefix(a.val, "-"):
		case verb == "":
			verb = a.val
		}
	}
	return yes && !contains([]string{"list", "ls", "find", "help", "on", "off", "enable", "disable", "unlink"}, verb)
}

// worktreeVerb judges kyro worktree as the git commands it stands for:
// remove deletes a folder and its branch, with --lose-work also what is
// nowhere else, and merge writes in the project's own folder, which a
// worktree's session is not in.
func worktreeVerb(args []arg) Category {
	if len(args) == 0 {
		return CatShell
	}
	switch v := args[0]; {
	case !v.known, contains([]string{"remove", "rm"}, v.val) && !allKnown(args):
		return CatDiscard
	case v.val == "remove" || v.val == "rm":
		if anyArg(args, "--lose-work") {
			return CatDiscard
		}
		return CatDelete
	case v.val == "merge":
		return CatSystem
	}
	return CatShell
}

// launched judges the words of a program Kyro has no model for, or of a
// task runner, which may hold a command it runs (srun rm -rf x, bear --
// make, mpirun -np 2 curl ..., xterm -e "rm -rf x", sbatch --wrap="...",
// lerna exec -- rm -rf x). From a word naming a program Kyro has a model
// for (see launchWord), the words are judged as that command too, and so
// is a word holding a shell line that starts with one. Right after -- or
// an option that by convention takes a command (see cmdOpts) it is surely
// the command: all that is found counts, a shell line too whatever it
// starts with, and so does one after an option that takes a shell line
// (see lineOpts), also written onto the option (-c'make'); a word Kyro
// cannot read is unclear after -- and the long ones, and after the short
// ones when the line sets it to what Kyro cannot read. Elsewhere the word
// may also be a subcommand of the program's own (tool init), a name it
// looks for or an option's value: what that finds counts only when it is
// more than ordinary (see launchCounts) or powers the machine off. Right
// after another option, a network program with no host after it is that
// option's value (see hostNext), and so is a shell line (hg commit -m "rm
// old files"); the names of the tests a test runner runs are data (pytest
// -k sudo, see testOpts). A variable the line sets stands for the text it
// is given (see heldWords). Each is judged on a copy of the line's state,
// put back unless what it finds counts (see trial), its words counting
// toward the steps a line may take (see spend); a program Kyro has no
// model for among them is not searched again.
func (cl *classifier) launched(base string, args []arg, cx *cmdCtx) Category {
	if cl.launching {
		return CatShell
	}
	cl.launching = true
	defer func() { cl.launching = false }()
	_, given, _ := cl.stdinText(cx)
	// names[i]: every word from i on names a program (pidof ssh, ldd
	// /bin/ls /bin/rm).
	names := make([]bool, len(args)+1)
	names[len(args)] = true
	for i := len(args) - 1; i >= 0; i-- {
		names[i] = names[i+1] && programWord(args[i])
	}
	worst := CatShell
	// judge keeps what f finds in words when it counts.
	judge := func(words []arg, sure bool, f func(*cmdCtx) Category) {
		worst = stricter(worst, cl.trial(words, cx, f, func(cat Category) bool {
			return sure || launchCounts(cat) || cat == CatStop && powersOff(words, false)
		}))
	}
	line := func(code string) func(*cmdCtx) Category {
		return func(c *cmdCtx) Category { cl.shellIn(code, c); return CatShell }
	}
	// look judges words, the program's words from one on, after prev;
	// all is set when every one of them names a program.
	look := func(words []arg, prev string, all bool) {
		sure := prev == "--" || cmdOpts[prev]
		v := words[0].val
		value := !sure && len(prev) > 1 && prev[0] == '-' && !strings.Contains(prev, "=")
		lastIn := given && len(words) == 1
		name, val, eq := strings.Cut(v, "=")
		if len(v) > 2 && v[0] == '-' && v[1] != '-' && (cmdOpts[v[:2]] || lineOpts[v[:2]]) && strings.ContainsAny(v, " \t\n") {
			name, val, eq = v[:2], v[2:], true // -c'make test'
		}
		switch {
		case v == "":
		case eq && (cmdOpts[name] || lineOpts[name]):
			if parses(val) {
				judge(fieldArgs(val), true, line(val))
			}
		case strings.HasPrefix(v, "--") && eq:
		case strings.ContainsAny(v, " \t\n"):
			// A shell line, which sh would not run unless it parses.
			sure = sure || lineOpts[prev]
			if ws := fieldArgs(v); (sure || !value && cl.launchWord(ws, false, true, onlyNames(ws), false, cx)) && parses(v) {
				judge(ws, sure, line(v))
			}
		case eq && !sure || value && leaveAny[programName(strings.TrimSuffix(baseName(v), ".exe"))] && !cl.hostNext(words, cx.sc):
		case cl.launchWord(words, sure, false, all, lastIn, cx):
			judge(words, sure, func(c *cmdCtx) Category {
				r := cl.command(words, c)
				switch {
				case sure && len(r.only) > 0:
					// What only the user can allow is asked with what it
					// does, as a finding of its own.
					d := normSpace(strings.Join(vals(words), " "))
					o, _ := pickOnly(r.only)
					cl.add(Finding{Category: o.cat, Detail: d, cmdText: d, only: r.only})
				case !sure && r.cat == CatAccount && r.kinds.has(CatLeave):
					return CatLeave // ssh-copy-id after a launcher's flag, as before (see sshKeys)
				case !sure && r.cat == CatAccount:
					return CatSystem // a word that may name the program (getent passwd), as before
				case !sure && r.cat == CatDesktopInput:
					return CatShell
				}
				return r.cat
			})
		}
	}
	runner := base // the test runner whose options the words are
	for i, a := range args {
		prev := ""
		if i > 0 && args[i-1].known {
			prev = args[i-1].val
		}
		if p := programName(baseName(prev)); testOpts[p] != nil {
			runner = p // coverage run -m pytest -k sudo
		}
		if contains(testOpts[runner], prev) {
			continue // the names of the tests to run
		}
		if a.known {
			look(args[i:], prev, names[i])
			continue
		}
		opt := optName(a.word)
		long := func(o string) bool { return strings.HasPrefix(o, "--") && cmdOpts[o] }
		if prev == "--" || long(prev) || long(opt) {
			worst = stricter(worst, CatUnclear) // the command, which Kyro cannot read
			continue
		}
		held, clear := cl.heldWords(a, args[i+1:], cx.sc)
		if !clear && (cmdOpts[prev] || cmdOpts[opt]) {
			worst = stricter(worst, CatUnclear)
		}
		for _, ws := range held {
			look(ws, prev, onlyNames(ws))
		}
	}
	return worst
}

// trial judges words with f on a copy of cx, and gives what it finds when
// keep says it counts; otherwise the line's state is put back as it was
// (see saveState) and it gives an ordinary command. The words count toward
// the steps a line may take (see spend).
func (cl *classifier) trial(words []arg, cx *cmdCtx, f func(*cmdCtx) Category, keep func(Category) bool) Category {
	cl.spend(len(words))
	restore, out := cl.saveState(), len(cl.out)
	c, sc := *cx, *cx.sc
	c.sc = &sc
	cat := f(&c)
	for _, x := range cl.out[out:] {
		cat = stricter(cat, x.Category)
	}
	if keep(cat) {
		return cat
	}
	restore()
	return CatShell
}

// cmdOpts are the options that by convention take the command a program
// runs (xterm -e, cmake -E, terminator -x, nodemon --exec, sbatch --wrap);
// the short ones are also ordinary options of many programs (jq -e, gcc
// -E, pytest -x). lineOpts take a shell line by convention (chokidar -c,
// cargo watch -s, watchman-make --run).
var (
	cmdOpts  = set("-e", "-E", "-x", "--exec", "--execute", "--command", "--wrap")
	lineOpts = set("-c", "-s", "--cmd", "--run", "--shell", "--sh")
)

// testOpts are the options of test runners whose value names the tests to
// run or their marks (pytest -k sudo, pytest -m mount, mocha -g rm, vitest
// -t mount, mix test --only sudo): any word, which is only a name, also
// where another program starts the runner (coverage run -m pytest -k rm).
var testOpts = map[string][]string{"pytest": {"-k", "-m"}, "py.test": {"-k", "-m"}, "tox": {"-k", "-m"}, "nox": {"-k", "-m"},
	"mocha": {"-g", "--grep", "-f", "--fgrep"}, "vitest": {"-t", "--testNamePattern"}, "jest": {"-t", "--testNamePattern"},
	"playwright": {"-g", "--grep"}, "deno": {"--filter"}, "phpunit": {"--filter"}, "rspec": {"-e", "--example"},
	"mix": {"--only", "--include", "--exclude"}}

// optName is the option a word Kyro cannot read starts with, written onto
// its value (--wrap="$CMD", -e"$CMD"), or "".
func optName(w *syntax.Word) string {
	if w == nil || len(w.Parts) == 0 {
		return ""
	}
	l, ok := w.Parts[0].(*syntax.Lit)
	if !ok {
		return ""
	}
	if name, _, eq := strings.Cut(l.Value, "="); eq && strings.HasPrefix(name, "--") {
		return name
	}
	if v := l.Value; len(v) > 1 && v[0] == '-' && v[1] != '-' {
		return v[:2]
	}
	return ""
}

// hostNext reports a network program's name, where an option's value may
// stand, that a host follows: a word after it that is not an option (a
// dash first), a number, NAME=VALUE, a program's name, a path or a file
// there (kitty --hold ssh -p 2222 devbox, srun -l ssh -F conf/ssh.conf
// node1, srun -l aws --profile prod s3 ls). None leaves it the option's
// value (journalctl -u ssh -n 50, kitty --title ssh sleep 5).
func (cl *classifier) hostNext(words []arg, sc *scope) bool {
	cl.spend(len(words))
	for _, w := range words[1:] {
		v := w.val
		switch {
		case !w.known:
			return true
		case strings.HasPrefix(v, "-") || isDigits(v) || programWord(w) || !mayBeHost(w):
			continue
		}
		abs, ok := cl.resolve(w, sc)
		if !ok || cl.pe.remote {
			return true // a host's files are not looked up here
		}
		if _, err := lstatPath(abs); err != nil {
			return true
		}
	}
	return false
}

// heldWords are the words a word Kyro cannot read makes when a variable
// in it is one the line sets (CMD="rm -rf $D"; srun $CMD): for each value
// it is given (see heldValues), the word expanded with it as bash would
// (see heldConfig), followed by rest. A part Kyro does not know makes a
// word it cannot read, and a shell line holding one reads it as such (git
// push origin "$(:)"), but one with quotes in it is a word Kyro cannot
// read. clear is unset when the line sets the variable to text whose
// first word Kyro cannot read, or in a way it does not follow, and when
// it sets IFS to anything but one text written out.
func (cl *classifier) heldWords(a arg, rest []arg, sc *scope) (out [][]arg, clear bool) {
	name := ""
	if a.word != nil {
		syntax.Walk(a.word, func(n syntax.Node) bool {
			if pe, ok := n.(*syntax.ParamExp); ok && pe.Param != nil && cl.sets[pe.Param.Value] > 0 {
				name = pe.Param.Value
			}
			return name == ""
		})
	}
	if name == "" {
		return nil, true
	}
	ifs := ""
	if cl.sets["IFS"] > 0 {
		vs, ok := cl.heldValues("IFS", sc, 0)
		if !ok || len(vs) != 1 || strings.Contains(vs[0], unknownPart) {
			return nil, false
		}
		ifs = vs[0]
	}
	vals, clear := cl.heldValues(name, sc, 0)
	for _, v := range vals {
		var ws []arg
		for _, f := range cl.expandHeld(cl.heldConfig(sc, 0, map[string]string{name: v, "IFS": ifs}), a.word, true) {
			switch {
			case !strings.Contains(f, unknownPart):
				ws = append(ws, arg{val: f, known: true})
			case strings.ContainsAny(f, " \t\n") && !strings.ContainsAny(f, `'"\`):
				ws = append(ws, arg{val: strings.ReplaceAll(f, unknownPart, `"$(:)"`), known: true})
			default:
				ws = append(ws, arg{})
			}
		}
		if len(ws) == 0 || !ws[0].known {
			clear = false
			continue
		}
		cl.spend(len(rest))
		out = append(out, append(ws, rest...))
	}
	return out, clear
}

// launchWord reports words a program Kyro has no model for is given that
// may be a command it runs (see launched): from a program Kyro has a model
// for, but a builtin, which no program runs, other than at the start of a
// shell line. Not words that only name programs (pidof ssh, man ssh curl),
// unless the last is given standard input, which it may read as commands
// (srun ed), or the first runs the next (see runsNext); not an rm, rmdir
// or unlink none of whose operands it may delete (tool rm cache, with no
// ./cache; tool rm src/), nor a network program none of whose operands may
// name a host (tool ssh src/). A command that powers the machine off is
// one whatever its words (see powersOff).
func (cl *classifier) launchWord(words []arg, sure, builtins, names, lastIn bool, cx *cmdCtx) bool {
	base := programName(strings.TrimSuffix(baseName(words[0].val), ".exe"))
	switch {
	case !knownProgram(base) || stateBuiltins[base] && !builtins:
		return false
	case powersOff(words, sure):
		return true
	case base == "rm" || base == "rmdir" || base == "unlink":
		cl.spend(len(words))
		return !names && cl.mayDelete(base, words[1:], cx.sc)
	case names:
		return lastIn || len(words) > 1 && cl.runsNext(words, cx)
	case leaveAny[base]:
		for _, w := range words[1:] {
			if mayBeHost(w) {
				return true
			}
		}
		return false
	}
	return true
}

// runsNext reports a program that runs the word after it as a command
// (sudo make, xargs rm), which Kyro's model of it unwraps; judged apart,
// so nothing it finds is kept.
func (cl *classifier) runsNext(words []arg, cx *cmdCtx) bool {
	defer cl.saveState()()
	c, sc := *cx, *cx.sc
	c.sc = &sc
	r := cl.command(words[:2], &c)
	return len(r.argv) > 0 && r.argv[0].val != words[0].val
}

// launchCounts reports what a command found in another program's words
// counts as (see launched): a delete, a write outside the project, the
// network, root, a secret, Kyro's own files or an unclear command; not
// stopping a process.
func launchCounts(c Category) bool {
	return rank(c) >= rank(CatDelete)
}

// powersOff reports a command that shuts the machine down or restarts it:
// init 0, systemctl reboot and the like, and shutdown, reboot, halt or
// poweroff given an option or a time (shutdown -h now, reboot -f) or
// where the word is surely a command; their name alone is often only a
// name (man shutdown, vagrant halt).
func powersOff(av []arg, sure bool) bool {
	switch programName(baseName(first(av))) {
	case "shutdown", "reboot", "halt", "poweroff":
		v := first(av[1:])
		return sure || strings.HasPrefix(v, "-") || strings.HasPrefix(v, "+") || v == "now" || strings.Contains(v, ":")
	case "init", "telinit":
		return len(av) > 1 && contains([]string{"0", "1", "6", "s", "S"}, first(av[1:]))
	case "systemctl":
		return len(av) > 1 && verbIn(av[1:], "HMtspno", "poweroff", "reboot", "halt", "kexec", "soft-reboot", "suspend",
			"hibernate", "hybrid-sleep", "suspend-then-hibernate")
	}
	return false
}

// programWord reports a word naming a program Kyro has a model for: not
// a folder (".", "..", test/), nor one naming another machine
// (build:/usr/bin/git).
func programWord(a arg) bool {
	return a.known && a.val != "." && a.val != ".." && !strings.HasSuffix(a.val, "/") && !strings.ContainsAny(a.val, ":@") &&
		knownProgram(programName(strings.TrimSuffix(baseName(a.val), ".exe")))
}

// onlyNames reports words that each name a program Kyro has a model for.
func onlyNames(words []arg) bool {
	for _, w := range words {
		if !programWord(w) {
			return false
		}
	}
	return true
}

// parses reports text that is a shell line.
func parses(s string) bool {
	_, err := parseShell(s)
	return err == nil
}

// fieldArgs are the words of s split at spaces, as known arguments.
func fieldArgs(s string) []arg {
	var out []arg
	for _, f := range strings.Fields(s) {
		out = append(out, arg{val: f, known: true})
	}
	if out == nil {
		out = []arg{{}}
	}
	return out
}

// mayBeHost reports a word that may name another machine or a port: not
// an option, NAME=VALUE or a path (a "/" with no ":" before it).
func mayBeHost(a arg) bool {
	v := a.val
	slash := strings.IndexByte(v, '/')
	return !a.known || v != "" && v[0] != '-' && !strings.Contains(v, "=") && (slash < 0 || strings.Contains(v[:slash], ":"))
}

// mayDelete reports operands of rm, rmdir or unlink of which one it may
// delete: a path, a pattern, a name that exists, or one Kyro cannot place,
// such as the names find -exec, xargs -I or parallel put in place of {};
// not a folder (src/, or one on disk), which rm without -r or -d and
// unlink leave.
func (cl *classifier) mayDelete(base string, args []arg, sc *scope) bool {
	pos, opts := positionals(args, "")
	dirs := base == "rmdir" || base == "rm" && optHas(opts, "-r", "-R", "--recursive", "-d", "--dir")
	for _, p := range pos {
		abs, ok := cl.resolve(p, sc)
		if !ok || hasGlob(p.val) || strings.Contains(p.val, "{}") {
			return true
		}
		if cl.pe.remote {
			// A host's files are not looked up here: a name there may be
			// a file.
			if dirs || !strings.HasSuffix(p.val, "/") {
				return true
			}
			continue
		}
		fi, err := lstatPath(abs)
		if !dirs && (strings.HasSuffix(p.val, "/") || err == nil && fi.IsDir()) {
			continue
		}
		if err == nil || strings.Contains(p.val, "/") {
			return true
		}
	}
	return false
}

// listSafe reports a command for which the words a list expansion makes
// ("$@", "${a[@]}": any number of them, none known) change nothing Kyro
// judges: one that only reads and prints (echo, printf with its format
// written out, grep, cat...); an interpreter or a shell given them after
// its script, module or code, where they are only that program's
// arguments. Elsewhere one of them may be an option that writes, deletes
// or runs something (find -delete, sed -i, sort -o), or the command a
// program without a model runs (srun "$@").
func listSafe(base string, args []arg) bool {
	if !hasList(args) {
		return true
	}
	if listReaders[base] {
		return true
	}
	if base == "printf" {
		return len(args) > 0 && args[0].known && !args[0].list
	}
	if in, ok := interpreterName(base); ok {
		return interpListSafe(interpreters[in], args)
	}
	if shellNames[base] {
		return shellListSafe(args)
	}
	return false
}

// listReaders only read and print, whatever words they are given.
var listReaders = set("echo", "grep", "egrep", "fgrep", "cat", "head", "tail", "wc", "ls", "test", "[", "true",
	"false", "basename", "dirname", "realpath", "readlink", "cut", "tr", "nl", "tac", "column", "diff", "cmp",
	"stat", "du", "df", "md5sum", "sha1sum", "sha256sum", "sha512sum", "shasum", "which", "type", "pwd")

func hasList(args []arg) bool {
	for _, a := range args {
		if a.list {
			return true
		}
	}
	return false
}

// interpListSafe reports list words that an interpreter gets only after
// its script, its -m module or its inline code, as their arguments.
func interpListSafe(spec interpSpec, args []arg) bool {
	// operand reports that the word at i (the script, code or module) is
	// not a list word.
	operand := func(i int) bool { return i >= len(args) || !args[i].list }
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a.list {
			return false
		}
		if !a.known {
			return true // a script nobody can read, judged as such
		}
		v := a.val
		switch {
		case v == "-":
			return true
		case v == "--" || contains(spec.code, v):
			return operand(i + 1)
		case spec.codeShort != "" && len(v) > 1 && v[0] == '-' && v[1] != '-' && strings.ContainsAny(v[1:], spec.codeShort):
			return operand(i + 1)
		case spec.module != "" && strings.HasPrefix(v, spec.module):
			mod := strings.TrimPrefix(v, spec.module)
			if mod == "" {
				if !operand(i + 1) {
					return false
				}
				mod = first(args[min(i+1, len(args)):])
			}
			// pip and the like are judged on the words after them.
			return mod != "pip" && mod != "pip3" && mod != "twine" && !strings.Contains(strings.ToLower(mod), "deploy")
		case contains(spec.valued, v):
			i++
			if !operand(i) {
				return false
			}
		case strings.HasPrefix(v, "-"):
		default:
			return true // the script
		}
	}
	return true
}

// shellListSafe reports list words that a shell gets only after its -c
// code or its script, as $0, $1 and on.
func shellListSafe(args []arg) bool {
	operand := func(i int) bool { return i >= len(args) || !args[i].list }
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a.list {
			return false
		}
		if !a.known {
			return true
		}
		v := a.val
		switch {
		case v == "-" || v == "--":
			return operand(i + 1)
		case v == "-o" || v == "+o" || v == "-O" || v == "+O" || v == "--rcfile" || v == "--init-file":
			i++
			if !operand(i) {
				return false
			}
		case strings.HasPrefix(v, "--"):
		case len(v) > 1 && (v[0] == '-' || v[0] == '+'):
			if v[0] == '-' && strings.ContainsRune(v[1:], 'c') {
				return operand(i + 1)
			}
		default:
			return true // the script or the code
		}
	}
	return true
}

// parseIn parses a nested shell string (bash -c, trap, watch, ...) in a copy
// of the current shell state.
func (cl *classifier) parseIn(src string, sc *scope) {
	c := *sc
	cl.parse(src, &c)
}

// shellIn parses code that a new shell runs (sh -c, script -c, watch,
// parallel, su -c, env -S), telling parse when that shell first runs
// start-up code the line names (see startupCode). Standard input given to
// the command reaches the commands in the code.
func (cl *classifier) shellIn(code string, cx *cmdCtx) {
	_, given, _ := cl.stdinText(cx)
	cl.withUnseenIn(given, func() {
		cl.startup = cl.startupCode(cx)
		cl.parseIn(code, cx.sc)
		cl.startup = false
	})
}

// skipOpts drops leading options.
func skipOpts(args []arg) []arg {
	for len(args) > 0 && args[0].known && strings.HasPrefix(args[0].val, "-") {
		args = args[1:]
	}
	return args
}

// verbIn reports a subcommand among verbs where one may start (see
// verbStarts; valShort lists short options taking a value).
func verbIn(args []arg, valShort string, verbs ...string) bool {
	for _, pos := range verbStarts(args, valShort) {
		if len(pos) > 0 && pos[0].known && contains(verbs, pos[0].val) {
			return true
		}
	}
	return false
}

// verbStarts are the positionals from where a program's subcommand may
// start (valShort and valLong as scanArgs takes them): the first one, a
// leading +toolchain left out (cargo +nightly publish), and when an option
// the spec does not list comes before it, which may take it as its value
// (helm -n prod install, cargo --color never publish), the next one too.
func verbStarts(args []arg, valShort string, valLong ...string) [][]arg {
	if len(args) > 0 && args[0].known && strings.HasPrefix(args[0].val, "+") {
		args = args[1:]
	}
	pos, _ := positionals(args, valShort, valLong...)
	out := [][]arg{pos}
	if _, opts, _ := scanArgs(args, valShort, valLong, true); len(pos) > 1 {
		for _, o := range opts {
			if !o.has {
				return append(out, pos[1:])
			}
		}
	}
	return out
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
		// On Windows sudo is Windows' own (sudo.exe), in Git Bash too, which
		// has none of its own; cmd's is Windows' wherever it is read. On a
		// host and on Linux or macOS, PowerShell's sudo is the system's.
		if cl.cmd || hostOS == "windows" && !cl.pe.remote {
			return cl.winSudo(opts, inner, cx), true
		}
		if optHas(opts, "-e", "--edit") || len(inner) == 0 {
			return result{cat: CatSystem, secrets: true}, true
		}
		for _, d := range optVals(opts, "-D", "--chdir") {
			cx = cl.inFolder(cx, d)
		}
		ir := cl.command(inner, cx)
		r := result{cat: CatSystem, eff: ir.eff, secrets: true, argv: ir.argv}
		r.merge(ir)
		return r, true
	case "gsudo":
		return cl.gsudo(args, cx), true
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
		r := result{cat: CatSystem, eff: ir.eff, secrets: true, argv: ir.argv}
		r.merge(ir)
		return r, true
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
						cl.shellIn(args[i].val, cx)
					}
				}
			case strings.HasPrefix(v, "--command=") || strings.HasPrefix(v, "--session-command="):
				_, code, _ := strings.Cut(v, "=")
				cl.shellIn(code, cx)
			case v == "--" && base == "runuser":
				ir := cl.command(args[i+1:], cx)
				r.merge(ir)
				return r, true
			case contains([]string{"-s", "--shell", "-g", "--group", "-G", "--supp-group", "-w", "--whitelist-environment", "-u", "--user"}, v):
				i++
			}
		}
		return r, true
	case "env":
		return cl.env(args, cx), true
	case "nice":
		// nice -10 and nice --10 are the old way to write -n.
		if len(args) > 0 && args[0].known && strings.HasPrefix(args[0].val, "-") && isDigits(strings.TrimLeft(args[0].val, "-")) {
			args = args[1:]
		}
		_, rest, ok := cl.wrapOptions(args, niceOpts)
		if !ok {
			return result{cat: CatUnclear}, true
		}
		return cl.inner(rest, 0, cx, true)
	case "nohup":
		_, rest := leading(args, "")
		r, _ := cl.inner(rest, 0, cx, false)
		return r, true
	case "time":
		opts, rest, ok := cl.wrapOptions(args, timeOpts)
		if !ok {
			return result{cat: CatUnclear}, true
		}
		r, _ := cl.inner(rest, 0, cx, true)
		for _, o := range optVals(opts, "-o", "--output") {
			r.meet(cl.writeCat(o, cx.sc))
			r.ro = false
		}
		return r, true
	case "timeout":
		_, rest, ok := cl.wrapOptions(args, timeoutOpts)
		if !ok {
			return result{cat: CatUnclear}, true
		}
		return cl.afterOperand(rest, cx, timeoutWord), true
	case "stdbuf":
		_, rest, ok := cl.wrapOptions(args, stdbufOpts)
		if !ok {
			return result{cat: CatUnclear}, true
		}
		return cl.inner(rest, 0, cx, true)
	case "ionice":
		opts, rest, ok := cl.wrapOptions(args, ioniceOpts)
		if !ok {
			return result{cat: CatUnclear}, true
		}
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
	case "builtin", "busybox", "toybox", "setsid", "chronic", "unbuffer":
		_, rest := leading(args, "")
		return cl.inner(rest, 0, cx, true)
	case "exec":
		// -l, or a name starting with "-", makes a login shell, which
		// reads the profile first; -c clears the environment.
		opts, rest := leading(args, "a")
		c := *cx
		for _, a := range optVals(opts, "-a") {
			c.shellInit = c.shellInit || !a.known || strings.HasPrefix(a.val, "-")
		}
		c.shellInit = c.shellInit || optHas(opts, "-l")
		judge := func() result {
			r, _ := cl.inner(rest, 0, &c, true)
			return r
		}
		if optHas(opts, "-c") {
			return cl.freshEnv(judge), true
		}
		return judge(), true
	case "caffeinate":
		_, rest := leading(args, "tw")
		return cl.inner(rest, 0, cx, true)
	case "xargs":
		return cl.xargs(args, cx), true
	}
	return cl.runners(base, args, cx)
}

// knownVars are the variables Kyro knows the value of (see cfg).
var knownVars = []string{"KYRO_TMP", "HOME", "TMPDIR", "PWD"}

// envLong are env's long options, each with whether it takes a value (the
// next word when not written with "=").
var envLong = map[string]bool{"--ignore-environment": false, "--null": false, "--unset": true, "--chdir": true,
	"--split-string": true, "--argv0": true, "--debug": false, "--block-signal": false, "--default-signal": false,
	"--ignore-signal": false, "--list-signal-handling": false, "--help": false, "--version": false}

// longOpt is the long option name stands for, written in full or cut short
// to the start of one option only, as getopt reads it; "" for none.
func longOpt(name string, opts map[string]bool) string {
	if _, ok := opts[name]; ok {
		return name
	}
	found := ""
	for o := range opts {
		if strings.HasPrefix(o, name) {
			if found != "" {
				return ""
			}
			found = o
		}
	}
	return found
}

// fullLongs writes each long option of a command that reads options
// anywhere before "--" out in full, as getopt reads one cut short (--comm
// is --command); long maps each to whether it takes the next word as its
// value, and valShort names the short options that do. ok is false for a
// long option that is not the command's or could be more than one.
func fullLongs(args []arg, valShort string, long map[string]bool) (out []arg, ok bool) {
	out = append([]arg(nil), args...)
	for i := 0; i < len(out); i++ {
		a := out[i]
		if !a.known || a.val == "-" || !strings.HasPrefix(a.val, "-") {
			continue
		}
		if a.val == "--" {
			break
		}
		if !strings.HasPrefix(a.val, "--") {
			// A short option that takes a value at the end of its cluster
			// takes the next word.
			c := a.val[1:]
			for j := 0; j < len(c); j++ {
				if strings.IndexByte(valShort, c[j]) >= 0 {
					if j+1 == len(c) {
						i++
					}
					break
				}
			}
			continue
		}
		name, val, eq := strings.Cut(a.val, "=")
		full := longOpt(name, long)
		if full == "" {
			return nil, false
		}
		if eq {
			out[i].val = full + "=" + val
			continue
		}
		out[i].val = full
		if long[full] {
			i++
		}
	}
	return out, true
}

// splitPlain reports an env -S string that env splits as the shell reads
// it: env has escapes of its own (\_ is a space, \c ends the string) and
// also splits at a newline, vertical tab or form feed, which the shell
// reads as the end of the command or as part of a word.
func splitPlain(s string) bool {
	for i := 0; i < len(s); i++ {
		if c := s[i]; c == '\\' || c < ' ' || c == 0x7f {
			return false
		}
	}
	return true
}

// env judges env [options] [NAME=VALUE]... [command] as the command run
// with the environment env gives it. A shell the command starts no longer
// holds the value Kyro knows for a variable env sets, unsets or clears
// (KYRO_TMP, HOME, TMPDIR, PWD), and once env sets CDPATH, cd to a plain
// name may go elsewhere there.
func (cl *classifier) env(args []arg, cx *cmdCtx) result {
	ro, risk := true, CatShell
	split, hasSplit := "", false
	var chdir *arg // env -C DIR: the command runs there
	changes, cdpath := map[string]bool{}, false
	clearAll := func() {
		for _, n := range knownVars {
			changes[n] = true
		}
	}
	unset := func(a arg) {
		if !a.known {
			clearAll() // a name chosen at run time
			return
		}
		if contains(knownVars, a.val) {
			changes[a.val] = true
		}
	}
	// assign takes NAME=VALUE: a start-up file or an exported function it
	// names runs in a shell the command starts, and a variable that holds
	// code is judged as that code, once every option is read: the code
	// runs with the environment env gives the command.
	type code struct {
		name string
		val  arg
	}
	var codes []code
	assign := func(name string, val arg) {
		ro = false
		if startupVar(name) || npmConfigVar(name) {
			c := *cx
			c.shellInit = true
			cx = &c
		}
		// KYRO_TMP="$KYRO_TMP" gives it the value it has.
		if contains(knownVars, name) && (!val.known || val.val == "" || val.val != cl.cfg(cx.sc).Env.Get(name).String()) {
			changes[name] = true
		}
		if name == "CDPATH" {
			cdpath = true
		}
		codes = append(codes, code{name, val})
	}
	ended := false // after -- or the first NAME=VALUE: no more options
	i := 0
loop:
	for ; i < len(args); i++ {
		a := args[i]
		if !a.known {
			// NAME=$value: an assignment whose value is not known, like
			// NAME=$value before a command; one that changes what runs
			// (PATH, LD_PRELOAD…) stays unclear.
			if name, ok := assignName(a.word); ok && !riskyVars[name] {
				assign(name, arg{})
				ended = true
				continue
			}
			break
		}
		v := a.val
		// value is an option's value: the rest of its word, else the next.
		value := func(rest string) (arg, bool) {
			if rest != "" {
				return arg{val: rest, known: true, word: a.word}, true
			}
			if i+1 < len(args) {
				i++
				return args[i], true
			}
			return arg{}, false
		}
		switch {
		case ended || !strings.HasPrefix(v, "-"):
			// env takes every word with "=" before the command as
			// NAME=VALUE, whatever the name ('X-Y=1' too).
			name, val, ok := strings.Cut(v, "=")
			if !ok {
				break loop
			}
			assign(name, arg{val: val, known: true, word: a.word})
			ended = true
		case v == "--":
			ended = true
		case v == "-":
			clearAll() // as -i
		case strings.HasPrefix(v, "--"):
			name, val, eq := strings.Cut(v, "=")
			o := longOpt(name, envLong)
			if o == "" {
				return result{cat: CatUnclear}
			}
			opt := arg{val: val, known: true, word: a.word}
			if !eq && envLong[o] {
				var ok bool
				if opt, ok = value(""); !ok {
					break loop
				}
			}
			switch o {
			case "--ignore-environment":
				clearAll()
			case "--unset":
				unset(opt)
			case "--chdir":
				chdir = &opt
			case "--split-string":
				if !opt.known || !splitPlain(opt.val) {
					return result{cat: CatUnclear} // see -S
				}
				split, hasSplit = opt.val, true
				i++
				break loop
			}
		default:
			// A cluster of short options (-iu NAME): -u, -C, -S, -P, -a,
			// -L and -U take the rest of the word or the next one.
			for j := 1; j < len(v); j++ {
				c := v[j]
				if strings.IndexByte("uCSPaLU", c) < 0 {
					if c == 'i' {
						clearAll()
					}
					continue
				}
				opt, ok := value(v[j+1:])
				if !ok {
					break loop
				}
				switch c {
				case 'u':
					unset(opt)
				case 'C':
					chdir = &opt
				case 'S':
					// env splits the string by rules of its own (see
					// splitPlain).
					if !opt.known || !splitPlain(opt.val) {
						return result{cat: CatUnclear}
					}
					split, hasSplit = opt.val, true
					i++
					break loop
				}
				break
			}
		}
	}
	if chdir != nil {
		cx = cl.inFolder(cx, *chdir)
	}
	// The environment the command gets, while it is judged.
	saved, savedCD := map[string]bool{}, cl.cdpath
	if cl.changed == nil {
		cl.changed = map[string]bool{}
	}
	for n := range changes {
		saved[n] = cl.changed[n]
		cl.changed[n] = true
	}
	cl.cdpath = cl.cdpath || cdpath
	defer func() {
		for n, v := range saved {
			cl.changed[n] = v
		}
		cl.cdpath = savedCD
	}()
	for _, c := range codes {
		risk = stricter(risk, cl.varCode(c.name, c.val, cx))
	}
	if hasSplit {
		// -S splits its string into more options, assignments and the
		// command, ahead of the words after it: judged as env given them.
		line := "env " + split
		for _, a := range args[min(i, len(args)):] {
			if !a.known {
				return result{cat: CatUnclear}
			}
			line += " " + shellQuote(a.val)
		}
		cl.shellIn(line, cx)
		return result{cat: risk}
	}
	if i >= len(args) {
		return result{cat: CatSecrets, secrets: true} // prints every variable
	}
	ir := cl.command(args[i:], cx)
	ir.ro = ir.ro && ro && risk == CatShell
	ir.meet(risk)
	return ir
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
	var links []string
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
		// is in it now, which may be a link where the folder may hold one
		// (see asLinks).
		for _, d := range in.under {
			items = append(items, arg{val: d + "/*", known: true})
			if !in.noLinks && cl.holdsLink(d) {
				links = append(links, d+"/*")
			}
		}
	default:
		items = []arg{{}}
	}
	merge := func(x result) {
		if r.eff == nil {
			r.eff, r.argv = x.eff, x.argv
		}
		r.merge(x)
		r.ro = r.ro && x.ro
	}
	defer cl.asLinks(links)()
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

// archived is a member of an archive the line makes, which may hold a
// link: its path in the archive and the real path it mirrors, "" for one
// that may lead anywhere (see linkSource); or a copy the line makes in a
// folder, with its path from there (see within). An extraction later in
// the line is a copy of each that keeps links (see copies): tar -c and tar
// -x on either side of a pipe, or git archive.
type archived struct{ rel, src string }

// tar judges an archive's writes: extracting writes into -C's folder or
// the current one, which then holds what the line's archives hold (see
// archived); creating or appending writes the -f archive.
func (cl *classifier) tar(args []arg, sc *scope) result {
	r := result{cat: CatShell}
	var file, dir []arg
	extract, write, absolute, follow := false, false, false, false
	var members []arg // what an archive made holds, and the -C folder each is read from
	var from []int
	mode := func(c byte) {
		switch c {
		case 'x':
			extract = true
		case 'c', 'r', 'u':
			write = true
		case 'P':
			absolute = true
		case 'h':
			follow = true
		case 'I', 'F':
			r.meet(CatUnclear) // runs a program of its choosing
		}
	}
	take := func(c byte, x arg) {
		switch c {
		case 'f':
			file = append(file, x)
		case 'C':
			dir = append(dir, x)
		case 'T':
			members, from = append(members, arg{val: ".", known: true}), append(from, len(dir))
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
			if cl.mayBeOption(a) {
				r.meet(CatUnclear) // may be -x, -C DIR or --to-command
			}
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
		case v == "--dereference":
			follow = true
		case strings.HasPrefix(v, "--files-from"):
			members, from = append(members, arg{val: ".", known: true}), append(from, len(dir))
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
			r.meet(CatUnclear) // runs a program of its choosing
		case strings.HasPrefix(v, "--"):
		case !strings.HasPrefix(v, "-"):
			members, from = append(members, a), append(from, len(dir))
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
	if write && !follow {
		// Members read from the -C folder before them, links kept.
		for k, m := range members {
			msc := *sc
			if from[k] > 0 {
				d, ok := cl.resolve(dir[from[k]-1], sc)
				msc.cwd, msc.known = d, ok
			}
			cl.archive(m, &msc)
		}
	}
	if extract {
		if absolute {
			r.meet(CatUnclear) // members may name any path
		}
		if len(dir) == 0 {
			dir = []arg{{val: ".", known: true}}
		}
		r.meet(cl.extract(dir, sc))
	}
	if write {
		for _, f := range file {
			if !f.known || f.val != "-" {
				r.meet(cl.writeCat(f, sc))
			}
		}
	}
	return r
}

// archive notes m, read from sc's folder, as a member of an archive the
// line makes that keeps the links it holds (see archived), as it lands in
// a folder the line later extracts an archive to.
func (cl *classifier) archive(m arg, sc *scope) {
	found, held, contents := cl.linkSource(m, sc, true)
	rel := strings.TrimLeft(path.Clean(cl.pe.canon(m.val)), "/")
	if contents {
		rel = path.Dir(rel)
	}
	for _, src := range found {
		cl.archived = append(cl.archived, archived{rel, src})
	}
	for _, h := range held {
		cl.archived = append(cl.archived, archived{path.Join(rel, h.rel), h.src})
	}
}

// extract judges extracting an archive into dirs, which then hold what the
// line's archives hold (see archived): none of its writes is a plan file
// while one may hold a link.
func (cl *classifier) extract(dirs []arg, sc *scope) Category {
	cat, how := CatShell, planAsFile
	if len(cl.archived) > 0 {
		how = planNever
	}
	cl.writesAs(how, func() {
		for _, d := range dirs {
			cat = stricter(cat, cl.writeCat(d, sc))
		}
	})
	for _, d := range dirs {
		if abs, ok := cl.resolve(d, sc); ok {
			for _, m := range cl.archived {
				cl.noteCopy(path.Join(abs, m.rel), m.src)
			}
		}
	}
	return cat
}

// zip writes its archive; with -y it keeps the links its members hold
// (see archive).
func (cl *classifier) zip(args []arg, sc *scope) result {
	pos, opts := positionals(args, "bnOPtZ", "--temp-path", "--suffixes", "--output-file", "--password", "--compression-method")
	r := result{cat: CatShell}
	out := optVals(opts, "-O", "--output-file")
	if len(pos) > 0 {
		if pos[0].val != "-" || !pos[0].known {
			out = append(out, pos[0]) // - is standard output
		}
		if optHas(opts, "-y", "--symlinks") {
			for _, m := range pos[1:] {
				cl.archive(m, sc)
			}
		}
	}
	for _, o := range out {
		r.meet(cl.writeCat(o, sc))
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
	r.meet(cl.extract(dir, sc))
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
			r.meet(cl.writeCat(dir, sc))
		case "a", "u", "d":
			if len(pos) > 1 {
				r.meet(cl.writeCat(pos[1], sc))
			}
		}
	case "unrar":
		if verb := first(pos); verb == "x" || verb == "e" {
			dest := arg{val: ".", known: true}
			if len(pos) >= 3 {
				dest = pos[len(pos)-1]
			}
			r.meet(cl.writeCat(dest, sc))
		}
	case "cpio":
		if anyFlag(args, "p", "--pass-through") {
			// Copies the paths it reads into the folder, links kept.
			cl.writesAs(planNever, func() {
				for _, d := range pos {
					r.meet(cl.writeCat(d, sc))
					if abs, ok := cl.resolve(d, sc); ok {
						cl.noteCopy(abs, "")
					}
				}
			})
		}
		if anyFlag(args, "i", "--extract") {
			dir := []arg{{val: ".", known: true}}
			_, opts := positionals(args, "DEFHIMORs", "--directory")
			if d := optVals(opts, "-D", "--directory"); len(d) > 0 {
				dir = d
			}
			for _, d := range dir {
				r.meet(cl.writeCat(d, sc))
			}
			if anyFlag(args, "", "--absolute-filenames") {
				r.meet(CatUnclear)
			}
		}
	case "jar", "ar":
		if len(args) > 0 && args[0].known && strings.Contains(strings.TrimPrefix(args[0].val, "-"), "x") {
			r.meet(cl.writeCat(arg{val: ".", known: true}, sc))
		}
	default: // gzip and friends write beside each file
		if anyFlag(args, "cltL", "--stdout", "--to-stdout", "--list", "--test", "--help", "--version") {
			return r
		}
		for _, p := range pos {
			r.meet(cl.writeCat(p, sc))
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
// judged in turn; code arriving through a pipe cannot be seen. An
// interactive or login shell (-i, -l, --login), or one given --rcfile or
// --init-file, first runs the start-up files it reads, which may redefine
// mktemp or set any variable.
func (cl *classifier) shellCmd(args []arg, cx *cmdCtx) result {
	cmdMode, stdinMode, startup := false, false, false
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
			startup = startup || v == "--rcfile" || v == "--init-file"
			i++
			continue
		}
		if strings.HasPrefix(v, "--") {
			startup = startup || v == "--login" || v == "--interactive" || strings.HasPrefix(v, "--rcfile") || strings.HasPrefix(v, "--init-file")
			continue
		}
		if len(v) > 1 && (v[0] == '-' || v[0] == '+') {
			if v[0] == '-' && strings.ContainsRune(v[1:], 'c') {
				cmdMode = true
			}
			if v[0] == '-' && strings.ContainsRune(v[1:], 's') {
				stdinMode = true
			}
			if v[0] == '-' && strings.ContainsAny(v[1:], "il") {
				startup = true
			}
			continue
		}
		break
	}
	if startup {
		c := *cx
		c.shellInit = true
		cx = &c
	}
	if cmdMode {
		if i >= len(args) {
			return result{cat: CatShell}
		}
		if !args[i].known {
			return result{cat: CatUnclear}
		}
		cl.inherit = cl.directShell(cx)
		cl.shellIn(args[i].val, cx)
		cl.inherit = nil
		return result{cat: CatShell}
	}
	if !stdinMode && i < len(args) {
		return cl.scriptRun(args[i], cx, true)
	}
	return cl.stdinCode(cx, true)
}

// directShell names the throwaway variables a sh, bash or dash -c the
// outer line runs itself is given by its own prefix assignments
// (F=$(mktemp -u) sh -c '...'). Nothing may stand between the line and
// the new shell (env, sudo, nice, xargs, find -exec could set the name
// again), and no start-up file may run first.
func (cl *classifier) directShell(cx *cmdCtx) map[string]bool {
	if cx == nil || cx.st == nil || cx.xargs || cl.depth != 1 || cl.startupCode(cx) {
		return nil
	}
	ce, ok := cx.st.Cmd.(*syntax.CallExpr)
	if !ok || len(ce.Args) == 0 {
		return nil
	}
	switch ce.Args[0].Lit() {
	case "sh", "bash", "dash", "/bin/sh", "/bin/bash", "/usr/bin/bash", "/bin/dash":
	default:
		return nil
	}
	var out map[string]bool
	for _, a := range ce.Assigns {
		if a.Name == nil {
			continue
		}
		if _, ok := cl.temps[a.Name.Value]; ok {
			if out == nil {
				out = map[string]bool{}
			}
			out[a.Name.Value] = true
		}
	}
	return out
}

// startupVars are the variables that make a new shell run code before its
// own: BASH_ENV (bash) and ENV (sh) name a start-up file, zsh always reads
// .zshenv in ZDOTDIR or else HOME (as a login shell reads the profile
// there), fish its configuration in XDG_CONFIG_HOME, and PATH chooses the
// mktemp it runs. tmux and screen find their configuration files through
// HOME and XDG_CONFIG_HOME, and SCREENRC and SYSSCREENRC.
var startupVars = []string{"BASH_ENV", "ENV", "ZDOTDIR", "HOME", "PATH", "XDG_CONFIG_HOME", "SCREENRC", "SYSSCREENRC"}

// startupVar reports an environment variable a new shell runs as code
// before its own (see startupVars), or an exported function
// (BASH_FUNC_name%%).
func startupVar(name string) bool {
	return contains(startupVars, name) || strings.HasPrefix(name, "BASH_FUNC_")
}

// startupEnv reports a line, or Kyro's own environment, that gives the
// shells it starts start-up code: one of startupVars set anywhere in the
// line (export too), or BASH_ENV already set.
func startupEnv(sc *setScan) bool {
	if os.Getenv("BASH_ENV") != "" {
		return true
	}
	if sc == nil {
		return false
	}
	for _, n := range startupVars {
		if sc.sets[n] > 0 {
			return true
		}
	}
	return false
}

// startupCode reports a shell this command starts that first runs code the
// line names: env gave it one of startupVars or a function, its own
// options name start-up files, its own statement sets one before it, or
// the line or the environment does.
func (cl *classifier) startupCode(cx *cmdCtx) bool {
	if cx.shellInit || startupEnv(cl.scan) {
		return true
	}
	if cx.st != nil {
		if ce, ok := cx.st.Cmd.(*syntax.CallExpr); ok {
			for _, a := range ce.Assigns {
				if a.Name != nil && startupVar(a.Name.Value) {
					return true
				}
			}
		}
	}
	return false
}

// configHome reports a command that may read its configuration from a
// folder the line chooses: the line sets HOME or XDG_CONFIG_HOME, where
// git, vi, vim and nvim find theirs, or env gives the command a start-up
// variable (see cmdCtx.shellInit).
func (cl *classifier) configHome(cx *cmdCtx) bool {
	return cx.shellInit || cl.changed["HOME"] || cl.sets["XDG_CONFIG_HOME"] > 0
}

// stdinNames are the paths that name standard input.
var stdinNames = set("/dev/stdin", "/dev/fd/0", "/proc/self/fd/0", "/proc/thread-self/fd/0")

// What a script's path names (see scriptPath).
const (
	pathFile    = iota
	pathStdin   // standard input, however the path is written
	pathDevice  // another file of /dev or /proc (an open file, a terminal), or a pattern
	pathUnknown // a relative path from a folder Kyro does not know
)

// scriptPath says what the path a script is read from names, as written
// once it is made absolute and cleaned (/dev/./stdin, /dev/../dev/stdin,
// //dev/stdin and stdin in /dev are /dev/stdin), and once its links are
// followed up to /dev or /proc (see realPath). /dev/null written as such
// is a file that holds nothing.
func (cl *classifier) scriptPath(a arg, sc *scope) int {
	if a.word != nil && cl.unquotedGlob(a.word) {
		return pathDevice // a pattern, which Kyro does not expand, may match any file
	}
	abs, ok := cl.resolve(a, sc)
	if !ok {
		return pathUnknown
	}
	lex := cl.pe.lexicalAbs(a.val, sc.cwd)
	if lex == "/dev/null" {
		return pathFile
	}
	for _, p := range []string{lex, abs, cl.pe.realPath(abs)} {
		switch {
		case stdinNames[p]:
			return pathStdin
		case under(p, "/dev") || under(p, "/proc"):
			return pathDevice
		}
	}
	return pathFile
}

// scriptRun judges running a script file. Standard input as the script is
// its program (see stdinCode; shellFamily for a shell or source, whose
// code is read); another open file is a script nobody can see, and so is
// stdin or a number from a folder Kyro does not know (/dev, /dev/fd).
// While the line gives a shell standard input, so is any file once the
// line makes a link, which may lead to standard input.
func (cl *classifier) scriptRun(a arg, cx *cmdCtx, shellFamily bool) result {
	cl.enter()
	defer cl.leave()
	if !a.known {
		return result{cat: CatUnclear}
	}
	if a.val == "-" {
		return cl.stdinCode(cx, shellFamily)
	}
	_, given, _ := cl.stdinText(cx)
	given = given && shellFamily
	switch cl.scriptPath(a, cx.sc) {
	case pathStdin:
		return cl.stdinCode(cx, shellFamily)
	case pathDevice:
		return result{cat: CatUnclear}
	case pathUnknown:
		if name := path.Base(a.val); name == "stdin" || isDigits(name) {
			return result{cat: CatUnclear}
		}
	}
	if given && cl.linked {
		return result{cat: CatUnclear}
	}
	r := cl.scriptFile(a, cx)
	if shellFamily {
		r.others(cl.scriptOthers(a, "sh", cx))
	}
	return r
}

// scriptFile judges a script in a file: one the line downloads is unclear.
func (cl *classifier) scriptFile(a arg, cx *cmdCtx) result {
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
		r.meet(CatLeave)
	}
	return r
}

// stdinCode judges an interpreter that reads its program from standard
// input: a pipe, an unreadable heredoc or input from around the command
// (see unseenIn) is unclear, a visible heredoc is parsed (for shells).
func (cl *classifier) stdinCode(cx *cmdCtx, shellFamily bool) result {
	code, r, ok := cl.stdinBody(cx)
	if ok && shellFamily {
		cl.shellIn(code, cx)
	}
	return r
}

// stdinBody is the program standard input holds, when the line shows it
// (ok): a here-string or a heredoc. r judges the input itself (see
// stdinCode).
func (cl *classifier) stdinBody(cx *cmdCtx) (code string, r result, ok bool) {
	if cx.piped || cx.xargs {
		return "", result{cat: CatUnclear}, false
	}
	var rd *syntax.Redirect
	if cx.st != nil {
		rd = stdinRedir(cx.st.Redirs)
	}
	if rd == nil {
		if cl.unseenIn > 0 {
			return "", result{cat: CatUnclear}, false
		}
		return "", result{cat: CatShell}, false
	}
	cfg := cl.cfg(cx.sc)
	switch rd.Op {
	case hdocOp, dashHdocOp:
		body, ok := cl.hdocText(cfg, rd)
		if !ok {
			return "", result{cat: CatUnclear}, false
		}
		return body, result{cat: CatShell}, true
	case wordHdocOp:
		a := cl.wordArg(cfg, rd.Word)
		if !a.known {
			return "", result{cat: CatUnclear}, false
		}
		return a.val, result{cat: CatShell}, true
	case rdrInOp:
		// A file, also one named "-"; standard input itself, or another
		// open file, is input from around the command.
		a := cl.wordArg(cfg, rd.Word)
		if k := cl.scriptPath(a, cx.sc); !a.known || k == pathStdin || k == pathDevice {
			return "", result{cat: CatUnclear}, false
		}
		return "", cl.scriptFile(a, cx), false
	}
	return "", result{cat: CatUnclear}, false // another file's input (<&3, <>)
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
			return cl.interpScript(name, a, cx)
		}
		v := a.val
		switch {
		case v == "-":
			return cl.interpStdin(name, cx)
		case v == "--":
			if i+1 < len(args) {
				return cl.interpScript(name, args[i+1], cx)
			}
			return cl.interpStdin(name, cx)
		case contains(spec.code, v):
			return cl.inlineCode(name, args[i:], cx)
		case spec.codeShort != "" && len(v) > 1 && v[0] == '-' && v[1] != '-' && strings.ContainsAny(v[1:], spec.codeShort):
			return cl.inlineCode(name, args[i:], cx)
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
			return cl.interpScript(name, a, cx)
		}
	}
	return cl.interpStdin(name, cx)
}

// inlineCode judges code an interpreter is given on its command line
// (python -c, node -e, osascript -e, each -e of them), read as text for
// what only the user can allow (see codeOnly).
func (cl *classifier) inlineCode(name string, args []arg, cx *cmdCtx) result {
	t := readCode(strings.Join(vals(args), "\n"), codeLang(name))
	t.pyDir = cl.pyHere(cx)
	return onlyResult(cl.codeFound(t, cx.sc))
}

// interpStdin judges an interpreter that reads its program from standard
// input (see stdinCode), the program read as text when the line shows it.
func (cl *classifier) interpStdin(name string, cx *cmdCtx) result {
	code, r, ok := cl.stdinBody(cx)
	if ok {
		t := readCode(code, codeLang(name))
		t.pyDir = cl.pyHere(cx)
		r.others(nil, cl.codeFound(t, cx.sc))
	}
	return r
}

// interpScript judges an interpreter running the script file a (see
// scriptRun), the script read as text when it is the project's or in the
// scratch folder (see scriptOthers).
func (cl *classifier) interpScript(name string, a arg, cx *cmdCtx) result {
	r := cl.scriptRun(a, cx, false)
	kind := codeLang(name)
	if kind == "" {
		kind = "code"
	}
	r.others(cl.scriptOthers(a, kind, cx))
	return r
}

// source judges `source file` and `. file`. Code it reads from standard
// input runs in this shell, like an alias: a cd in it moves the rest of
// the line.
func (cl *classifier) source(args []arg, cx *cmdCtx) result {
	if len(args) == 0 {
		return result{cat: CatShell}
	}
	var r result
	if a := args[0]; a.known && cl.scriptPath(a, cx.sc) == pathStdin {
		code, res, ok := cl.stdinBody(cx)
		if ok {
			_, given, _ := cl.stdinText(cx)
			cl.withUnseenIn(given, func() { cl.parse(code, cx.sc) })
		}
		r = res
	} else {
		r = cl.scriptRun(args[0], cx, true)
	}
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

// mapfile judges mapfile and readarray: -C's callback is code this shell
// runs every -c lines, like eval, so a cd or an assignment in it changes
// the rest of the line; it is unclear.
func (cl *classifier) mapfile(args []arg, cx *cmdCtx) result {
	_, opts := positionals(args, "dnOsuCc")
	if optHas(opts, "-C") {
		return result{cat: CatUnclear}
	}
	return result{cat: CatShell}
}

// watch runs its arguments through sh -c (unless -x is given).
func (cl *classifier) watch(args []arg, cx *cmdCtx) result {
	opts, rest := leading(args, "nqd", "--interval", "--differences")
	if len(rest) == 0 {
		return result{cat: CatShell}
	}
	if optHas(opts, "-x", "--exec") {
		var r result
		_, given, _ := cl.stdinText(cx)
		cl.withUnseenIn(given, func() {
			r = cl.command(rest, &cmdCtx{src: cx.src, sc: cx.sc, shellInit: cx.shellInit})
		})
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
	cl.shellIn(strings.Join(parts, " "), cx)
	return result{cat: CatShell}
}

// parallelRepl are the replacement strings of parallel that stand for an
// input or a path beside it ({}, {.}, {//}, {2}); parallelAny all of them.
var (
	parallelRepl = regexp.MustCompile(`\{[0-9]*(\.|//)?\}`)
	parallelAny  = regexp.MustCompile(`\{[0-9]*[./#%]*\}`)
)

// parallel runs its command template through the shell for each input,
// put in place of its replacement strings (see parallelRepl), or after
// the template when it has none: the words after :::, the lines standing
// input holds or, for a find pipe, a path under each folder it lists (see
// placeholder). Input Kyro cannot see stands for a path it cannot place;
// -I names another replacement string, and perl expressions in the
// template ({= =}) are unclear.
func (cl *classifier) parallel(args []arg, cx *cmdCtx) result {
	opts, rest := leading(args, "jNnSaCdIX", "--jobs", "--arg-file", "--colsep", "--delimiter", "--sshlogin", "--joblog", "--results", "--timeout", "--tagstring", "--workdir", "--env")
	var parts []string
	for len(rest) > 0 && !(rest[0].known && strings.HasPrefix(rest[0].val, ":::")) {
		if !rest[0].known {
			return result{cat: CatUnclear}
		}
		parts, rest = append(parts, rest[0].val), rest[1:]
	}
	tmpl := strings.Join(parts, " ")
	repl, any := parallelRepl, parallelAny
	if v := optVals(opts, "-I"); len(v) > 0 && v[len(v)-1].known {
		repl = regexp.MustCompile(regexp.QuoteMeta(v[len(v)-1].val))
		any = repl
	} else if len(v) > 0 || len(parts) == 0 || strings.Contains(tmpl, "{=") {
		return result{cat: CatUnclear}
	}
	const unseen = `"$(:)"`
	var ins, links []string
	switch in := cx.in; {
	case optHas(opts, "-a", "--arg-file") || anyArg(rest, "::::", "::::+"):
		ins = []string{unseen}
	case len(rest) > 0:
		for _, a := range rest {
			switch {
			case !a.known:
				ins = append(ins, unseen)
			case !strings.HasPrefix(a.val, ":::"):
				ins = append(ins, shellQuote(a.val))
			}
		}
	case in != nil && in.known:
		for _, l := range strings.Split(in.text, "\n") {
			if l != "" {
				ins = append(ins, shellQuote(l))
			}
		}
	case in != nil && len(in.under) > 0:
		for _, d := range in.under {
			ws, l := cl.placeholder([]arg{{val: "{}", known: true}}, arg{val: d, known: true}, in.noLinks, cx.sc)
			ins, links = append(ins, shellQuote(ws[0].val)), append(links, l...)
		}
	default:
		ins = []string{unseen}
	}
	defer cl.asLinks(links)()
	for i, v := range ins {
		if i == 32 {
			break
		}
		line := repl.ReplaceAllLiteralString(tmpl, v)
		if !any.MatchString(tmpl) && !optHas(opts, "--pipe", "--pipepart") {
			line += " " + v
		}
		cl.shellIn(line, cx)
	}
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
		if cl.pe.remote && (follow || hasGlob(v)) {
			// On a host, what a pattern matches and where a link leads are
			// not known here.
			out = append(out, "")
		}
		if hasGlob(v) {
			matches := cl.globPaths(abs)
			parents := map[string]bool{}
			for i, m := range matches {
				if i >= 256 {
					break
				}
				deep := follow || hasGlob(path.Dir(abs))
				out = append(out, cl.pe.reached(m, deep))
				parents[cl.pe.realPath(path.Dir(m))] = true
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
		if cl.throughCopy(abs, follow) {
			out = append(out, "") // through a link a copy keeps, to where nobody knows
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

// find judges find's starts, tests and actions. The command an -exec or
// -execdir action runs is judged for each start folder with {} standing
// for what find meets there (see placeholder), in a folder Kyro does not
// know for -execdir.
func (cl *classifier) find(args []arg, cx *cmdCtx) result {
	sc := cx.sc
	r := result{cat: CatShell, ro: true, secrets: true}
	i := 0
	// -L, -H or -follow: links are followed out of the start folders.
	follows := anyArg(args, "-follow")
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
		if cl.mayBeOption(a) {
			// A start folder that may begin the tests and actions.
			r.meet(CatUnclear)
			r.ro = false
		}
		starts = append(starts, a)
	}
	if len(starts) == 0 {
		starts = []arg{{val: ".", known: true}}
	}
	deletes, reads := false, false
	for expr := i; i < len(args); i++ {
		a := args[i]
		if !a.known {
			// Where a test or an action goes: it may be -delete or -exec.
			if cl.mayBeOption(a) {
				r.meet(CatUnclear)
				r.ro = false
			}
			continue
		}
		switch a.val {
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
			ic := &cmdCtx{src: cx.src, sc: sc, shellInit: cx.shellInit}
			if a.val == "-execdir" || a.val == "-okdir" {
				ic = cl.inFolder(ic, arg{})
			}
			// The command reads find's standard input.
			_, given, _ := cl.stdinText(cx)
			for _, s := range starts {
				var ir result
				words, links := cl.placeholder(inner, s, !follows && findTyped(args[expr:i]), sc)
				cl.withUnseenIn(given, func() {
					defer cl.asLinks(links)()
					ir = cl.command(words, ic)
				})
				if ir.cat == CatDelete {
					deletes = true
				}
				r.merge(ir)
			}
			if len(inner) > 0 && inner[0].known && !nonReading[baseName(inner[0].val)] {
				reads = true
			}
			i = j
		case "-fprint", "-fprint0", "-fls", "-fprintf":
			r.ro = false
			if i+1 < len(args) {
				r.meet(cl.writeCat(args[i+1], sc))
				i++
			}
			if a.val == "-fprintf" {
				i++
			}
		default:
			i += findValues(a.val)
		}
	}
	if deletes {
		r.meet(CatDelete)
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
				r.kinds = r.kinds.without(CatDelete) // throwaway: not a delete to flag
			}
		}
	}
	if reads {
		for _, s := range starts {
			if cl.secretArg(s, sc) || cl.holdsSecretArg(s, sc) {
				r.meet(CatSecrets)
			}
		}
	}
	return r
}

// findTyped reports find's expression words, up to an action, holding a
// -type f or -type d test that is neither negated nor in brackets nor
// left by an -o after it: the action then never meets a link while none
// is followed.
func findTyped(words []arg) bool {
	typed, depth := false, 0
	for i := 0; i < len(words); i++ {
		switch v := words[i].val; {
		case !words[i].known:
		case v == "(":
			depth++
		case v == ")":
			depth--
		case v == "-o" || v == "-or" || v == ",":
			typed = typed && depth > 0
		case v == "-type" && i+1 < len(words):
			t := words[i+1]
			if i++; t.known && t.val != "" && strings.Trim(t.val, "fd,") == "" && depth == 0 &&
				!(i > 1 && words[i-2].known && (words[i-2].val == "!" || words[i-2].val == "-not")) {
				typed = true
			}
		}
	}
	return typed
}

// placeholder is words with {} in them standing for what find meets
// under start, start/{}, or for a start Kyro does not know a path it
// cannot place; links lists that path when it may be a link (see
// holdsLink and asLinks), unless noLinks says none is met.
func (cl *classifier) placeholder(words []arg, start arg, noLinks bool, sc *scope) (out []arg, links []string) {
	out = append(out, words...)
	abs, ok := cl.resolve(start, sc)
	val := strings.TrimSuffix(abs, "/") + "/{}"
	for i, w := range words {
		switch {
		case !w.known || !strings.Contains(w.val, "{}"):
		case !ok:
			out[i] = arg{word: w.word}
		default:
			out[i] = arg{val: strings.ReplaceAll(w.val, "{}", val), known: true, word: w.word}
			if !noLinks {
				noLinks = true // looked up once
				if cl.holdsLink(abs) {
					links = []string{val}
				}
			}
		}
	}
	return out, links
}

// asLinks notes each of paths, standing for what find meets in a folder
// that may hold a link, as a copy that may lead anywhere (see copies)
// until the function it returns is called: a write or a change of mode
// through one is unclear, a delete of one is not.
func (cl *classifier) asLinks(paths []string) func() {
	saved := map[string][]string{}
	for _, p := range paths {
		if _, ok := saved[p]; !ok {
			saved[p] = cl.copies[p]
		}
		cl.noteCopy(p, "")
	}
	return func() {
		for p, v := range saved {
			if v == nil {
				delete(cl.copies, p)
			} else {
				cl.copies[p] = v
			}
		}
	}
}

// maxLinkWalk is the most entries holdsLink reads in a folder and what it
// mirrors before it takes the folder to hold a link.
const maxLinkWalk = 4096

// holdsLink reports a path that is a link, or a folder that holds one now
// or may, as find meets them: among its first maxLinkWalk entries (past
// them, it may), read where a copy the line makes that keeps links mirrors
// it (see mirror), and in the copies the line makes in it (see within). A
// link in the folder itself to a path in it leads to what find meets
// there too; in a copy, one written as an absolute path leads out of it.
func (cl *classifier) holdsLink(abs string) bool {
	if cl.pe.remote {
		return true // a host's folders are not read here: one may hold a link
	}
	abs = path.Clean(abs)
	var todo []string
	for _, m := range cl.mirror(abs) {
		if m != "" {
			m = path.Join(cl.pe.realPath(path.Dir(m)), path.Base(m))
		}
		todo = append(todo, m)
	}
	copied := len(todo) != 1 || todo[0] != path.Join(cl.pe.realPath(path.Dir(abs)), path.Base(abs))
	for _, h := range cl.within(abs) {
		todo, copied = append(todo, h.src), true
	}
	n := 0
	for _, top := range todo {
		if top == "" {
			return true
		}
		if fi, err := lstatPath(top); err != nil {
			continue
		} else if fi.Mode()&os.ModeSymlink != 0 {
			return true
		}
		for dirs := []string{top}; len(dirs) > 0; {
			p := dirs[len(dirs)-1]
			dirs = dirs[:len(dirs)-1]
			es, _ := os.ReadDir(nativePath(p))
			for _, e := range es {
				cl.spend(1)
				q := p + "/" + e.Name()
				switch n++; {
				case n > maxLinkWalk:
					return true
				case e.Type()&os.ModeSymlink != 0:
					if t, err := readLink(q); err != nil || copied && path.IsAbs(t) || !under(cl.pe.realPath(q), top) {
						return true
					}
				case e.IsDir():
					dirs = append(dirs, q)
				}
			}
		}
	}
	return false
}

// script judges script: the typescript it writes (the file named, else
// ./typescript), the logs its options name, and what it runs: -c's string in
// a new shell, or, in the BSD form, the words after the file. util-linux
// reads options anywhere and BSD stops at the file, so both readings are
// judged.
func (cl *classifier) script(args []arg, cx *cmdCtx) result {
	args, ok := fullLongs(args, "cEIOTBmo", scriptLong)
	if !ok {
		return result{cat: CatUnclear}
	}
	r := result{cat: CatShell}
	write := func(a arg) { r.meet(cl.writeCat(a, cx.sc)) }
	pos, opts := positionals(args, "cEIOTBmo", "--command", "--log-io", "--log-in", "--log-out", "--log-timing", "--echo",
		"--logging-format", "--output-limit")
	for _, c := range optVals(opts, "-c", "--command") {
		if !c.known {
			r.cat = CatUnclear
		} else {
			cl.shellIn(c.val, cx)
		}
	}
	logs := optVals(opts, "-B", "-I", "-O", "-T", "--log-io", "--log-in", "--log-out", "--log-timing", "--timing")
	for _, a := range args {
		if a.known && strings.HasPrefix(a.val, "-t") && len(a.val) > 2 {
			logs = append(logs, arg{val: a.val[2:], known: true, word: a.word}) // -tFILE: timings
		}
	}
	for _, l := range logs {
		write(l)
	}
	switch {
	case len(pos) > 0:
		write(pos[0])
	case len(logs) == 0:
		write(arg{val: "typescript", known: true})
	}
	// BSD: script [-adeFkpqr] [-t time] [file [command ...]].
	i := 0
	for i < len(args) && args[i].known && strings.HasPrefix(args[i].val, "-") && args[i].val != "-" {
		v := args[i].val
		i++
		if v == "--" {
			break
		}
		for j := 1; j < len(v); j++ {
			if strings.IndexByte("tcEIOTBmo", v[j]) >= 0 {
				if j+1 == len(v) {
					i++
				}
				break
			}
		}
	}
	if i+1 < len(args) {
		write(args[i])
		ir := cl.command(args[i+1:], cx)
		r.merge(ir)
	}
	return r
}

// scriptLong, splitLong and csplitLong are the long options of script,
// split and csplit, each with whether it takes the next word as its value.
var (
	scriptLong = map[string]bool{"--append": false, "--command": true, "--echo": true, "--return": false, "--flush": false,
		"--force": false, "--log-io": true, "--log-in": true, "--log-out": true, "--log-timing": true, "--logging-format": true,
		"--output-limit": true, "--quiet": false, "--timing": false, "--help": false, "--version": false}
	splitLong = map[string]bool{"--suffix-length": true, "--additional-suffix": true, "--bytes": true, "--line-bytes": true,
		"--numeric-suffixes": false, "--hex-suffixes": false, "--elide-empty-files": false, "--filter": true, "--lines": true,
		"--number": true, "--separator": true, "--unbuffered": false, "--verbose": false, "--help": false, "--version": false}
	csplitLong = map[string]bool{"--suffix-format": true, "--prefix": true, "--keep-files": false, "--suppress-matched": false,
		"--digits": true, "--quiet": false, "--silent": false, "--elide-empty-files": false, "--help": false, "--version": false}
)

// split judges split: the files it writes, named by the prefix (the second
// operand, else x) in its folder, or the command --filter runs for each.
func (cl *classifier) split(args []arg, cx *cmdCtx) result {
	args, ok := fullLongs(args, "abClnpt", splitLong)
	if !ok {
		return result{cat: CatUnclear}
	}
	r := result{cat: CatShell}
	pos, opts := positionals(args, "abClnpt", "--suffix-length", "--bytes", "--line-bytes", "--lines", "--number",
		"--separator", "--additional-suffix", "--filter")
	if filters := optVals(opts, "--filter"); len(filters) > 0 {
		for _, f := range filters {
			if !f.known {
				r.cat = CatUnclear
			} else {
				cl.shellIn(f.val, cx)
			}
		}
		return r // the command gets each part on its input, in place of a file
	}
	prefix := arg{val: "x", known: true}
	if len(pos) > 1 {
		prefix = pos[1]
	}
	r.meet(cl.writeCat(prefix, cx.sc))
	return r
}

// csplit judges csplit: the parts it writes, named by the prefix (xx in
// its folder by default) followed by the suffix -b makes, which may itself
// hold a path.
func (cl *classifier) csplit(args []arg, sc *scope) result {
	args, ok := fullLongs(args, "bfn", csplitLong)
	if !ok {
		return result{cat: CatUnclear}
	}
	r := result{cat: CatShell}
	pos, opts := positionals(args, "bfn", "--suffix-format", "--prefix", "--digits")
	for _, b := range optVals(opts, "-b", "--suffix-format") {
		if !b.known || strings.Contains(b.val, "/") {
			return result{cat: CatUnclear}
		}
	}
	prefix := optVals(opts, "-f", "--prefix")
	if len(prefix) == 0 && len(pos) > 0 {
		prefix = []arg{{val: "xx", known: true}} // xx00, xx01... here
	}
	for _, p := range prefix {
		r.meet(cl.writeCat(p, sc))
	}
	return r
}

// mawkWords are mawk's -W words that change nothing Kyro judges.
var mawkWords = set("interactive", "i", "posix_space", "usage", "version", "v", "dump", "d", "sprintf", "random", "help", "h")

// inplaceFile reports a source gawk loads that is its inplace extension:
// inplace, inplace.awk, or a path to either.
func inplaceFile(v string) bool {
	return strings.TrimSuffix(path.Base(v), ".awk") == "inplace"
}

// awkLong are gawk's long options, each with whether it takes the next
// word as its value (those whose value is optional take one after "=").
var awkLong = map[string]bool{"--assign": true, "--bignum": false, "--characters-as-bytes": false, "--copyright": false,
	"--csv": false, "--debug": false, "--dump-variables": false, "--exec": true, "--field-separator": true, "--file": true,
	"--gen-pot": false, "--help": false, "--include": true, "--lint": false, "--lint-old": false, "--load": true,
	"--non-decimal-data": false, "--no-optimize": false, "--optimize": false, "--persist": false, "--posix": false,
	"--pretty-print": false, "--profile": false, "--re-interval": false, "--sandbox": false, "--source": true,
	"--trace": false, "--traditional": false, "--usage": false, "--use-lc-numeric": false, "--version": false}

// awk judges awk: gawk -i inplace (or --include=inplace) writes every file
// it reads, and -d, -p and -o write the variables, a profile or the
// program (to the file they name, else awkvars.out or awkprof.out here).
// Its program is not read. awk reads options up to its program (or first
// file), long ones cut short as getopt reads them and gawk's -W NAME as
// --NAME: an option Kyro does not know there, the debugger (-D), or a
// word Kyro cannot read with words after it (it could be -iinplace) is
// unclear.
func (cl *classifier) awk(base string, args []arg, sc *scope) result {
	r := result{cat: CatShell}
	unclear := result{cat: CatUnclear}
	write := func(a arg) { r.meet(cl.writeCat(a, sc)) }
	inplace, program := false, true
	// option acts on one option: its short letter, its value, and whether
	// it was given one.
	option := func(c byte, val arg, has bool) bool {
		switch c {
		case 'i':
			if !val.known || inplaceFile(val.val) {
				inplace = true
			}
		case 'f', 'e', 'E':
			program = false
			if c == 'f' && (!val.known || inplaceFile(val.val)) {
				inplace = true // the same source, read as a program file
			}
		case 'd':
			if !has {
				val = arg{val: "awkvars.out", known: true}
			}
			write(val)
		case 'p', 'o':
			if !has {
				val = arg{val: "awkprof.out", known: true}
			}
			write(val)
		case 'D', 'T':
			return false
		}
		return true
	}
	// letters are the long options' short letters (0 for none).
	letters := map[string]byte{"--include": 'i', "--file": 'f', "--source": 'e', "--exec": 'E', "--dump-variables": 'd',
		"--profile": 'p', "--pretty-print": 'o', "--debug": 'D', "--persist": 'T'}
	// long acts on --NAME[=VALUE] (from -W too); next gives the word after.
	long := func(v string, w *syntax.Word, next func() (arg, bool)) bool {
		name, val, eq := strings.Cut(v, "=")
		full := longOpt(name, awkLong)
		if full == "" {
			return false
		}
		o := arg{val: val, known: true, word: w}
		if !eq && awkLong[full] {
			var ok bool
			if o, ok = next(); !ok {
				return true // gawk refuses an option without its value
			}
		}
		return option(letters[full], o, eq || awkLong[full])
	}
	i := 0
loop:
	for ; i < len(args); i++ {
		a := args[i]
		if !a.known {
			if cl.mayBeOption(a) && i+1 < len(args) {
				return unclear
			}
			break
		}
		v := a.val
		next := func() (arg, bool) {
			if i+1 < len(args) {
				i++
				return args[i], true
			}
			return arg{}, false
		}
		switch {
		case v == "--":
			i++
			break loop
		case v == "-" || !strings.HasPrefix(v, "-"):
			break loop
		case strings.HasPrefix(v, "--"):
			if !long(v, a.word, next) {
				return unclear
			}
			continue
		}
		for j := 1; j < len(v); j++ {
			c := v[j]
			switch {
			case strings.IndexByte("bcCghIkMnNOPrsStVY", c) >= 0:
				continue
			case strings.IndexByte("eEfFilvW", c) >= 0:
				val := arg{val: v[j+1:], known: true, word: a.word}
				if val.val == "" {
					var ok bool
					if val, ok = next(); !ok {
						break loop
					}
				}
				if c == 'W' {
					// -W NAME is gawk's --NAME, cut short too (-W i is
					// --include); mawk's own -W words change nothing Kyro
					// judges, but exec names the program file.
					if !val.known {
						return unclear
					}
					wn, _, _ := strings.Cut(val.val, "=")
					switch {
					case base != "mawk" && longOpt("--"+wn, awkLong) != "":
						if !long("--"+val.val, a.word, next) {
							return unclear
						}
					case wn == "exec" || wn == "e":
						program = false
					case mawkWords[wn]:
					default:
						if !long("--"+val.val, a.word, next) {
							return unclear
						}
					}
				} else if !option(c, val, true) {
					return unclear
				}
				if c == 'E' {
					i++
					break loop // the last option gawk reads
				}
			case strings.IndexByte("dDLop", c) >= 0:
				if !option(c, arg{val: v[j+1:], known: true, word: a.word}, j+1 < len(v)) {
					return unclear
				}
			default:
				return unclear
			}
			break
		}
	}
	if !inplace {
		return r
	}
	pos := args[min(i, len(args)):]
	if program && len(pos) > 0 {
		pos = pos[1:]
	}
	for _, p := range pos {
		if p.known && strings.Contains(p.val, "=") && !strings.Contains(p.val, "/") {
			continue // var=value, set before the next file
		}
		r.meet(cl.writeCat(p, sc))
	}
	return r
}

// findValues is how many words after a find test or action are its value.
func findValues(v string) int {
	switch v {
	case "-name", "-iname", "-path", "-ipath", "-wholename", "-iwholename", "-regex", "-iregex", "-lname", "-ilname",
		"-type", "-xtype", "-user", "-group", "-uid", "-gid", "-perm", "-size", "-mtime", "-atime", "-ctime", "-mmin",
		"-amin", "-cmin", "-used", "-newer", "-anewer", "-cnewer", "-samefile", "-inum", "-links", "-maxdepth",
		"-mindepth", "-fstype", "-context", "-printf", "-regextype", "-files0-from":
		return 1
	}
	if strings.HasPrefix(v, "-newer") && len(v) == len("-newer")+2 {
		return 1 // -newerXY ref
	}
	return 0
}

// ddKeyed reports a dd operand that starts with a key written out other
// than of= (if=$f, bs=$n): it reads, or sets a size.
func ddKeyed(w *syntax.Word) bool {
	lead := ""
parts:
	for _, p := range w.Parts {
		switch x := p.(type) {
		case *syntax.Lit:
			if strings.Contains(x.Value, `\`) {
				break parts
			}
			lead += x.Value
		case *syntax.SglQuoted:
			if x.Dollar {
				break parts
			}
			lead += x.Value
		case *syntax.DblQuoted:
			for _, q := range x.Parts {
				l, ok := q.(*syntax.Lit)
				if !ok {
					break parts
				}
				lead += l.Value
			}
		default:
			break parts
		}
	}
	k, _, ok := strings.Cut(lead, "=")
	return ok && k != "" && k != "of"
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

// mv judges mv: what it moves keeps its links, as a deep copy does (see
// keepLinks).
func (cl *classifier) mv(args []arg, sc *scope) result {
	pos, opts := positionals(args, "tS", "--target-directory", "--suffix")
	dest, srcs := destSplit(pos, opts)
	r := result{cat: CatShell}
	cl.keepLinks(true, nil, srcs, dest, true, sc, func() {
		for _, d := range dest {
			if abs, ok := cl.resolve(d, sc); ok && abs == "/dev/null" {
				r.meet(CatDelete)
				continue
			}
			r.meet(cl.writeCat(d, sc))
		}
	})
	r.meet(cl.skillInto(srcs, dest, sc, false, len(optVals(opts, "-t", "--target-directory")) > 0))
	for _, s := range srcs {
		if abs, ok := cl.resolve(s, sc); ok && cl.pe.critical(abs, true) {
			return result{cat: CatDisaster}
		}
		cl.leaving(func() { r.meet(cl.writeCat(s, sc)) }) // out of a skill folder: gone from there, as rm is (see below)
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
		r.meet(CatDelete)
	}
	return r
}

// cp judges cp; a copy may keep links (-a, -d, -P, -r without -L, see
// keepLinks).
func (cl *classifier) cp(args []arg, sc *scope) result {
	pos, opts := positionals(args, "tS", "--target-directory", "--suffix")
	dest, srcs := destSplit(pos, opts)
	r := result{cat: CatShell, secrets: true}
	deep := optHas(opts, "-a", "--archive", "-r", "-R", "--recursive")
	keeps := !optHas(opts, "-L", "--dereference") && (deep || optHas(opts, "-d", "-P", "--no-dereference"))
	var parents func(arg) string
	if optHas(opts, "--parents") {
		parents = func(s arg) string { return cl.parentsPath(s, false) }
	}
	cl.keepLinks(keeps, parents, srcs, dest, deep, sc, func() {
		r.meet(cl.copyWrites(parents, srcs, dest, sc))
	})
	if parents == nil {
		r.meet(cl.skillInto(srcs, dest, sc, false, len(optVals(opts, "-t", "--target-directory")) > 0))
	}
	if optHas(opts, "-s", "--symbolic-link", "-l", "--link") {
		// Links, not copies: what is written through them later lands where
		// the sources are.
		cl.linked = true
		for _, s := range srcs {
			r.meet(cl.linkTarget(s, sc))
		}
	}
	for _, s := range srcs {
		if cl.secretArg(s, sc) || recursiveRead("cp", args) && cl.holdsSecretArg(s, sc) {
			r.meet(CatSecrets)
		}
	}
	return r
}

// copyWrites judges a copy's writes to its destinations and, with
// parents, to where each source it can read lands under them (cp
// --parents ../x/y d writes d/../x/y).
func (cl *classifier) copyWrites(parents func(arg) string, srcs, dests []arg, sc *scope) Category {
	cat := CatShell
	for _, d := range dests {
		cat = stricter(cat, cl.writeCat(d, sc))
		abs, ok := cl.resolve(d, sc)
		for _, s := range srcs {
			if ok && parents != nil && s.known {
				cat = stricter(cat, cl.writeCat(arg{val: path.Join(abs, parents(s)), known: true}, sc))
			}
		}
	}
	return cat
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
		r.meet(cl.writeCat(d, sc))
	}
	for _, s := range srcs {
		if cl.secretArg(s, sc) {
			r.meet(CatSecrets)
		}
	}
	return r
}

func (cl *classifier) ln(args []arg, sc *scope) result {
	pos, opts := positionals(args, "tS", "--target-directory", "--suffix")
	symbolic := optHas(opts, "-s", "--symbolic")
	r := result{cat: CatShell}
	var targets []arg
	linkDir, linkDirAlt := "", ""
	switch t := optVals(opts, "-t", "--target-directory"); {
	case len(t) > 0:
		targets = pos
		r.meet(cl.writeCat(t[0], sc))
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
		r.meet(cl.writeCat(link, sc))
		if abs, ok := cl.resolve(link, sc); ok {
			if fi, err := statPath(abs); err == nil && fi.IsDir() && !cl.pe.remote {
				linkDir = abs
			} else {
				linkDir = path.Dir(abs)
				if cl.pe.remote {
					// On a host Kyro cannot tell whether LINK is a folder
					// there: both places are judged.
					linkDirAlt = abs
				}
			}
		}
	}
	cl.linked = true
	if symbolic && len(targets) == 1 && len(pos) >= 2 && targets[0].known {
		// ln -s TARGET LINK: later paths through LINK lead to TARGET.
		link, t := pos[len(pos)-1], targets[0]
		if la, ok := cl.resolve(link, sc); ok && linkDir != "" {
			if cl.links == nil {
				cl.links = map[string]string{}
			}
			named := path.Join(la, path.Base(cl.pe.canon(t.val)))
			if fi, err := statPath(la); err == nil && fi.IsDir() && !cl.pe.remote {
				la = named
			}
			ta, taAlt := cl.abs(t.val, linkDir), cl.abs(t.val, linkDirAlt)
			if isAbsPath(t.val) || strings.HasPrefix(t.val, "~") {
				ta, _ = cl.resolve(t, sc)
				taAlt = ta
			}
			cl.links[la] = ta
			if linkDirAlt != "" {
				cl.links[named] = taAlt
			}
		}
	}
	for _, t := range targets {
		if !t.known {
			r.meet(CatUnclear) // a link to somewhere nobody can read
			continue
		}
		var abs string
		if symbolic && !isAbsPath(t.val) && !strings.HasPrefix(t.val, "~") {
			if linkDir == "" {
				r.meet(CatUnclear)
				continue
			}
			abs = cl.abs(t.val, linkDir)
			if linkDirAlt != "" {
				r.meet(cl.lnTargetCat(cl.abs(t.val, linkDirAlt)))
			}
		} else if a, ok := cl.resolve(t, sc); ok {
			abs = a
		} else {
			r.meet(CatUnclear)
			continue
		}
		r.meet(cl.lnTargetCat(abs))
	}
	return r
}

// lnTargetCat judges the path a new link leads to: one of Kyro's own
// files, or one outside the project and the temp folders.
func (cl *classifier) lnTargetCat(abs string) Category {
	c := CatShell
	if cl.pe.kyroFile(abs) {
		cl.ownHits++
		c = stricter(c, CatKyro)
	}
	if !cl.pe.inside(abs) && !cl.pe.isTemp(abs) && !devSink(abs) || cl.pe.configFile(abs) {
		c = stricter(c, CatSystem)
	}
	return c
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
	// A word Kyro cannot read may be -i: sed reads options anywhere. As
	// the script, followed by one word at most, it would leave no file to
	// change.
	words, _ := positionals(args, "efl", "--expression", "--file", "--line-length")
	if !script && len(words) > 0 && len(words) <= 2 {
		words = words[1:]
	}
	for _, w := range words {
		if cl.mayBeOption(w) {
			r.cat = CatUnclear
		}
	}
	if !inPlace {
		return r
	}
	pos, _ := positionals(args, "eflsE", "--expression", "--file", "--line-length")
	if !script && len(pos) > 0 {
		pos = pos[1:]
	}
	for _, p := range pos {
		r.meet(cl.writeCat(p, sc))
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
			r.meet(cl.writeUnknown(t, sc))
			continue
		}
		if recursive && cl.pe.critical(abs, false) {
			return result{cat: CatDisaster}
		}
		if cl.pe.kyroFile(abs) {
			cl.ownHits++
			r.meet(CatKyro)
		} else if c := cl.reachCat(abs); c != "" {
			r.meet(c)
		}
		cl.countProjWrite(abs)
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

// Git configuration keys that make git run other programs (protocol.*
// can allow ext:: addresses, which run a command).
var riskyGitKeys = []string{
	"alias.", "pager", "editor", "sshcommand", "fsmonitor", "hookspath", "askpass", "gitproxy",
	"helper", "external", "program", "textconv", "command", "driver", "cmd", "filter.", "proxy",
	"exec", "receivepack", "uploadpack", "include", "difffilter", "smtpserver", "browser", "httpd",
	"protocol.",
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
	if cl.configHome(cx) {
		return result{cat: CatUnclear} // a global configuration Kyro cannot read
	}
	pw := cl.projWrites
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
	if sub == "archive" {
		// The commit's files, links kept, for which its work tree stands.
		_, opts := positionals(rest, "o", "--output", "--format", "--prefix", "--remote", "--exec")
		rel, srcs := ".", []string{""}
		if sc.known && len(optVals(opts, "--remote")) == 0 {
			srcs = cl.mirrorReal(sc.cwd)
		}
		if p := optVals(opts, "--prefix"); len(p) > 0 && p[len(p)-1].known {
			rel = strings.TrimLeft(path.Clean(p[len(p)-1].val), "/")
		}
		for _, src := range srcs {
			cl.archived = append(cl.archived, archived{rel, src})
		}
	}
	switch sub {
	case "status", "log", "diff", "show", "shortlog", "describe", "rev-parse", "ls-files", "ls-tree",
		"blame", "annotate", "grep", "cat-file", "show-ref", "for-each-ref", "rev-list", "merge-base",
		"name-rev", "count-objects", "whatchanged", "show-branch", "cherry", "version", "help", "var",
		"check-ignore", "check-attr", "verify-commit", "verify-tag", "range-diff":
		r.ro = !anyFlag(rest, "", "--output", "--open-files-in-pager", "--ext-diff") && !(sub == "grep" && anyFlag(rest, "O"))
		if sub == "grep" && anyFlag(rest, "O", "--open-files-in-pager") {
			r.cat = CatUnclear // runs the pager it is given on the files it finds
		}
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
		var also kindSet
		r.cat, also = gitPush(rest)
		r.kinds |= also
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
		// one outside the project is someone else's. One that leaves its
		// files as they are (git -C .pi/skills/x fetch) puts nothing in a
		// skill folder.
		keeps := gitKeepsTree(sub, rest)
		writes := func() {
			r.meet(cl.writeCat(arg{val: ".", known: true}, &sc))
			for _, e := range elsewhere {
				r.meet(cl.writeCat(e, &sc))
			}
		}
		if keeps {
			cl.leaving(writes)
		} else {
			writes()
		}
		if keeps {
			cl.projWrites = pw // judged as a write, but the files stay as they are
		}
	}
	dests, tree, srcs := cl.gitDests(sub, rest, &sc)
	for _, d := range dests {
		r.meet(cl.writeCat(d, &sc))
	}
	if tree {
		if abs, ok := cl.resolve(dests[len(dests)-1], &sc); ok {
			for _, src := range srcs {
				cl.noteCopy(abs, src)
			}
		}
	}
	if sub == "clone" || sub == "submodule" || sub == "fetch" || sub == "pull" {
		_, opts := positionals(rest, "uc", "--upload-pack", "--config")
		for _, o := range opts {
			if o.name == "-u" || o.name == "--upload-pack" {
				r.meet(CatUnclear) // runs a program of its choosing
			}
			if (o.name == "-c" || o.name == "--config") && riskyGitConfig(o.val) {
				r.meet(CatUnclear)
			}
		}
	}
	if (r.cat == CatDiscard || r.cat == CatDelete) && !redirected && cl.scratchGit(sub, rest, &sc) {
		r.cat = CatShell // a throwaway copy in Kyro's scratch folder
		r.kinds = r.kinds.without(CatDiscard).without(CatDelete)
	}
	if r.cat == CatDiscard && !redirected && onlyBytecode(sub, rest) {
		r.cat = CatShell // compiled caches the next run writes again
		r.kinds = r.kinds.without(CatDiscard)
		cl.projWrites = pw
	}
	return r
}

// gitKeepsTree reports a git command that writes the repository it runs in
// but changes none of the files there: apply that only checks or
// summarises, commit --dry-run, fetch, worktree add (the new worktree is
// judged on its own), and diff, log or show writing --output (judged as a
// destination).
func gitKeepsTree(sub string, rest []arg) bool {
	switch sub {
	case "diff", "log", "show":
		return true
	case "apply":
		return anyArg(rest, "--check", "--stat", "--numstat", "--summary") && !anyArg(rest, "--apply")
	case "commit":
		return anyArg(rest, "--dry-run")
	case "fetch":
		return true
	case "worktree":
		return first(rest) == "add"
	}
	return false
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
// file, format-patch's folder, --output. With tree set, the last is a new
// work tree, which holds the links the repository it checks out holds:
// srcs are that repository's real paths (see mirror), "" for one
// elsewhere or that Kyro cannot read (see copies).
func (cl *classifier) gitDests(sub string, rest []arg, sc *scope) (out []arg, tree bool, srcs []string) {
	srcs = []string{""}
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
		tree = len(pos) > 0
		if a := first(pos); tree && pos[0].known && (!strings.Contains(a, "://") || strings.HasPrefix(a, "file://")) && !remoteSpec(a) {
			if abs, ok := cl.resolve(arg{val: strings.TrimPrefix(a, "file://"), known: true}, sc); ok {
				srcs = cl.mirrorReal(abs)
			}
		}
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
				out, tree = append(out, pos[0]), true
				if sc.known && cl.pe.inside(sc.cwd) {
					srcs = []string{cl.pe.realRoot} // the project's own repository
				}
			}
		}
	case "submodule":
		if first(skipOpts(rest)) == "add" {
			pos, _ := positionals(skipOpts(rest)[1:], "b", "--branch", "--name", "--reference", "--depth")
			if len(pos) >= 2 {
				out, tree = append(out, pos[1]), true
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
	return out, tree, srcs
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

// gitPush judges a push by its words: a forced or deleting push throws
// away what is there and sends out too, which it notes among the kinds.
func gitPush(rest []arg) (Category, kindSet) {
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
		return CatShell, 0
	case force:
		return CatDiscard, kindSet(0).add(CatLeave)
	}
	return CatLeave, 0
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
			if cl.pe.remote {
				return CatDiscard // a host's files are not looked up here: it may be a path
			}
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
		if (r.Op == rdrOutOp || r.Op == appOutOp || r.Op == rdrClobOp || r.Op == rdrAllOp) && (r.N == nil || fdIs(r.N, "1")) {
			if a := cl.wordArg(cfg, r.Word); a.known {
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
	sends := false // data or a method that changes something: it leaves unless only this computer gets it
	var urls []arg
	urls = append(urls, pos...)
	for _, o := range opts {
		switch o.name {
		case "--mail-rcpt", "--mail-from", "-K", "--config":
			r.meet(CatLeave)
		case "-d", "-F", "-T", "--json", "--form", "--form-string", "--upload-file":
			sends = true
		case "-X", "--request":
			m := strings.ToUpper(o.val.val)
			if !o.val.known || m != "GET" && m != "HEAD" && m != "OPTIONS" {
				sends = true
			}
		case "-o", "--output":
			r.meet(cl.writeCat(o.val, sc))
			cl.recordDownload(o.val, sc)
		case "-D", "--dump-header", "-c", "--cookie-jar":
			if o.val.val != "-" {
				r.meet(cl.writeCat(o.val, sc))
			}
		case "--output-dir":
			outDir = o.val.val
			r.meet(cl.writeCat(o.val, sc))
		case "-O", "--remote-name", "--remote-name-all":
			remoteName = true
		case "--url":
			urls = append(urls, o.val)
		default:
			if strings.HasPrefix(o.name, "--data") {
				sends = true
			}
		}
	}
	if sends && !cl.loopbackOnly(urls, opts) {
		r.meet(CatLeave)
	}
	if remoteName {
		for _, u := range urls {
			if b := urlBase(u.val); u.known && b != "" && b != "." && b != "/" {
				p := b
				if outDir != "" {
					p = path.Join(outDir, b)
				}
				r.meet(cl.namedWrite(arg{val: p, known: true}, sc))
				cl.recordDownload(arg{val: p, known: true}, sc)
			}
		}
	}
	for _, t := range cl.stdoutTargets(cx) {
		cl.recordDownload(t, sc)
	}
	return r
}

// loopbackOnly reports whether curl surely talks to this computer alone,
// so what it sends never leaves it (a test's POST to the agent's own
// server): every address it is given is on localhost, 127.0.0.1 or ::1
// (loopbackURL), no option sends it anywhere else (a proxy, --resolve or
// --connect-to, a redirect followed, a socket) and the line sets no proxy
// for it.
func (cl *classifier) loopbackOnly(urls []arg, opts []opt) bool {
	if len(urls) == 0 {
		return false
	}
	for _, o := range opts {
		switch n := o.name; {
		case n == "-x", n == "-L", n == "--location", n == "--location-trusted", n == "--resolve", n == "--connect-to",
			n == "--unix-socket", n == "--abstract-unix-socket", n == "--preproxy",
			strings.HasPrefix(n, "--proxy"), strings.HasPrefix(n, "--socks"):
			return false
		}
	}
	if cl.scan == nil || cl.scan.poisoned {
		return false
	}
	for name := range cl.scan.sets {
		if strings.Contains(strings.ToLower(name), "proxy") {
			return false
		}
	}
	for _, u := range urls {
		if !cl.loopbackURL(u) {
			return false
		}
	}
	return true
}

// loopbackURL reports whether an address curl is given names this
// computer: localhost, 127.0.0.1 or [::1], over http or https or with no
// scheme, with no user before the host. One holding $KYRO_PORT, the port
// Kyro gives every command, is read with a number in its place.
func (cl *classifier) loopbackURL(a arg) bool {
	u := a.val
	if !a.known {
		var ok bool
		if u, ok = cl.portWord(a.word); !ok {
			return false
		}
	}
	if scheme, rest, ok := strings.Cut(u, "://"); ok {
		if s := strings.ToLower(scheme); s != "http" && s != "https" {
			return false
		}
		u = rest
	}
	if i := strings.IndexAny(u, "/?#"); i >= 0 {
		u = u[:i]
	}
	host, port := u, ""
	if strings.HasPrefix(u, "[") {
		end := strings.IndexByte(u, ']')
		if end < 0 {
			return false
		}
		host, port = u[1:end], u[end+1:]
		if port != "" && port[0] != ':' {
			return false
		}
		port = strings.TrimPrefix(port, ":")
	} else {
		host, port, _ = strings.Cut(u, ":")
	}
	if strings.Trim(port, "0123456789") != "" {
		return false
	}
	switch strings.ToLower(host) {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	return false
}

// portWord is a word written out but for $KYRO_PORT (or ${KYRO_PORT}),
// with a port number in its place: Kyro sets it for every command, so an
// address it is in stays the one written. ok is false for any other part
// that is not written out, a glob or brace outside quotes, and where the
// line, or the line that started this shell, may set KYRO_PORT itself.
func (cl *classifier) portWord(w *syntax.Word) (string, bool) {
	if w == nil || cl.depth > 1 || cl.scan == nil || cl.scan.poisoned || cl.scan.sets["KYRO_PORT"]+cl.scan.unsets["KYRO_PORT"] > 0 {
		return "", false
	}
	var b strings.Builder
	var add func(parts []syntax.WordPart, quoted bool) bool
	add = func(parts []syntax.WordPart, quoted bool) bool {
		for _, p := range parts {
			switch x := p.(type) {
			case *syntax.Lit:
				if strings.Contains(x.Value, `\`) || !quoted && strings.ContainsAny(x.Value, "{}*?[]~") {
					return false
				}
				b.WriteString(x.Value)
			case *syntax.SglQuoted:
				if x.Dollar {
					return false
				}
				b.WriteString(x.Value)
			case *syntax.DblQuoted:
				if !add(x.Parts, true) {
					return false
				}
			case *syntax.ParamExp:
				if x.Param == nil || x.Param.Value != "KYRO_PORT" || x.Flags != nil || x.Excl || x.Length || x.Width || x.IsSet ||
					x.NestedParam != nil || x.Index != nil || len(x.Modifiers) > 0 || x.Slice != nil || x.Repl != nil || x.Names != 0 || x.Exp != nil {
					return false
				}
				b.WriteString("8100")
			default:
				return false
			}
		}
		return true
	}
	if !add(w.Parts, false) {
		return "", false
	}
	return b.String(), true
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
			r.meet(CatLeave)
		case "--method":
			m := strings.ToUpper(o.val.val)
			if !o.val.known || m != "GET" && m != "HEAD" && m != "OPTIONS" {
				r.meet(CatLeave)
			}
		case "-e", "--execute":
			lv := strings.ToLower(o.val.val)
			if !o.val.known || strings.Contains(lv, "post") || strings.Contains(lv, "method") || strings.Contains(lv, "body") {
				r.meet(CatLeave)
			}
		case "-O", "--output-document":
			explicit = true
			if o.val.val != "-" {
				r.meet(cl.writeCat(o.val, sc))
				cl.recordDownload(o.val, sc)
			}
		case "-o", "-a", "--output-file", "--append-output", "--save-cookies":
			r.meet(cl.writeCat(o.val, sc))
		case "-P", "--directory-prefix":
			dir = o.val.val
			r.meet(cl.writeCat(o.val, sc))
		}
	}
	if !explicit {
		for _, u := range pos {
			if b := urlBase(u.val); u.known && b != "" && b != "." && b != "/" {
				p := b
				if dir != "" {
					p = path.Join(dir, b)
				}
				r.meet(cl.namedWrite(arg{val: p, known: true}, sc))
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
			r.meet(cl.writeCat(dest, sc))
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
			r.meet(CatLeave)
		}
	}
	if len(pos) >= 2 {
		dest := pos[len(pos)-1]
		if !dest.known || !remoteSpec(dest.val) && !strings.HasPrefix(dest.val, "rsync://") {
			// -a and -l copy links as links (see keepLinks).
			keeps := anyFlag(args, "al", "--archive", "--links") && !anyFlag(args, "L", "--copy-links")
			var parents func(arg) string
			if anyFlag(args, "R", "--relative") {
				parents = func(s arg) string { return cl.parentsPath(s, true) }
			}
			srcs := pos[:len(pos)-1]
			cl.keepLinks(keeps, parents, srcs, pos[len(pos)-1:], anyFlag(args, "ar", "--archive", "--recursive"), sc, func() {
				r.meet(cl.copyWrites(parents, srcs, pos[len(pos)-1:], sc))
			})
			if parents == nil {
				r.meet(cl.skillInto(srcs, pos[len(pos)-1:], sc, true, true)) // a folder's copy lands in it, made or not
			}
			if abs, ok := cl.resolve(dest, sc); ok && deletes && cl.pe.critical(abs, true) {
				r.cat = CatDisaster
			}
		}
	}
	return r
}

// keepLinks judges a copy's writes to its destinations (write) and, for
// a copy that keeps links (keeps; deep when it copies folders), notes each
// destination as a copy of what its sources hold and of the copies the
// line makes they hold (see linkSource and copies): a later write or
// delete in the line under it may go through a link a source holds. With
// parents (cp --parents, rsync -R), each source lands at that path under
// the destination. None of the copy's own writes is then a plan file.
func (cl *classifier) keepLinks(keeps bool, parents func(arg) string, srcs, dests []arg, deep bool, sc *scope, write func()) {
	type source struct {
		src      string // what the copy mirrors, "" for what may lead anywhere
		name     string // where a folder destination holds it
		rel      string // for a copy it holds, its path from there
		contents bool   // a pattern's matches, which the destination holds
		self     bool   // a pattern's match: the copy is the destination itself when that is no folder
	}
	var from []source
	for _, s := range srcs {
		if !keeps {
			break
		}
		name := path.Base(cl.pe.canon(s.val))
		found, held, contents := cl.linkSource(s, sc, deep)
		at := ""
		switch {
		case parents != nil && contents:
			at = path.Dir(parents(s))
		case parents != nil:
			at = parents(s)
		case !contents:
			at = name
		}
		for _, src := range found {
			from = append(from, source{src: src, name: at, contents: contents})
			if !contents || src == "" || parents != nil {
				continue
			}
			// Each match the pattern has now that a copy keeps as it is: a
			// link, or a folder in a deep copy.
			if cl.pe.remote {
				from = append(from, source{self: true}) // a match on a host may be a link
				continue
			}
			for _, m := range cl.globPaths(path.Join(src, name)) {
				switch fi, err := lstatPath(m); {
				case err != nil:
				case fi.Mode()&os.ModeSymlink != 0:
					from = append(from, source{self: true})
				case deep && fi.IsDir():
					from = append(from, source{src: m, self: true})
				}
			}
		}
		for _, h := range held {
			from = append(from, source{src: h.src, name: at, rel: h.rel, contents: contents})
		}
	}
	if len(from) == 0 {
		write()
		return
	}
	cl.writesAs(planNever, write)
	for _, d := range dests {
		abs, ok := cl.resolve(d, sc)
		if !ok {
			continue
		}
		fi, err := statPath(abs)
		note := func(dir bool) {
			for _, h := range from {
				named := h.name != "" && h.name != "." && h.name != ".." && h.name != "/"
				switch {
				case h.self:
					if !dir {
						cl.noteCopy(abs, h.src)
					}
				case h.contents:
					cl.noteCopy(path.Join(abs, h.name, h.rel), h.src)
				case h.src != "" || h.rel != "":
					// A folder, or a copy it holds: the destination is the copy,
					// or holds it by name (cp -r a b makes b/a when b is a
					// folder; rsync -a a/ b fills b).
					if parents == nil || !named {
						cl.noteCopy(path.Join(abs, h.rel), h.src)
					}
					if named {
						cl.noteCopy(path.Join(abs, h.name, h.rel), h.src)
					}
				case parents != nil || dir && named:
					cl.noteCopy(path.Join(abs, h.name), "")
				default:
					cl.noteCopy(abs, "")
				}
			}
		}
		// A host's folders are not looked up here: there the destination
		// is judged both as a folder and as a file.
		note(err == nil && fi.IsDir() && !cl.pe.remote)
		if cl.pe.remote {
			note(true)
		}
	}
}

// parentsPath is where cp --parents (or, with marker, rsync -R) puts a
// source under its destination: its path as written, for rsync from a
// /./ in it on.
func (cl *classifier) parentsPath(s arg, marker bool) string {
	v := cl.pe.canon(s.val)
	if _, after, ok := strings.Cut(v, "/./"); ok && marker {
		v = after
	}
	return strings.TrimLeft(path.Clean(v), "/")
}

// linkSource says what a source of a copy that keeps links holds, read as
// the copy reads it (its folder followed through links, its last part
// not): found lists the real paths its copy mirrors when it may hold a
// link (a folder, for a deep copy), "" for one that may lead anywhere: a
// link itself, a source Kyro cannot read, or a pattern in a folder's part.
// A source in a copy the line makes is read where that copy mirrors it
// (see mirror), and for a deep copy, held lists the copies the line makes
// in it (see within). A pattern in the last part (template/*) mirrors its
// folder, and its matches land in the destination (contents).
func (cl *classifier) linkSource(s arg, sc *scope, deep bool) (found []string, held []archived, contents bool) {
	if !s.known || s.val == "" || !sc.known && !isAbsPath(s.val) && !strings.HasPrefix(s.val, "~") {
		return []string{""}, nil, false
	}
	raw := cl.pe.joined(s.val, sc.cwd)
	if n := strings.Count(raw, "/"); n > maxParts {
		panic(errTooDeep)
	} else {
		cl.spend(n)
	}
	i := strings.LastIndex(raw, "/")
	contents = s.word != nil && cl.unquotedGlob(s.word)
	if contents && hasGlob(raw[:i]) {
		return []string{""}, nil, false
	}
	if deep {
		read := path.Clean(raw)
		if contents {
			read = path.Clean(raw[:i] + "/")
		}
		held = cl.within(read)
	}
	reads := []string{raw}
	if m := cl.mirror(path.Clean(raw)); len(m) != 1 || m[0] != path.Clean(raw) {
		reads = m
	}
	for _, r := range reads {
		if r == "" {
			return []string{""}, held, false
		}
		j := strings.LastIndex(r, "/")
		dir, base := cl.pe.realPath(r[:j]+"/"), r[j+1:]
		if contents {
			found = append(found, dir)
			continue
		}
		p := path.Join(dir, base)
		if base == "" || base == "." || base == ".." {
			p = cl.pe.realPath(r) // a folder named as one, which is followed
		}
		if cl.pe.remote {
			return []string{""}, held, false // a source on a host may be a link
		}
		switch fi, err := lstatPath(p); {
		case err != nil:
		case fi.Mode()&os.ModeSymlink != 0:
			return []string{""}, held, false
		case deep && fi.IsDir():
			found = append(found, p)
		}
	}
	return found, held, contents
}

// mirror lists what reading p reads, p being a clean path: p itself or,
// for a p in a copy the line makes that keeps links (see copies), the same
// path in each source that copy mirrors, mapped again while it is in one
// too, at most maxDepth times; "" for one that may lead anywhere.
func (cl *classifier) mirror(p string) []string {
	out := []string{p}
	for range maxDepth {
		var next []string
		seen, moved := map[string]bool{}, false
		add := func(q string) {
			if !seen[q] {
				seen[q] = true
				next = append(next, q)
			}
		}
		for _, q := range out {
			hit := false
			for dest, srcs := range cl.copies {
				cl.spend(1)
				if !under(q, dest) {
					continue
				}
				for _, s := range srcs {
					if s == "" {
						return []string{""}
					}
					if m := path.Join(s, strings.TrimPrefix(q[len(dest):], "/")); m != q {
						hit = true
						add(m)
					}
				}
			}
			if !hit {
				add(q)
			}
			moved = moved || hit
		}
		if out = next; !moved {
			return out
		}
	}
	return []string{""}
}

// mirrorReal is what mirror lists, each with its links followed.
func (cl *classifier) mirrorReal(p string) []string {
	out := cl.mirror(path.Clean(p))
	for i, m := range out {
		if m != "" {
			out[i] = cl.pe.realPath(m)
		}
	}
	return out
}

// within lists the copies the line makes that keep links inside the
// folder p (see copies), other than p itself, as a copy of p holds them
// too: each with its path from p and what it mirrors.
func (cl *classifier) within(p string) []archived {
	var out []archived
	for dest, srcs := range cl.copies {
		cl.spend(1)
		if dest == p || !under(dest, p) {
			continue
		}
		for _, s := range srcs {
			out = append(out, archived{strings.TrimPrefix(dest[len(p):], "/"), s})
		}
	}
	return out
}

// noteCopy notes dest as a copy of src that keeps links (see copies).
func (cl *classifier) noteCopy(dest, src string) {
	cl.spend(1)
	if cl.copies == nil {
		cl.copies = map[string][]string{}
	}
	old := cl.copies[dest]
	cl.copies[dest] = append(old[:len(old):len(old)], src)
}

// throughCopy reports a path under a copy the line makes that keeps links
// (see copies) that may lead through a link: mapped back to the copy's
// source, a part of it there is a link (with last, its own last part too,
// as a write follows it), or the source is one Kyro cannot read. A pattern
// is matched where the source is. The copy itself, without last, is not.
func (cl *classifier) throughCopy(abs string, last bool) bool {
	for dest, srcs := range cl.copies {
		if !under(abs, dest) || abs == dest && !last {
			continue
		}
		if cl.pe.remote {
			return true // links on a host are not looked up here
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(abs, dest), "/")
		for _, src := range srcs {
			cl.spend(1)
			if src == "" {
				return true
			}
			p := path.Join(src, rel)
			ps := []string{p}
			if hasGlob(rel) {
				ps = cl.globPaths(p)
			}
			for _, p := range ps {
				if !last {
					p = path.Dir(p)
				}
				if cl.pe.realPath(p) != p {
					return true
				}
			}
		}
	}
	return false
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
	case "unshare":
		r.cat = CatUnclear // podman unshare runs a command as the user's own root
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
	for _, pos := range verbStarts(args, "nsl", "--namespace", "--context", "--cluster", "--kubeconfig", "--server", "--user", "--token", "--selector", "--output") {
		switch first(pos) {
		case "apply", "delete", "rollout", "create", "replace", "patch", "scale", "edit", "drain", "cordon",
			"uncordon", "taint", "label", "annotate", "set", "expose", "run", "exec", "cp", "autoscale",
			"certificate", "debug", "attach":
			return result{cat: CatLeave}
		}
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
	for _, pos := range verbStarts(args, "wC", "--prefix", "--workspace", "--filter", "--cwd", "--dir", "--registry", "--tag", "--otp", "--access", "--loglevel", "--userconfig") {
		r.meet(jsVerb(base, args, pos))
	}
	return r
}

// jsVerb judges a JavaScript package manager's subcommand, the first of
// pos.
func jsVerb(base string, args, pos []arg) Category {
	global := anyFlag(args, "g", "--global") || contains(vals(args), "--location=global")
	sub := strings.ToLower(first(pos))
	next := ""
	if len(pos) > 1 && pos[1].known {
		next = strings.ToLower(pos[1].val)
	}
	if base == "yarn" && sub == "global" {
		if contains([]string{"add", "remove", "upgrade", "upgrade-interactive"}, next) {
			return CatSystem
		}
		return CatShell
	}
	deployish := func(s string) bool {
		return strings.Contains(s, "deploy") || strings.Contains(s, "publish")
	}
	switch {
	case sub == "publish" || sub == "unpublish" || sub == "deprecate" || sub == "dist-tag" || sub == "owner":
		return CatLeave
	case sub == "npm" && next == "publish":
		return CatLeave
	case sub == "run" || sub == "run-script" || sub == "rum" || sub == "urn":
		if deployish(next) {
			return CatLeave
		}
	case base == "pnpm" && sub == "deploy":
		// pnpm's own deploy copies a package into a local folder.
	case base != "npm" && sub != "" && !jsBuiltins[sub]:
		if deployish(sub) {
			return CatLeave
		}
	}
	if global && !contains([]string{"ls", "list", "ll", "la", "root", "prefix", "outdated", "view", "info", "show", "bin", "doctor", "explain", "why", "search", "help"}, sub) {
		return CatSystem
	}
	return CatShell
}

func pip(args []arg) result {
	for _, pos := range verbStarts(args, "rcetif", "--requirement", "--constraint", "--editable", "--target", "--prefix", "--root", "--index-url", "--extra-index-url", "--find-links", "--python", "--src", "--upgrade-strategy", "--platform") {
		switch first(pos) {
		case "install", "uninstall":
			return result{cat: CatSystem}
		}
	}
	return result{cat: CatShell}
}

func uv(args []arg) result {
	r := result{cat: CatShell}
	for _, pos := range verbStarts(args, "") {
		switch first(pos) {
		case "publish":
			r.meet(CatLeave)
		case "pip":
			if len(pos) > 1 && (pos[1].val == "install" || pos[1].val == "uninstall") && anyArg(args, "--system") {
				r.meet(CatSystem)
			}
		case "tool":
			if len(pos) > 1 && contains([]string{"install", "uninstall", "upgrade"}, pos[1].val) {
				r.meet(CatSystem)
			}
		}
	}
	return r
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
				if body, ok := cl.hdocText(cfg, r); ok {
					out = append(out, body)
				} else if r.Hdoc != nil {
					out = append(out, text(cx.src, r.Hdoc.Pos(), r.Hdoc.End()))
				}
			case wordHdocOp:
				if a := cl.wordArg(cfg, r.Word); a.known {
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

package sandbox

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	refusal    = regexp.MustCompile(`(?i)permission denied|read-only file system|operation not permitted|device or resource busy|\bE(ACCES|ROFS|PERM|BUSY)\b`)
	quotedName = regexp.MustCompile("'([^']+)'|\"([^\"]+)\"|`([^`']+)['`]|‘([^’]+)’")
	nakedName  = regexp.MustCompile(`[^\s'"` + "`" + `:;,()\[\]]*/[^\s'"` + "`" + `:;,()\[\]]*`)
)

// Denied is a sentence for a failed command whose output shows that the
// sandbox stopped it ("" when it did not, as far as can be told). dir is
// the folder the command ran in. It names the path where the output does,
// and says "may" where the output leaves it open.
func (b *Box) Denied(output, dir string) string {
	if !b.Enforced() {
		return ""
	}
	return b.denied(output, dir)
}

func (b *Box) denied(output, dir string) string {
	output = output[max(0, len(output)-64<<10):] // an error is near the end
	if strings.Contains(output, `"no new privileges" flag is set`) {
		return "The sandbox stopped sudo: a command in it cannot gain rights."
	}
	if strings.Contains(output, "Bad owner or permissions on /etc/ssh/") {
		return "The sandbox stopped ssh: in it, the system's own ssh settings do not show as root's, and ssh refuses them."
	}
	p := b.policy()
	may := false
	for _, line := range strings.Split(output, "\n") {
		if !refusal.MatchString(line) || strings.Contains(line, "publickey") {
			continue
		}
		names := namesIn(line)
		open := len(names) == 0 // the line names no path
		for _, name := range names {
			f := name
			if !filepath.IsAbs(f) {
				f = filepath.Join(dir, f)
			}
			f = realPath(f)
			_, err := os.Lstat(f)
			switch {
			case !p.allows(f) && couldWrite(f):
				return "The sandbox stopped a write to " + f + "."
			case err != nil && !filepath.IsAbs(name):
				open = true // the command may have been in another folder
			}
		}
		may = may || open
	}
	if may {
		return "The sandbox may have stopped this: a write outside its folders is refused."
	}
	return ""
}

// namesIn are the file names an error line gives: the quoted ones, else
// the words with a slash.
func namesIn(line string) []string {
	var out []string
	for _, m := range quotedName.FindAllStringSubmatch(line, -1) {
		out = append(out, strings.Join(m[1:], ""))
	}
	if len(out) == 0 {
		out = nakedName.FindAllString(line, -1)
	}
	return out
}

// couldWrite reports whether Kyro itself, outside the sandbox, may write to
// f, or make it where it does not exist: a refusal there is the sandbox's.
func couldWrite(f string) bool {
	for {
		if _, err := os.Lstat(f); err == nil || onlyRoot(f) {
			return writable(f)
		}
		f = filepath.Dir(f)
	}
}

package memory

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// SSHConfig is what ~/.ssh/config says of its hosts (read only).
type SSHConfig struct {
	Hosts []SSHHost

	// resolved are Resolve's answers so far: a config does not change once
	// read (a changed file is read into a new one), and a search, a
	// machine's recall and HasNote resolve every machine the notes name
	// (Same), each against every Host block's patterns (60 hosts: with
	// 2,000 notes a machine's recall 15.4 ms without them, 1.9 ms with). A
	// message's recall asks the config through its index (sshIndex), once
	// a name.
	mu       sync.Mutex
	resolved map[string]string
}

// resolvedMax caps the answers kept: the names of a long session's
// messages are resolved too.
const resolvedMax = 8192

// SSHHost is one Host block.
type SSHHost struct {
	Patterns       []string
	HostName, User string
	Port           int
}

// ReadSSHConfig reads the Host blocks of an ssh config file (HostName, User,
// Port and Include, followed three levels deep; Match blocks are skipped;
// nothing else is read, never a key); nil when there is none.
func ReadSSHConfig(path string) *SSHConfig {
	c := &SSHConfig{}
	if !c.read(path, filepath.Dir(path), 0) {
		return nil
	}
	return c
}

// read adds a file's Host blocks; base is the folder a relative Include is
// in (~/.ssh, as ssh has it).
func (c *SSHConfig) read(path, base string, depth int) bool {
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	cur := -1 // the block lines go to (an index: c.Hosts grows)
	match := false
	for _, line := range strings.Split(string(b), "\n") {
		key, val := sshLine(line)
		if key == "" {
			continue
		}
		switch key {
		case "host":
			match = false
			c.Hosts = append(c.Hosts, SSHHost{Patterns: strings.Fields(val)})
			cur = len(c.Hosts) - 1
			continue
		case "match":
			match, cur = true, -1
			continue
		case "include":
			if depth >= 3 {
				continue
			}
			for _, inc := range strings.Fields(val) {
				inc = unquote(inc)
				if strings.HasPrefix(inc, "~/") || strings.HasPrefix(inc, `~\`) {
					if home, err := os.UserHomeDir(); err == nil {
						inc = filepath.Join(home, inc[2:])
					}
				} else if !filepath.IsAbs(inc) {
					inc = filepath.Join(base, inc)
				}
				files, _ := filepath.Glob(inc)
				for _, f := range files {
					c.read(f, base, depth+1)
				}
			}
			if cur >= 0 {
				cur = len(c.Hosts) - 1 // the included file may have started blocks of its own
			}
			continue
		}
		if match {
			continue
		}
		if cur < 0 { // before any Host: for every host
			c.Hosts = append(c.Hosts, SSHHost{Patterns: []string{"*"}})
			cur = len(c.Hosts) - 1
		}
		h := &c.Hosts[cur]
		switch key {
		case "hostname":
			if h.HostName == "" {
				h.HostName = unquote(val)
			}
		case "user":
			if h.User == "" {
				h.User = unquote(val)
			}
		case "port":
			if h.Port == 0 {
				h.Port, _ = strconv.Atoi(unquote(val))
			}
		}
	}
	return true
}

// sshLine is a config line's keyword (lower case) and value: "Key value"
// or "Key=value"; "" for a comment or a blank line.
func sshLine(line string) (string, string) {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return "", ""
	}
	i := strings.IndexAny(line, " \t=")
	if i < 0 {
		return strings.ToLower(line), ""
	}
	key := strings.ToLower(line[:i])
	val := strings.TrimSpace(line[i:])
	val = strings.TrimSpace(strings.TrimPrefix(val, "="))
	return key, val
}

func unquote(s string) string {
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		return s[1 : len(s)-1]
	}
	return s
}

// patternMatch reports an ssh Host pattern matching name: * and ? as
// wildcards, ! for a pattern that rules it out.
func patternMatch(patterns []string, name string) bool {
	name = strings.ToLower(name)
	hit := false
	for _, p := range patterns {
		neg := strings.HasPrefix(p, "!")
		p = strings.ToLower(strings.TrimPrefix(p, "!"))
		if ok, _ := filepath.Match(p, name); ok || p == name {
			if neg {
				return false
			}
			hit = true
		}
	}
	return hit
}

// Lookup is what the config says of the host an ssh command names: its
// HostName (with %h as name), User and Port, ssh's first value of each
// winning; found is false when no block but a wildcard one names it.
func (c *SSHConfig) Lookup(name string) (hostName, user string, port int, found bool) {
	if c == nil || name == "" {
		return "", "", 0, false
	}
	for _, h := range c.Hosts {
		if !patternMatch(h.Patterns, name) {
			continue
		}
		if literal(h.Patterns, name) {
			found = true
		}
		if hostName == "" && h.HostName != "" {
			hostName = strings.ReplaceAll(h.HostName, "%h", name)
		}
		if user == "" {
			user = h.User
		}
		if port == 0 {
			port = h.Port
		}
	}
	return hostName, user, port, found
}

// literal reports a block naming name itself, not by a wildcard.
func literal(patterns []string, name string) bool {
	for _, p := range patterns {
		if !strings.ContainsAny(p, "*?!") && strings.EqualFold(p, name) {
			return true
		}
	}
	return false
}

// Aliases are the names the config gives hosts by name (no wildcards).
func (c *SSHConfig) Aliases() []string {
	if c == nil {
		return nil
	}
	var out []string
	for _, h := range c.Hosts {
		for _, p := range h.Patterns {
			if !strings.ContainsAny(p, "*?!") {
				out = append(out, p)
			}
		}
	}
	return out
}

// Resolve is the address an ssh alias stands for (its HostName), or name.
func (c *SSHConfig) Resolve(name string) string {
	if c == nil {
		return name
	}
	c.mu.Lock()
	r, ok := c.resolved[name]
	c.mu.Unlock()
	if ok {
		return r
	}
	r = name
	if hn, _, _, found := c.Lookup(machineName(name)); found && hn != "" {
		r = hn
	}
	c.mu.Lock()
	if c.resolved == nil || len(c.resolved) >= resolvedMax {
		c.resolved = map[string]string{}
	}
	c.resolved[name] = r
	c.mu.Unlock()
	return r
}

// Same reports whether two names are one machine, an alias the same as
// its HostName.
func (c *SSHConfig) Same(a, b string) bool {
	return SameMachine(a, b) || SameMachine(c.Resolve(a), c.Resolve(b))
}

// SSH is the ssh config the store knows host names from (Options.SSHConfig,
// ~/.ssh/config by default), read again when the file changed; nil when
// there is none. It is looked at at most once a second.
func (s *Store) SSH() *SSHConfig {
	if s == nil || s.o.SSHConfig == "-" {
		return nil
	}
	s.sshMu.Lock()
	defer s.sshMu.Unlock()
	if time.Since(s.sshAt) < time.Second && !s.sshAt.IsZero() {
		return s.ssh
	}
	s.sshAt = time.Now()
	path := s.o.SSHConfig
	if path == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil
		}
		path = filepath.Join(home, ".ssh", "config")
	}
	info, err := os.Stat(path)
	if err != nil {
		s.ssh, s.sshMod = nil, time.Time{}
		return nil
	}
	if s.ssh == nil || !info.ModTime().Equal(s.sshMod) {
		s.ssh, s.sshMod = ReadSSHConfig(path), info.ModTime()
	}
	return s.ssh
}

package memory

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// The machine registry: one JSON file per machine in hosts/, written by
// Kyro from the commands that reached it (ParseHostCommands) and from host
// mode, never by the model.

// machineName is a name as machines are compared: lower case, the user and
// the brackets of an IPv6 address left out, a container as ctN (from "CT
// 132", "LXC 132", "vm132", "container 132", and a key's "#ct132").
func machineName(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if i := strings.Index(s, "#ct"); i > 0 {
		s = s[i+1:]
	}
	if i := strings.LastIndex(s, "@"); i >= 0 {
		s = s[i+1:]
	}
	s = strings.TrimSuffix(strings.Trim(s, "[]"), ".")
	if !containerWord(s) {
		return s // most names: no regexp to run
	}
	if m := reCTName.FindStringSubmatch(s); m != nil {
		return "ct" + m[2]
	}
	return s
}

// containerWord reports a lower-case name that may be a container's:
// one that starts with ct, lxc, vm, container or guest.
func containerWord(s string) bool {
	for _, p := range []string{"ct", "lxc", "vm", "container", "guest"} {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// SameMachine reports whether two names are one machine: "CT 132",
// "ct132", "LXC 132" and "vm 132"; root@10.11.11.4 and 10.11.11.4; a
// machine's key and its container. An ssh alias is its HostName through
// the ssh config (SSHConfig.Same).
func SameMachine(a, b string) bool {
	x, y := machineName(a), machineName(b)
	return x != "" && x == y
}

// normAddress is an address as a key holds it: lower case, no brackets, no
// user.
func normAddress(a string) string {
	a = strings.ToLower(strings.TrimSpace(a))
	if i := strings.LastIndex(a, "@"); i >= 0 {
		a = a[i+1:]
	}
	return strings.TrimSuffix(strings.Trim(a, "[]"), ".")
}

// HostKey is the key of the machine a command reached: its address, and
// "#ct<id>" for a container or VM on it ("10.11.11.4#ct132"). Proxmox gives
// containers and VMs ids from one range, so both are ct.
func HostKey(u HostUse) string {
	k := normAddress(u.Address)
	if u.CT != "" {
		k += "#ct" + u.CT
	}
	return k
}

// hostFile is the file a machine's record is in: its key with every
// character a file name on Windows may not hold (an IPv6 address's ":") as
// "_", and the start of the key's hash, so two keys never share one.
func hostFile(key string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(key) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || strings.ContainsRune("._#-", r) {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	name := strings.Trim(b.String(), ".")
	if len(name) > 80 {
		name = name[:80]
	}
	sum := sha256.Sum256([]byte(key))
	return name + "-" + hex.EncodeToString(sum[:3]) + ".json"
}

func parseHost(b []byte) (Host, bool) {
	var h Host
	if json.Unmarshal(b, &h) != nil || h.Key == "" {
		return Host{}, false
	}
	return h, true
}

// Label is how a machine is named to the model and the user: "10.11.11.4
// CT 132 (root)", with the names it was reached by.
func (h Host) Label() string {
	l := h.Address
	if h.CT != "" {
		l += " CT " + h.CT
	}
	var also []string
	for _, a := range h.Aliases {
		if machineName(a) != machineName(h.Address) && reCTName.FindString(a) == "" {
			also = append(also, a)
		}
	}
	if len(also) > 0 {
		l += " aka " + strings.Join(also, ", ")
	}
	if len(h.Users) > 0 {
		l += " (" + strings.Join(h.Users, ", ") + ")"
	}
	return l
}

// names are the names a machine goes by, as machines are compared.
func (h Host) names() []string {
	var out []string
	if h.CT != "" {
		out = append(out, "ct"+h.CT)
	} else {
		out = append(out, machineName(h.Address))
	}
	for _, a := range h.Aliases {
		out = append(out, machineName(a))
	}
	return out
}

// Is reports whether name names this machine (its address, its container,
// one of its aliases).
func (h Host) Is(name string) bool {
	k := machineName(name)
	if k == "" {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(name), h.Key) {
		return true
	}
	for _, n := range h.names() {
		if n == k {
			return true
		}
	}
	return false
}

// hostsLocked are the machines recorded, by key, each key's record as
// recordsOf takes it. Call with s.mu held.
func (s *Store) hostsLocked() map[string]*Host { return recordsOf(s.refresh(hostsDir)) }

// recordsOf are a hosts folder's machines by key. Two files may hold one
// key (a copy Windows Explorer makes, "<name> - Copy.json", sorts before
// the record's own "<name>.json"): its record is the key's own file
// (hostFile, the one Record writes), else the one used last (its Last),
// then the newest file, then the first by name. Every reader takes its
// machines from here (Host, Hosts, Count, Record, a search, a recall), so
// they all read the record Record writes.
func recordsOf(files map[string]*entry) map[string]*Host {
	out := make(map[string]*Host, len(files))
	from := make(map[string]string, len(files)) // key -> the file its record is from
	for name, e := range files {
		h := e.host
		if h == nil {
			continue
		}
		if was, ok := from[h.Key]; ok && !recordBefore(name, e, was, files[was]) {
			continue
		}
		out[h.Key], from[h.Key] = h, name
	}
	return out
}

// recordBefore reports that the file name (holding e) is a key's record
// rather than the file was (holding old, of the same key): the key's own
// file first, then the one used last, the newest file, the first by name.
func recordBefore(name string, e *entry, was string, old *entry) bool {
	if own, oldOwn := name == hostFile(e.host.Key), was == hostFile(old.host.Key); own != oldOwn {
		return own
	}
	if a, b := e.host.Last, old.host.Last; !a.Equal(b) {
		return a.After(b)
	}
	if !e.mod.Equal(old.mod) {
		return e.mod.After(old.mod)
	}
	return name < was
}

// Hosts are the machines recorded, the latest used first.
func (s *Store) Hosts() []Host {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Host
	for _, h := range s.hostsLocked() {
		out = append(out, cloneHost(*h))
	}
	sortHosts(out)
	return out
}

func sortHosts(list []Host) {
	sort.Slice(list, func(i, j int) bool {
		if !list[i].Last.Equal(list[j].Last) {
			return list[i].Last.After(list[j].Last)
		}
		return list[i].Key < list[j].Key
	})
}

// Host is the machine recorded under key (or named so: an address, a
// container, an alias).
func (s *Store) Host(key string) (Host, bool) {
	if s == nil {
		return Host{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	hosts := s.hostsLocked()
	if h, ok := hosts[strings.ToLower(strings.TrimSpace(key))]; ok {
		return cloneHost(*h), true
	}
	var found []Host
	for _, h := range hosts {
		if h.Is(key) {
			found = append(found, *h)
		}
	}
	if len(found) == 0 {
		return Host{}, false
	}
	sortHosts(found)
	return cloneHost(found[0]), true
}

// ForgetHost deletes a machine's record: every file in hosts/ whose record
// has its key, its own (hostFile) and a copy ("<name> - Copy.json", which
// recordsOf would take next), so no reader finds it again; its own file
// also when it holds no record memory could read, as before. A file of
// another key stays, whatever its name, and so does every file a reader
// never takes (not .json, a name starting with "."), and anything outside
// hosts/.
func (s *Store) ForgetHost(key string) error {
	if s == nil {
		return ErrNotYet
	}
	h, ok := s.Host(key)
	if !ok {
		return fmt.Errorf("no machine %q in memory", key)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	delete(s.dirAt, hostsDir) // listed again: a copy made since is seen
	files := s.refresh(hostsDir)
	var gone []string
	for name, e := range files {
		if e.host != nil && e.host.Key == h.Key {
			gone = append(gone, name)
		}
	}
	if own := hostFile(h.Key); files[own] == nil {
		gone = append(gone, own)
	}
	sort.Strings(gone)
	var errs []error
	for _, name := range gone {
		if err := os.Remove(filepath.Join(s.root, hostsDir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
			continue
		}
		delete(s.dirs[hostsDir], name)
		s.changed(hostsDir)
	}
	return errors.Join(errs...)
}

// The most a record keeps.
const (
	maxActivity = 30  // turns per machine
	maxCommands = 5   // commands per turn
	maxCommand  = 160 // bytes per command
)

// Record keeps what a turn did on the machines its commands reached: one
// activity for each machine, with at most 5 distinct commands of at most
// 160 bytes each. The caller hides the secrets it knows of first; Record
// hides the passwords a command line gives by a program's flag (mysql -pX,
// --password=X, a token in a header: hideCommand) and leaves out a command
// the secret check still refuses, and a user it refuses. A machine reached
// for the first time gets a record of its own.
func (s *Store) Record(uses []HostUse, a Activity) error {
	if s == nil || len(uses) == 0 {
		return nil
	}
	if a.At.IsZero() {
		a.At = s.now()
	}
	a.At = a.At.Truncate(time.Second)
	var cmds []string
	for _, c := range a.Commands {
		c = hideCommand(oneLine(c))
		if s.guard(c) != nil {
			continue // it still looks like it holds a password: not kept
		}
		c = cut(c, maxCommand)
		if c != "" && !containsFold(cmds, c) && len(cmds) < maxCommands {
			cmds = append(cmds, c)
		}
	}
	a.Commands = cmds
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	hosts := s.hostsLocked()
	done := map[string]bool{}
	var errs []error
	for _, u := range uses {
		key := HostKey(u)
		if normAddress(u.Address) == "" || done[key] {
			if done[key] {
				s.mergeUse(hosts[key], u)
				errs = append(errs, s.writeHostLocked(hosts[key]))
			}
			continue
		}
		done[key] = true
		h := hosts[key]
		if h == nil {
			h = &Host{Key: key, Address: normAddress(u.Address), CT: u.CT, First: a.At}
		} else {
			c := cloneHost(*h) // the record as it is read stays so until it is written
			h = &c
		}
		hosts[key] = h
		s.mergeUse(h, u)
		if a.At.After(h.Last) {
			h.Last = a.At
		}
		if h.First.IsZero() || a.At.Before(h.First) {
			h.First = a.At
		}
		if a.Project != "" && !containsFold(h.Projects, a.Project) {
			h.Projects = append(h.Projects, a.Project)
		}
		if n := len(h.Activity); len(a.Commands) > 0 || n == 0 || h.Activity[n-1].Session != a.Session || h.Activity[n-1].Project != a.Project {
			act := a
			act.Commands = append([]string(nil), a.Commands...)
			h.Activity = append(h.Activity, act)
			sort.SliceStable(h.Activity, func(i, j int) bool { return h.Activity[i].At.Before(h.Activity[j].At) })
			if len(h.Activity) > maxActivity {
				h.Activity = append([]Activity(nil), h.Activity[len(h.Activity)-maxActivity:]...)
			}
		}
		errs = append(errs, s.writeHostLocked(h))
	}
	return errors.Join(errs...)
}

// mergeUse adds what a use says of a machine to its record.
func (s *Store) mergeUse(h *Host, u HostUse) {
	if h.Via == "" && u.Via != "" && normAddress(u.Via) != h.Address {
		h.Via = normAddress(u.Via)
	}
	if h.CT != "" && h.Via == "" {
		h.Via = h.Address
	}
	if user := loginUser(u.User); user != "" && s.guard(user) == nil && !containsFold(h.Users, user) {
		h.Users = append(h.Users, user)
	}
	if u.Port != 0 && h.CT == "" {
		h.Port = u.Port
	}
	var aliases []string
	if h.CT != "" {
		aliases = append(aliases, "CT "+h.CT, "LXC "+h.CT)
		if u.Kind == "qm" {
			aliases = append(aliases, "VM "+h.CT)
		}
	}
	if u.Alias != "" && machineName(u.Alias) != h.Address && h.CT == "" {
		aliases = append(aliases, u.Alias)
	}
	for _, al := range aliases {
		if !containsFold(h.Aliases, al) {
			h.Aliases = append(h.Aliases, al)
		}
	}
}

// writeHostLocked writes a machine's record. Call with s.mu and the lock
// held.
func (s *Store) writeHostLocked(h *Host) error {
	if h == nil {
		return nil
	}
	b, err := json.MarshalIndent(h, "", "  ")
	if err != nil {
		return err
	}
	name := hostFile(h.Key)
	p := filepath.Join(s.root, hostsDir, name)
	if err := writeFile(p, append(b, '\n')); err != nil {
		return err
	}
	if info, err := os.Stat(p); err == nil {
		if s.dirs[hostsDir] == nil {
			s.dirs[hostsDir] = map[string]*entry{}
		}
		c := cloneHost(*h)
		s.dirs[hostsDir][name] = &entry{size: info.Size(), mod: info.ModTime(), host: &c}
		s.changed(hostsDir)
	}
	return nil
}

// AddAlias has a machine go by one more name (a name the user calls it, a
// note's hosts entry).
func (s *Store) AddAlias(key, alias string) error {
	if s == nil {
		return ErrNotYet
	}
	alias = oneLine(alias)
	h, ok := s.Host(key)
	if !ok {
		return fmt.Errorf("no machine %q in memory", key)
	}
	if alias == "" || h.Is(alias) {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	h.Aliases = append(h.Aliases, alias)
	return s.writeHostLocked(&h)
}

func cloneHost(h Host) Host {
	h.Users = append([]string(nil), h.Users...)
	h.Aliases = append([]string(nil), h.Aliases...)
	h.Projects = append([]string(nil), h.Projects...)
	acts := make([]Activity, len(h.Activity))
	for i, a := range h.Activity {
		a.Commands = append([]string(nil), a.Commands...)
		acts[i] = a
	}
	h.Activity = acts
	return h
}

func containsFold(list []string, s string) bool {
	for _, x := range list {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}

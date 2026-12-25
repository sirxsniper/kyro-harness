//go:build linux

package bg

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

const caseless = false

// Processes lists this user's processes from /proc: the program file from
// /proc/<pid>/exe, the parent and the creation time (clock ticks since
// boot) from /proc/<pid>/stat.
func Processes() ([]Proc, error) {
	des, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	uid := os.Getuid()
	var out []Proc
	for _, de := range des {
		pid, err := strconv.Atoi(de.Name())
		if err != nil || pid <= 0 {
			continue
		}
		fi, err := os.Stat(filepath.Join("/proc", de.Name()))
		if err != nil {
			continue
		}
		if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) != uid {
			continue
		}
		p := Proc{PID: pid}
		var stat procStat
		if stat, err = readStat(pid); err != nil {
			continue // gone meanwhile
		}
		p.PPID, p.Created, p.Name = stat.ppid, stat.start, stat.comm
		p.Image, p.Err = os.Readlink(filepath.Join("/proc", de.Name(), "exe"))
		if p.Err != nil && errors.Is(p.Err, fs.ErrPermission) {
			p.Err = ErrNotOurs
		}
		out = append(out, p)
	}
	return out, nil
}

type procStat struct {
	comm  string
	ppid  int
	pgrp  int // its process group
	start string
}

// readStat reads /proc/<pid>/stat: the name between the brackets, then the
// fields after the last ")" (a name can hold one).
func readStat(pid int) (procStat, error) {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return procStat{}, ErrNoProcess
	}
	s := string(b)
	open, close := strings.IndexByte(s, '('), strings.LastIndexByte(s, ')')
	if open < 0 || close < open {
		return procStat{}, errors.New("unreadable stat")
	}
	f := strings.Fields(s[close+1:])
	// f[0] is field 3 (state): field n is f[n-3].
	if len(f) < 20 {
		return procStat{}, errors.New("unreadable stat")
	}
	if f[0] == "Z" || f[0] == "X" {
		return procStat{}, ErrNoProcess // ended, not yet reaped by its parent
	}
	ppid, _ := strconv.Atoi(f[1])
	pgrp, _ := strconv.Atoi(f[2])
	return procStat{comm: s[open+1 : close], ppid: ppid, pgrp: pgrp, start: f[19]}, nil
}

// CreatedOf is the creation time of process pid.
func CreatedOf(pid int) (string, error) {
	st, err := readStat(pid)
	if err != nil {
		return "", err
	}
	return st.start, nil
}

// ImageOf is the file to read to prove what process pid runs:
// /proc/<pid>/exe, which opens the very file the process runs, even after
// an update replaced it on disk.
func ImageOf(pid int) (string, error) {
	p := "/proc/" + strconv.Itoa(pid) + "/exe"
	if _, err := os.Readlink(p); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", ErrNoProcess
		}
		return "", ErrNotOurs
	}
	return p, nil
}

// OwnedByMe checks that process pid runs as this user: its real user id,
// from /proc/<pid>/status, is this process's.
func OwnedByMe(pid int) error {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/status")
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return ErrNoProcess
		}
		return ErrNotOurs
	}
	for _, line := range strings.Split(string(b), "\n") {
		if rest, ok := strings.CutPrefix(line, "Uid:"); ok {
			f := strings.Fields(rest)
			if len(f) > 0 {
				if uid, err := strconv.Atoi(f[0]); err == nil && uid == os.Getuid() {
					return nil
				}
			}
			return ErrNotOurs
		}
	}
	return ErrNotOurs
}

// SelfCreated is this process's own creation time.
func SelfCreated() string {
	c, _ := CreatedOf(os.Getpid())
	return c
}

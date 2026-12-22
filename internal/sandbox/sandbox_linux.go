package sandbox

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// guardsMissing: a rule needs a file that exists, so a protected one that
// does not cannot be held.
const guardsMissing = false

// helperArg as the first argument makes this program the sandbox's helper:
// it shuts itself in, then becomes the command. No installed program is
// needed, and there is no moment in which the command runs free.
const helperArg = "__kyro-sandbox"

// job is what the helper is told.
type job struct {
	policy
	Mounts bool
	Try    []string // write these files instead of running a command (check)
}

// The helper starts before main, so any program with this package in it,
// a test's too, can be one.
func init() {
	if len(os.Args) > 2 && os.Args[1] == helperArg {
		os.Exit(help(os.Args[2], os.Args[3:]))
	}
}

func writable(f string) bool { return unix.Access(f, unix.W_OK) == nil }

func wrap(cmd *exec.Cmd, p policy) {
	job{policy: p, Mounts: Check().mounts && len(p.Protect)+len(p.Hide) > 0}.start(cmd)
}

// start makes cmd go through the helper.
func (j job) start(cmd *exec.Cmd) {
	spec, _ := json.Marshal(j)
	cmd.Args = append([]string{cmd.Args[0], helperArg, string(spec), cmd.Path}, cmd.Args...)
	cmd.Path = "/proc/self/exe"
	if !j.Mounts {
		return
	}
	// A mount view of its own: what the helper changes there, no one else
	// sees. Without root that takes a user namespace too, in which the user
	// stays who they are.
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	a := cmd.SysProcAttr
	a.Cloneflags |= syscall.CLONE_NEWNS
	if uid := os.Geteuid(); uid != 0 {
		a.Cloneflags |= syscall.CLONE_NEWUSER
		a.UidMappings = []syscall.SysProcIDMap{{ContainerID: uid, HostID: uid, Size: 1}}
		a.GidMappings = []syscall.SysProcIDMap{{ContainerID: os.Getegid(), HostID: os.Getegid(), Size: 1}}
		a.AmbientCaps = []uintptr{unix.CAP_SYS_ADMIN}
	}
}

// check tries the sandbox out on a folder of its own.
func check() Support {
	abi, err := landlockABI()
	switch {
	case errors.Is(err, unix.ENOSYS):
		return Support{Why: "this Linux kernel has no Landlock (it needs 5.13 or newer, with Landlock built in)"}
	case errors.Is(err, unix.EOPNOTSUPP):
		return Support{Why: "Landlock is switched off in this Linux kernel (its lsm= start parameter leaves it out)"}
	case err != nil:
		return Support{Why: "Landlock does not answer: " + err.Error()}
	}
	s := Support{Works: true, How: fmt.Sprintf("Landlock version %d", abi)}
	if err := tryOut(true); err == nil {
		s.mounts = true
	} else if err := tryOut(false); err != nil {
		return Support{Why: "Landlock is there but did not hold a test command: " + err.Error()}
	} else {
		s.Gaps = append(s.Gaps, "git's hooks and settings and other guarded files inside a folder commands may write to, and reading Kyro's key file (this system gives programs no mount view of their own)")
	}
	if abi < 2 {
		s.How += ", which also refuses to move a file from one folder to another"
	}
	if abi < 3 {
		s.Gaps = append(s.Gaps, "emptying a file by its name (Linux before 6.2)")
	}
	return s
}

// tryOut runs the helper on a folder of its own: one write must work, and
// one outside and one to a protected folder must not.
func tryOut(mounts bool) error {
	dir, err := os.MkdirTemp("", "kyro-sandbox-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	dir = realPath(dir)
	in, keep, out := filepath.Join(dir, "in"), filepath.Join(dir, "in", "keep"), filepath.Join(dir, "out")
	for _, d := range []string{keep, out} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return err
		}
	}
	j := job{policy: policy{Write: []string{in}}, Mounts: mounts, Try: []string{filepath.Join(in, "f"), filepath.Join(out, "f")}}
	if mounts {
		j.Protect = []string{keep}
		j.Try = append(j.Try, filepath.Join(keep, "f"))
	}
	cmd := &exec.Cmd{Path: "true", Args: []string{"true"}} // the helper never gets to it
	j.start(cmd)
	said, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v %s", err, strings.TrimSpace(string(said)))
	}
	for i, f := range j.Try {
		if _, err := os.Stat(f); (err == nil) != (i == 0) {
			return fmt.Errorf("a write to %s went the wrong way", strings.TrimPrefix(f, dir))
		}
	}
	return nil
}

// help is the helper: it applies the job in spec to itself, then becomes
// the command (its path, then its arguments from the name on). Whatever
// goes wrong, the command does not run free: it does not run.
func help(spec string, command []string) int {
	runtime.LockOSThread() // the rules hold for the thread that sets them
	fail := func(err error) int {
		fmt.Fprintf(os.Stderr, "kyro: the sandbox could not be set up, so the command was not run: %v\n", err)
		return 126
	}
	var j job
	if err := json.Unmarshal([]byte(spec), &j); err != nil {
		return fail(err)
	}
	if j.Mounts {
		if err := j.guard(); err != nil {
			return fail(err)
		}
	}
	if err := j.shut(); err != nil {
		return fail(err)
	}
	if len(j.Try) > 0 {
		for _, f := range j.Try {
			os.WriteFile(f, []byte("x"), 0o600)
		}
		return 0
	}
	if len(command) < 2 {
		return fail(errors.New("no command"))
	}
	err := syscall.Exec(command[0], command[1:], os.Environ())
	fmt.Fprintf(os.Stderr, "kyro: %s: %v\n", command[0], err)
	return 126
}

// guard makes what is protected read-only and what is hidden empty, in this
// process's own mount view: Landlock can open a folder but not shut one
// inside it again.
func (j *job) guard() error {
	wd, err := unix.Getwd()
	if err != nil {
		return fmt.Errorf("the current folder: %w", err)
	}
	if err := unix.Mount("", "/", "", unix.MS_SLAVE|unix.MS_REC, ""); err != nil {
		return fmt.Errorf("a mount view of its own: %w", err)
	}
	// Each is mounted onto itself, from the outside in: a mount point can
	// be neither renamed nor removed.
	list := slices.Concat(j.Pins, j.Protect, j.Open)
	slices.Sort(list)
	gone := map[string]bool{}
	for _, f := range slices.Compact(list) {
		err := unix.Mount(f, f, "", unix.MS_BIND|unix.MS_REC, "")
		if gone[f] = errors.Is(err, unix.ENOENT); err != nil && !gone[f] {
			return fmt.Errorf("hold %s: %w", f, err)
		}
	}
	for _, f := range j.Protect {
		if gone[f] {
			continue
		}
		flags := uint(unix.AT_RECURSIVE)
		if slices.ContainsFunc(j.Open, func(o string) bool { return holds(f, o) }) {
			flags = 0
		}
		if err := unix.MountSetattr(unix.AT_FDCWD, f, flags, &unix.MountAttr{Attr_set: unix.MOUNT_ATTR_RDONLY}); err != nil {
			return fmt.Errorf("protect %s: %w", f, err)
		}
	}
	for _, f := range j.Hide {
		fi, err := os.Stat(f)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			continue
		case err == nil && fi.IsDir():
			err = unix.Mount("tmpfs", f, "tmpfs", unix.MS_RDONLY|unix.MS_NOSUID|unix.MS_NODEV, "size=4k,mode=0500")
		case err == nil:
			err = unix.Mount("/dev/null", f, "", unix.MS_BIND, "")
		}
		if err != nil {
			return fmt.Errorf("hide %s: %w", f, err)
		}
	}
	// The current folder is still the one below the new mounts: from there
	// a relative name would go past them.
	if err := unix.Chdir(wd); err != nil {
		return fmt.Errorf("the current folder: %w", err)
	}
	return nil
}

// What Landlock is told to refuse unless a rule allows it: everything that
// writes. A file takes only the first two.
const (
	writeFile = unix.LANDLOCK_ACCESS_FS_WRITE_FILE | unix.LANDLOCK_ACCESS_FS_TRUNCATE
	writeDir  = writeFile | unix.LANDLOCK_ACCESS_FS_REMOVE_DIR | unix.LANDLOCK_ACCESS_FS_REMOVE_FILE |
		unix.LANDLOCK_ACCESS_FS_MAKE_DIR | unix.LANDLOCK_ACCESS_FS_MAKE_REG | unix.LANDLOCK_ACCESS_FS_MAKE_SOCK |
		unix.LANDLOCK_ACCESS_FS_MAKE_FIFO | unix.LANDLOCK_ACCESS_FS_MAKE_SYM | unix.LANDLOCK_ACCESS_FS_REFER
	handled = writeDir | unix.LANDLOCK_ACCESS_FS_MAKE_CHAR | unix.LANDLOCK_ACCESS_FS_MAKE_BLOCK
)

// devices are what any command may write to beside its folders.
var devices = []string{"/dev/null", "/dev/zero", "/dev/full", "/dev/tty", "/dev/ptmx", "/dev/pts", "/dev/shm"}

// shut puts this thread, and all it becomes and starts, under Landlock.
func (j *job) shut() error {
	abi, err := landlockABI()
	if err != nil {
		return fmt.Errorf("Landlock: %w", err)
	}
	known := uint64(handled)
	if abi < 2 {
		known &^= unix.LANDLOCK_ACCESS_FS_REFER
	}
	if abi < 3 {
		known &^= unix.LANDLOCK_ACCESS_FS_TRUNCATE
	}
	attr := unix.LandlockRulesetAttr{Handled_access_fs: known}
	set, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, uintptr(unsafe.Pointer(&attr)), unsafe.Sizeof(attr.Handled_access_fs), 0)
	if errno != 0 {
		return fmt.Errorf("Landlock: %w", errno)
	}
	defer unix.Close(int(set))
	for _, f := range slices.Concat(j.Write, devices) {
		if err := allow(int(set), f, known); err != nil {
			return fmt.Errorf("open %s: %w", f, err)
		}
	}
	// What the mounts needed is given back; what a command cannot get any
	// more either is more rights than it starts with (sudo).
	unix.Prctl(unix.PR_CAP_AMBIENT, unix.PR_CAP_AMBIENT_CLEAR_ALL, 0, 0, 0)
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return fmt.Errorf("no new rights: %w", err)
	}
	if _, _, errno := unix.Syscall(unix.SYS_LANDLOCK_RESTRICT_SELF, set, 0, 0); errno != 0 {
		return fmt.Errorf("Landlock: %w", errno)
	}
	return nil
}

// allow lets writes through to f and all in it; an f that is gone needs none.
func allow(set int, f string, known uint64) error {
	fd, err := unix.Open(f, unix.O_PATH|unix.O_CLOEXEC, 0)
	if errors.Is(err, unix.ENOENT) || errors.Is(err, unix.EACCES) || errors.Is(err, unix.ENOTDIR) {
		return nil
	}
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return err
	}
	rights := uint64(writeFile)
	if st.Mode&unix.S_IFMT == unix.S_IFDIR {
		rights = writeDir
	}
	rule := unix.LandlockPathBeneathAttr{Allowed_access: rights & known, Parent_fd: int32(fd)}
	if _, _, errno := unix.Syscall6(unix.SYS_LANDLOCK_ADD_RULE, uintptr(set), unix.LANDLOCK_RULE_PATH_BENEATH, uintptr(unsafe.Pointer(&rule)), 0, 0, 0); errno != 0 {
		return errno
	}
	return nil
}

// landlockABI is the version of Landlock the kernel has.
func landlockABI() (int, error) {
	v, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, 0, 0, unix.LANDLOCK_CREATE_RULESET_VERSION)
	if errno != 0 {
		return 0, errno
	}
	return int(v), nil
}

package tools

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// fakeSSH stands for ssh: it skips the options, notes the target, fails as
// ssh fails for the targets named after a failure, and otherwise runs the
// command it is given here, in the folder that stands for the host.
const fakeSSH = `#!/bin/sh
op=""
while [ $# -gt 0 ]; do
  case "$1" in
    -O) op="$2"; shift 2 ;;
    -o|-p|-i|-l|-F) shift 2 ;;
    --) shift; break ;;
    -*) shift ;;
    *) break ;;
  esac
done
target="$1"; shift
echo "$target $*" >> "$FAKE_SSH_LOG"
[ -n "$op" ] && exit 0
case "$target" in
  refused*) echo "ssh: connect to host box port 22: Connection refused" >&2; exit 255 ;;
  unknown*) echo "ssh: Could not resolve hostname box: Name or service not known" >&2; exit 255 ;;
  denied*) echo "denied@box: Permission denied (publickey,password)." >&2; exit 255 ;;
esac
cd "$FAKE_SSH_HOME" || exit 255
HOME="$FAKE_SSH_HOME" exec sh -c "$*"
`

// hostEnv puts the fake ssh first on PATH and connects to a host whose
// home folder is a temp folder: the tools then work there through the
// whole ssh path.
func hostEnv(t *testing.T, target string) (*Env, *Host, string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake ssh is a POSIX shell script")
	}
	bin, home := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "ssh"), []byte(fakeSSH), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_SSH_HOME", home)
	t.Setenv("FAKE_SSH_LOG", filepath.Join(bin, "log"))
	old := hostBackupRoot
	hostBackupRoot = t.TempDir()
	t.Cleanup(func() { hostBackupRoot = old })
	if err := os.MkdirAll(filepath.Join(home, "etc"), 0o755); err != nil {
		t.Fatal(err)
	}
	h, err := ParseHost(target+":etc", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Connect(context.Background()); err != nil {
		t.Fatalf("connect: %v", err)
	}
	link := &HostLink{}
	link.Set(h)
	env := &Env{Root: t.TempDir(), State: NewState(), Remote: link}
	return env, h, home
}

func TestParseHost(t *testing.T) {
	for _, c := range []struct{ spec, target, dir string }{
		{"root@pve1", "root@pve1", ""},
		{"pve1:/etc/pve", "pve1", "/etc/pve"},
		{"dan@10.0.0.5:~/site", "dan@10.0.0.5", "~/site"},
		{"root@[fe80::1]:/srv", "root@[fe80::1]", "/srv"},
	} {
		h, err := ParseHost(c.spec, "")
		if err != nil || h.Target != c.target || h.Dir != c.dir {
			t.Errorf("%s: got %+v, %v", c.spec, h, err)
		}
	}
	for _, bad := range []string{"", "-oProxyCommand=evil", "a b@host", "root@", "@host:/x", "host:/a\nb"} {
		if _, err := ParseHost(bad, ""); err == nil {
			t.Errorf("%q was taken as a host", bad)
		}
	}
}

func TestHostConnectLearnsFolders(t *testing.T) {
	_, h, home := hostEnv(t, "root@box")
	real, _ := filepath.EvalSymlinks(home)
	if h.Dir != filepath.Join(real, "etc") && h.Dir != filepath.Join(home, "etc") {
		t.Fatalf("Dir = %q, want the etc folder under %s", h.Dir, home)
	}
	if h.Home != home && h.Home != real {
		t.Fatalf("Home = %q, want %q", h.Home, real)
	}
	if !strings.Contains(h.BackupDir(), "kyro-backup-") {
		t.Fatalf("BackupDir = %q", h.BackupDir())
	}
	if h.Label() != "root@box:"+h.Dir {
		t.Fatalf("Label = %q", h.Label())
	}
}

func TestHostReadWriteEdit(t *testing.T) {
	env, h, _ := hostEnv(t, "root@box")
	ctx := context.Background()
	file := filepath.Join(h.Dir, "hosts")
	orig := "127.0.0.1 localhost\n10.0.0.1 old 'quoted' $HOME `x`\n"
	if err := os.WriteFile(file, []byte(orig), 0o640); err != nil {
		t.Fatal(err)
	}
	key := "root@box:" + file

	// No write without a read first.
	if r := (WriteFile{}).Run(ctx, env, map[string]any{"file_path": "hosts", "content": "x\n"}); !r.IsError || !strings.Contains(r.Content, "read it with read_file") {
		t.Fatalf("write before read: %+v", r)
	}
	r := ReadFile{}.Run(ctx, env, map[string]any{"file_path": "hosts"})
	if r.IsError || !strings.Contains(r.Content, "2\t10.0.0.1 old 'quoted' $HOME `x`") || !strings.HasPrefix(r.Display, key) {
		t.Fatalf("read: %+v", r)
	}

	// An edit with the tolerant match, the diff and the backup.
	r = Edit{}.Run(ctx, env, map[string]any{"file_path": file, "old_string": "10.0.0.1 old 'quoted' $HOME `x`", "new_string": "10.0.0.1 new"})
	if r.IsError {
		t.Fatalf("edit: %+v", r)
	}
	b, _ := os.ReadFile(file)
	if string(b) != "127.0.0.1 localhost\n10.0.0.1 new\n" {
		t.Fatalf("file after the edit: %q", b)
	}
	if fi, _ := os.Stat(file); fi.Mode().Perm() != 0o640 {
		t.Fatalf("mode after the edit: %v", fi.Mode().Perm())
	}
	if !strings.Contains(r.Diff, "new") || r.Change == nil || r.Change.Path != key || !strings.Contains(r.Display, key) {
		t.Fatalf("edit result: %+v", r)
	}
	i := strings.Index(r.Content, "kept on the host at ")
	if i < 0 {
		t.Fatalf("no backup named: %s", r.Content)
	}
	bk := strings.TrimSuffix(strings.Fields(r.Content[i+len("kept on the host at "):])[0], ".")
	if got, err := os.ReadFile(bk); err != nil || string(got) != orig {
		t.Fatalf("backup %s: %q, %v", bk, got, err)
	}
	if !strings.HasPrefix(bk, h.BackupDir()+"/") {
		t.Fatalf("backup %s is not under %s", bk, h.BackupDir())
	}
	if got := env.State.ChangedFiles(); len(got) != 1 || got[0] != key {
		t.Fatalf("changed files: %v", got)
	}
	if hc, n := env.State.HostChanges(0); n != 1 || len(hc) != 1 || hc[0].Added != 1 || hc[0].Removed != 1 {
		t.Fatalf("host changes: %+v %d", hc, n)
	}

	// The file changed on the host since: a loose edit and a write are refused.
	os.WriteFile(file, []byte("127.0.0.1 localhost\n10.0.0.1 new\n# by hand\n"), 0o640)
	if r := (WriteFile{}).Run(ctx, env, map[string]any{"file_path": "hosts", "content": "x\n"}); !r.IsError || !strings.Contains(r.Content, "changed since you read it") {
		t.Fatalf("write after a change: %+v", r)
	}
	if r := (Edit{}).Run(ctx, env, map[string]any{"file_path": "hosts", "old_string": "new", "new_string": "newer", "replace_all": true}); !r.IsError || !strings.Contains(r.Content, "changed since you read it") {
		t.Fatalf("loose edit after a change: %+v", r)
	}

	// A new file, in a folder not there yet.
	r = WriteFile{}.Run(ctx, env, map[string]any{"file_path": "conf.d/new.conf", "content": "a = 1\n"})
	if r.IsError || !strings.HasPrefix(r.Content, "Created") {
		t.Fatalf("create: %+v", r)
	}
	if b, _ := os.ReadFile(filepath.Join(h.Dir, "conf.d", "new.conf")); string(b) != "a = 1\n" {
		t.Fatalf("new file: %q", b)
	}
	// Bytes that are not text go through as they are.
	raw := string([]byte{0, 1, 2, 255, '\n', '\'', '"'})
	if r := (WriteFile{}).Run(ctx, env, map[string]any{"file_path": "blob", "content": raw}); r.IsError {
		t.Fatalf("binary write: %+v", r)
	}
	if b, _ := os.ReadFile(filepath.Join(h.Dir, "blob")); string(b) != raw {
		t.Fatalf("binary file: %q", b)
	}
	if r := (ReadFile{}).Run(ctx, env, map[string]any{"file_path": "blob"}); !r.IsError || !strings.Contains(r.Content, "binary") {
		t.Fatalf("binary read: %+v", r)
	}
	// A folder is listed.
	if r := (ReadFile{}).Run(ctx, env, map[string]any{"file_path": "."}); r.IsError || !strings.Contains(r.Content, "conf.d/") || !strings.Contains(r.Content, "hosts") {
		t.Fatalf("folder: %+v", r)
	}
	if r := (ReadFile{}).Run(ctx, env, map[string]any{"file_path": "missing"}); !r.IsError || !strings.Contains(r.Content, "root@box:") || !strings.Contains(r.Content, "does not exist") {
		t.Fatalf("missing: %+v", r)
	}
}

// A call through a link on the host is refused, naming the path the link
// leads to, so that the call made again with it is judged for where it
// really goes; the link itself stays.
func TestHostCallsThroughLinks(t *testing.T) {
	env, h, home := hostEnv(t, "root@box")
	ctx := context.Background()
	target := filepath.Join(h.Dir, "real.conf")
	os.WriteFile(target, []byte("one\n"), 0o644)
	link := filepath.Join(h.Dir, "link.conf")
	if err := os.Symlink(target, link); err != nil {
		t.Skip(err)
	}
	os.MkdirAll(filepath.Join(home, "system"), 0o755)
	outside, _ := filepath.EvalSymlinks(filepath.Join(home, "system"))
	os.WriteFile(filepath.Join(outside, "passwd"), []byte("root:x:0:0\n"), 0o644)
	os.Symlink(outside, filepath.Join(h.Dir, "etclink"))

	for _, c := range []struct {
		tool Tool
		args map[string]any
		real string
	}{
		{ReadFile{}, map[string]any{"file_path": "link.conf"}, target},
		{WriteFile{}, map[string]any{"file_path": "link.conf", "content": "two\n"}, target},
		{Edit{}, map[string]any{"file_path": "etclink/passwd", "old_string": "root", "new_string": "toor"}, filepath.Join(outside, "passwd")},
		{WriteFile{}, map[string]any{"file_path": "etclink/new.conf", "content": "x\n"}, filepath.Join(outside, "new.conf")},
		{ReadFile{}, map[string]any{"file_path": "etclink/passwd"}, filepath.Join(outside, "passwd")},
	} {
		r := c.tool.Run(ctx, env, c.args)
		if !r.IsError || !strings.Contains(r.Content, "leads through a link to root@box:"+c.real+";") {
			t.Errorf("%v: %+v", c.args, r)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(outside, "passwd")); string(b) != "root:x:0:0\n" {
		t.Fatalf("written through the link: %q", b)
	}
	if _, err := os.Stat(filepath.Join(outside, "new.conf")); err == nil {
		t.Fatal("a new file was made through the link")
	}
	// With the real path the calls work, and the link is left as it is.
	ReadFile{}.Run(ctx, env, map[string]any{"file_path": target})
	if r := (WriteFile{}).Run(ctx, env, map[string]any{"file_path": target, "content": "two\n"}); r.IsError {
		t.Fatalf("write: %+v", r)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("the link was replaced: %v %v", fi, err)
	}
	if b, _ := os.ReadFile(link); string(b) != "two\n" {
		t.Fatalf("through the link: %q", b)
	}
}

func TestHostGlobGrepShell(t *testing.T) {
	env, h, _ := hostEnv(t, "root@box")
	ctx := context.Background()
	os.MkdirAll(filepath.Join(h.Dir, "nginx", "sites"), 0o755)
	os.MkdirAll(filepath.Join(h.Dir, ".git"), 0o755)
	os.WriteFile(filepath.Join(h.Dir, "nginx", "sites", "default.conf"), []byte("server {\n  listen 80;\n}\n"), 0o644)
	os.WriteFile(filepath.Join(h.Dir, "nginx", "nginx.conf"), []byte("worker_processes auto;\n"), 0o644)
	os.WriteFile(filepath.Join(h.Dir, ".git", "x.conf"), []byte("listen 1;\n"), 0o644)

	r := Glob{}.Run(ctx, env, map[string]any{"pattern": "**/*.conf"})
	if r.IsError || !strings.Contains(r.Content, "nginx/sites/default.conf") || !strings.Contains(r.Content, "nginx/nginx.conf") || strings.Contains(r.Content, ".git") {
		t.Fatalf("glob: %+v", r)
	}
	r = GrepSearch{}.Run(ctx, env, map[string]any{"pattern": "LISTEN"})
	if r.IsError || !strings.Contains(r.Content, "nginx/sites/default.conf") || !strings.Contains(r.Content, "2: ") || strings.Contains(r.Content, ".git") {
		t.Fatalf("grep: %+v", r)
	}
	r = GrepSearch{}.Run(ctx, env, map[string]any{"pattern": "nothing-here"})
	if r.IsError || !strings.Contains(r.Content, "No matches") {
		t.Fatalf("grep with no match: %+v", r)
	}

	r = RunShell{}.Run(ctx, env, map[string]any{"command": "pwd; echo 'it''s' \"$((2+3))\"; cat; exit 3", "directory": "nginx"})
	if !r.IsError || !strings.Contains(r.Content, "exit_code: 3") || !strings.Contains(r.Content, filepath.Join("etc", "nginx")) || !strings.Contains(r.Content, "its 5") {
		t.Fatalf("shell: %+v", r)
	}
	if r := (RunShell{}).Run(ctx, env, map[string]any{"command": "sleep 100", "is_background": true}); !r.IsError || !strings.Contains(r.Content, "host mode") {
		t.Fatalf("background: %+v", r)
	}
}

func TestHostPreview(t *testing.T) {
	_, h, _ := hostEnv(t, "root@box")
	os.WriteFile(filepath.Join(h.Dir, "a.conf"), []byte("x = 1\ny = 2\n"), 0o644)
	diff, add, del, isNew, p, err := HostPreview(context.Background(), h, "edit", map[string]any{"file_path": "a.conf", "old_string": "y = 2", "new_string": "y = 3"})
	if err != nil || add != 1 || del != 1 || isNew || !strings.Contains(diff, "+2 y = 3") || p != "root@box:"+filepath.Join(h.Dir, "a.conf") {
		t.Fatalf("preview: %q %d %d %v %q %v", diff, add, del, isNew, p, err)
	}
	if _, _, _, isNew, _, err := HostPreview(context.Background(), h, "write_file", map[string]any{"file_path": "b.conf", "content": "z\n"}); err != nil || !isNew {
		t.Fatalf("new file preview: %v %v", isNew, err)
	}
}

func TestHostSSHErrorsAreOneLine(t *testing.T) {
	_, _, _ = hostEnv(t, "root@box")
	for target, want := range map[string]string{
		"refused@box": "refused the connection",
		"unknown@box": "not a known host name",
		"denied@box":  "never a password",
	} {
		h, err := ParseHost(target, "")
		if err != nil {
			t.Fatal(err)
		}
		err = h.Connect(context.Background())
		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "\n") || !strings.HasPrefix(err.Error(), "ssh: "+target) {
			t.Errorf("%s: %v", target, err)
		}
		link := &HostLink{}
		link.Set(h)
		env := &Env{Root: t.TempDir(), State: NewState(), Remote: link}
		if r := (ReadFile{}).Run(context.Background(), env, map[string]any{"file_path": "/etc/hosts"}); !r.IsError || !strings.Contains(r.Content, want) {
			t.Errorf("%s read: %+v", target, r)
		}
	}
}

func TestHostReviewerWritesNothing(t *testing.T) {
	env, h, _ := hostEnv(t, "root@box")
	env.Sub = "reviewer"
	r := WriteFile{}.Run(context.Background(), env, map[string]any{"file_path": "x.conf", "content": "a\n"})
	if !r.IsError {
		t.Fatalf("a reviewer wrote on the host: %+v", r)
	}
	if _, err := os.Stat(filepath.Join(h.Dir, "x.conf")); err == nil {
		t.Fatal("the file was written")
	}
}

func TestHostGrepPrefersRipgrep(t *testing.T) {
	env, _, _ := hostEnv(t, "root@box")
	bin := filepath.Dir(os.Getenv("FAKE_SSH_LOG"))
	// A stand-in rg on the host's PATH that names itself in its answer.
	if err := os.WriteFile(filepath.Join(bin, "rg"), []byte("#!/bin/sh\necho \"found-by-rg.conf:1:$*\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	r := GrepSearch{}.Run(context.Background(), env, map[string]any{"pattern": "listen", "glob": "*.conf"})
	if r.IsError || !strings.Contains(r.Content, "found-by-rg.conf") || !strings.Contains(r.Content, "-g *.conf") {
		t.Fatalf("grep did not use rg: %+v", r)
	}
}

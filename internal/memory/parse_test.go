package memory

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// short writes uses as "kind user@address:port ctN via V «remote» alias A".
func short(uses []HostUse) string {
	var out []string
	for _, u := range uses {
		s := u.Kind + " "
		if u.User != "" {
			s += u.User + "@"
		}
		s += u.Address
		if u.Port != 0 {
			s += fmt.Sprintf(":%d", u.Port)
		}
		if u.CT != "" {
			s += " ct" + u.CT
		}
		if u.Via != "" {
			s += " via " + u.Via
		}
		if u.Remote != "" {
			s += " «" + u.Remote + "»"
		}
		if u.Alias != "" {
			s += " alias " + u.Alias
		}
		out = append(out, s)
	}
	return strings.Join(out, " | ")
}

func TestParseHostCommands(t *testing.T) {
	for _, c := range []struct{ cmd, want string }{
		{`ssh root@192.0.2.4 uptime`, "ssh root@192.0.2.4 «uptime»"},
		{`ssh -p 2222 -i ~/.ssh/id_test -o StrictHostKeyChecking=accept-new admin@192.0.2.9 'df -h'`, "ssh admin@192.0.2.9:2222 «df -h»"},
		{`ssh -l bob -tt 192.0.2.9`, "ssh bob@192.0.2.9"},
		{`ssh -o User=carol -oPort=2200 192.0.2.9 ls`, "ssh carol@192.0.2.9:2200 «ls»"},
		{`ssh -o HostName=192.0.2.10 box ls`, "ssh 192.0.2.10 «ls» alias box"},
		{`ssh -J jump.example.net root@192.0.2.4 uptime`, "ssh root@192.0.2.4 «uptime»"},
		{`ssh -L 8000:localhost:80 root@192.0.2.4`, "ssh root@192.0.2.4"},
		{`ssh ssh://root@192.0.2.4:2201`, "ssh root@192.0.2.4:2201"},
		{`sudo -u deploy ssh 192.0.2.4 hostname`, "ssh 192.0.2.4 «hostname»"},
		{`env A=1 B=2 ssh 192.0.2.4 true`, "ssh 192.0.2.4 «true»"},
		{`timeout 30 nice -n 5 ssh 192.0.2.4 true`, "ssh 192.0.2.4 «true»"},
		{`cd site && npm run build && scp -P 2222 -r dist root@192.0.2.50:/srv/www/`, "copy root@192.0.2.50:2222 «scp -P 2222 -r dist root@192.0.2.50:/srv/www/»"},
		{`scp root@192.0.2.50:/etc/nginx/nginx.conf ./nginx.conf`, "copy root@192.0.2.50 «scp root@192.0.2.50:/etc/nginx/nginx.conf ./nginx.conf»"},
		{`scp C:\Users\me\a.txt ./b:c root@192.0.2.50:/tmp/`, "copy root@192.0.2.50 «scp C:Usersmea.txt ./b:c root@192.0.2.50:/tmp/»"}, // bash reads the backslashes as escapes
		{`rsync -avz --delete -e "ssh -p 2222" dist/ deploy@192.0.2.50:/srv/www/`, "copy deploy@192.0.2.50:2222 «rsync -avz --delete -e ssh -p 2222 dist/ deploy@192.0.2.50:/srv/www/»"},
		{`rsync -a --exclude node_modules . backup@192.0.2.9::share`, "copy backup@192.0.2.9 «rsync -a --exclude node_modules . backup@192.0.2.9::share»"},
		{`sftp -P 2200 dc@192.0.2.9`, "copy dc@192.0.2.9:2200 «sftp -P 2200 dc@192.0.2.9»"},
		{`mosh --ssh="ssh -p 2222" root@192.0.2.4 -- tmux attach`, "mosh root@192.0.2.4 «tmux attach»"},
		{`ssh root@192.0.2.4 "pct exec 132 -- systemctl status nginx"`, "pct root@192.0.2.4 ct132 via 192.0.2.4 «systemctl status nginx»"},
		{`ssh root@192.0.2.4 'pct push 132 dist.tar.gz /srv/blockwood/dist.tar.gz && pct exec 132 -- tar xzf /srv/blockwood/dist.tar.gz'`,
			"pct root@192.0.2.4 ct132 via 192.0.2.4 «pct push 132 dist.tar.gz /srv/blockwood/dist.tar.gz» | pct root@192.0.2.4 ct132 via 192.0.2.4 «tar xzf /srv/blockwood/dist.tar.gz»"},
		{`ssh root@192.0.2.4 'uptime; pct enter 132'`, "ssh root@192.0.2.4 «uptime; pct enter 132» | pct root@192.0.2.4 ct132 via 192.0.2.4"},
		{`ssh root@192.0.2.4 qm start 105`, "qm root@192.0.2.4 ct105 via 192.0.2.4 «qm start 105»"},
		{`ssh root@192.0.2.4 pct list`, "ssh root@192.0.2.4 «pct list»"},
		{`pct exec 132 -- uptime`, "pct  ct132 «uptime»"},
		{`qm guest exec 105 -- uname -a`, "qm  ct105 «qm guest exec 105 -- uname -a»"},
		{`echo $(ssh 192.0.2.4 cat /etc/hostname)`, "ssh 192.0.2.4 «cat /etc/hostname»"},
		{`ssh 192.0.2.4 uptime; ssh 192.0.2.5 uptime`, "ssh 192.0.2.4 «uptime» | ssh 192.0.2.5 «uptime»"},
		// Not machines.
		{`ssh localhost uptime`, ""},
		{`ssh 127.0.0.1 uptime`, ""},
		{`ssh ::1 uptime`, ""},
		{`git push git@github.com:acme/app.git main`, ""},
		{`git clone ssh://git@github.com/acme/app.git`, ""},
		{`ssh -T git@github.com`, ""},
		{`ssh -T -p 443 git@ssh.github.com`, ""},
		{`ssh git@192.0.2.30 info`, ""},
		{`ssh -l git 192.0.2.30`, ""},
		{`ssh -T dc@gitlab.com`, ""},
		{`scp git@192.0.2.30:repo.git/config .`, ""},
		{`ssh "admin:Hunter2xyz@192.0.2.4" uptime`, "ssh admin@192.0.2.4 «uptime»"},
		{`ssh $HOST uptime`, ""},
		{`ssh "${TARGET}" uptime`, ""},
		{`ssh -V`, ""},
		{`echo ssh root@192.0.2.4`, ""},
		{`scp a.txt b.txt`, ""},
		{`pct list`, ""},
		{`ssh root@192.0.2.4 "systemctl status $SVC"`, "ssh root@192.0.2.4 «systemctl status $»"},
	} {
		if got := short(ParseHostCommands(c.cmd, nil)); got != c.want {
			t.Errorf("%s\n  got  %s\n  want %s", c.cmd, got, c.want)
		}
	}
}

func TestParseWithSSHConfig(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "config"), []byte("Host pve\n  HostName 192.0.2.4\n  User root\n  Port 2222\n"), 0o600)
	c := ReadSSHConfig(filepath.Join(dir, "config"))
	for cmd, want := range map[string]string{
		`ssh pve uptime`:       "ssh root@192.0.2.4:2222 «uptime» alias pve",
		`ssh admin@pve uptime`: "ssh admin@192.0.2.4:2222 «uptime» alias pve",
		`ssh -p 22 pve uptime`: "ssh root@192.0.2.4:22 «uptime» alias pve",
		`scp x pve:/tmp/`:      "copy root@192.0.2.4:2222 «scp x pve:/tmp/» alias pve",
		`ssh pve "pct exec 132 -- systemctl reload nginx"`: "pct root@192.0.2.4:2222 ct132 via 192.0.2.4 «systemctl reload nginx»",
	} {
		if got := short(ParseHostCommands(cmd, c)); got != want {
			t.Errorf("%s\n  got  %s\n  want %s", cmd, got, want)
		}
	}
}

// PowerShell command lines, which bash cannot read.
func TestParsePowerShell(t *testing.T) {
	for _, c := range []struct{ cmd, want string }{
		{`ssh root@192.0.2.4 'uptime'; if ($?) { Write-Host "ok" }`, "ssh root@192.0.2.4 «uptime»"},
		{`& ssh.exe -p 2222 u@192.0.2.9`, "ssh u@192.0.2.9:2222"},
		{`& "C:\Windows\System32\OpenSSH\ssh.exe" root@192.0.2.4 "Get-Date"`, "ssh root@192.0.2.4 «Get-Date»"},
		{"$h = 'x'; ssh $h uptime; scp.exe .\\a.txt root@192.0.2.50:/tmp/", "copy root@192.0.2.50 «scp.exe .\\a.txt root@192.0.2.50:/tmp/»"},
		{"if (Test-Path x) { ssh root@192.0.2.4 \"pct exec 132 -- uptime\" } else { exit 1 }", "pct root@192.0.2.4 ct132 via 192.0.2.4 «uptime»"},
		{"ssh root@192.0.2.4 `\n  'df -h' # disks", "ssh root@192.0.2.4 «df -h»"},
		{`Get-ChildItem | Where-Object { $_.Name -like 'ssh*' }`, ""},
	} {
		if got := short(ParseHostCommandsIn(c.cmd, `C:\Program Files\PowerShell\7\pwsh.exe`, nil)); got != c.want {
			t.Errorf("%s\n  got  %s\n  want %s", c.cmd, got, c.want)
		}
	}
	// Where the shell is not known, what bash cannot read is read as
	// PowerShell.
	for cmd, want := range map[string]string{
		`ssh root@192.0.2.4 'uptime'; if ($?) { Write-Host "ok" }`: "ssh root@192.0.2.4 «uptime»",
		`& ssh.exe -p 2222 u@192.0.2.9`:                            "ssh u@192.0.2.9:2222",
	} {
		if got := short(ParseHostCommands(cmd, nil)); got != want {
			t.Errorf("%s\n  got  %s\n  want %s", cmd, got, want)
		}
	}
	if !IsPowerShell("powershell.exe") || !IsPowerShell("/usr/bin/pwsh") || IsPowerShell("bash") {
		t.Fatal("IsPowerShell")
	}
}

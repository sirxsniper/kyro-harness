package memory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A machine's record never keeps a password a command line gives, by a
// program's own flag or in a form Kyro's secret check knows.
func TestRecordHidesPasswords(t *testing.T) {
	for _, c := range []struct{ cmd, want string }{
		{`mysql -uroot -pHunter2xyz -e 'show databases'`, `mysql -uroot -p[hidden] -e 'show databases'`},
		{`sudo mysqldump -u root -p'Hunter2 xyz' shop > shop.sql`, `sudo mysqldump -u root -p[hidden] shop > shop.sql`},
		{`mysql -u root "-pHunter2xyz" shop`, `mysql -u root "-p[hidden]" shop`},
		{`mysql --user=root --password=Hunter2xyz shop`, `mysql --user=root --password=[hidden] shop`},
		{`mariadb -u root --password "Hunter2xyz" -e 'select 1'`, `mariadb -u root --password [hidden] -e 'select 1'`},
		{`wget --http-password=Hunter2xyz https://192.0.2.4/a`, `wget --http-password=[hidden] https://192.0.2.4/a`},
		{`app --db-pass Hunter2xyz --client-secret=abc123 --auth-token "tok en"`, `app --db-pass [hidden] --client-secret=[hidden] --auth-token [hidden]`},
		{`curl -H "Authorization: Bearer eyJhbGciOi.payload.sig" https://192.0.2.4/api`, `curl -H "Authorization: Bearer [hidden]" https://192.0.2.4/api`},
		{`curl -H 'X-Api-Key: 9f8e7d6c5b' -H "PRIVATE-TOKEN: glxyz" https://192.0.2.4/`, `curl -H 'X-Api-Key: [hidden]' -H "PRIVATE-TOKEN: [hidden]" https://192.0.2.4/`},
		{`curl -u admin:Hunter2xyz https://192.0.2.4/`, `curl -u admin:[hidden] https://192.0.2.4/`},
		{`echo Hunter2xyz | sudo -S apt-get update`, `echo [hidden] | sudo -S apt-get update`},
		{`echo 'Hunter2xyz' | sudo --stdin systemctl restart nginx`, `echo [hidden] | sudo --stdin systemctl restart nginx`},
		{`printf '%s\n' "Hunter2xyz" | docker login -u me --password-stdin registry.example.net`, `printf [hidden] [hidden] | docker login -u me --password-stdin registry.example.net`},
		{`echo "deploy:Hunter2xyz" | chpasswd`, `echo [hidden] | chpasswd`},
		{`sudo -S true <<< 'Hunter2xyz'`, `sudo -S true <<< [hidden]`},
		{`docker login -u me -p Hunter2xyz registry.example.net`, `docker login -u me -p [hidden] registry.example.net`},
		{`docker run -p 8000:80 nginx`, `docker run -p 8000:80 nginx`},
		{`redis-cli -a Hunter2xyz ping`, `redis-cli -a [hidden] ping`},
		{`redis-cli -u redis://:Hunter2xyz@192.0.2.4:6379 ping`, `redis-cli -u redis://:[hidden]@192.0.2.4:6379 ping`},
		{`mongosh -u admin -p Hunter2xyz --authenticationDatabase admin`, `mongosh -u admin -p [hidden] --authenticationDatabase admin`},
		{`htpasswd -b /etc/nginx/.htpasswd admin Hunter2xyz`, `htpasswd -b /etc/nginx/.htpasswd admin [hidden]`},
		{`htpasswd -nb admin Hunter2xyz`, `htpasswd -nb admin [hidden]`},
		{`ldapsearch -x -D cn=admin -w Hunter2xyz -b dc=lan`, `ldapsearch -x -D cn=admin -w [hidden] -b dc=lan`},
		{`smbclient //192.0.2.9/share -U "dc%Hunter2xyz"`, `smbclient //192.0.2.9/share -U "dc%[hidden]"`},
		{`openssl pkcs12 -in a.p12 -passin pass:Hunter2xyz -nodes`, `openssl pkcs12 -in a.p12 -passin pass:[hidden] -nodes`},
		{`useradd -m -p Hunter2xyz deploy`, `useradd -m -p [hidden] deploy`},
		{`MYSQL_PWD=Hunter2xyz mysql -u root`, `MYSQL_PWD=[hidden] mysql -u root`},
		{`mount -t cifs //192.0.2.9/s /mnt -o username=dc,password=Hunter2xyz`, `mount -t cifs //192.0.2.9/s /mnt -o username=dc,password=[hidden]`},
		{`git clone https://dc:ghtoken123@192.0.2.30/acme/app.git`, `git clone https://dc:[hidden]@192.0.2.30/acme/app.git`},
		{`sshpass -p $KYRO_SECRET_1 ssh root@192.0.2.4 uptime`, `sshpass -p [hidden] ssh root@192.0.2.4 uptime`},
		// Nothing to hide.
		{`mysql -u root -p shop`, `mysql -u root -p shop`},
		{`mysql -u root -p"$DB_PASS" shop`, `mysql -u root -p"$DB_PASS" shop`},
		{`docker login -u me --password-stdin < token.txt`, `docker login -u me --password-stdin < token.txt`},
		{`gh auth login --with-token < token.txt`, `gh auth login --with-token < token.txt`},
		{`ansible all -m ping --ask-pass`, `ansible all -m ping --ask-pass`},
		{`systemctl status nginx; mkdir -p /srv/www && tar -xpf a.tar`, `systemctl status nginx; mkdir -p /srv/www && tar -xpf a.tar`},
		{`curl -H "Authorization: Bearer $TOKEN" https://192.0.2.4/`, `curl -H "Authorization: Bearer $TOKEN" https://192.0.2.4/`},
	} {
		if got := hideCommand(c.cmd); got != c.want {
			t.Errorf("%s\n  got  %s\n  want %s", c.cmd, got, c.want)
		}
	}
}

// Through Record: the command kept hides its password, one the secret
// check still refuses is left out, and user:password@ keeps the user.
func TestRecordKeepsNoPassword(t *testing.T) {
	s := testStore(t)
	uses := ParseHostCommands(`ssh "admin:Hunter2xyz@192.0.2.4" "mysql -uroot -pHunter2xyz -e 'show databases'"`, nil)
	if len(uses) != 1 || uses[0].User != "admin" {
		t.Fatalf("parsed: %+v", uses)
	}
	uses[0].User = "admin:Hunter2xyz" // as a caller might give it
	if err := s.Record(uses, Activity{Commands: []string{uses[0].Remote, "echo hunter2 > /root/pw", "uptime"}}); err != nil {
		t.Fatal(err)
	}
	h, ok := s.Host("192.0.2.4")
	if !ok {
		t.Fatal(s.Hosts())
	}
	if got := strings.Join(h.Activity[0].Commands, " | "); got != "mysql -uroot -p[hidden] -e 'show databases' | uptime" {
		t.Fatalf("commands: %s", got)
	}
	if strings.Join(h.Users, ",") != "admin" || strings.Contains(h.Label(), "Hunter2") {
		t.Fatalf("users: %v, label %s", h.Users, h.Label())
	}
	list, _ := os.ReadDir(filepath.Join(s.Root(), hostsDir))
	for _, e := range list {
		b, _ := os.ReadFile(filepath.Join(s.Root(), hostsDir, e.Name()))
		if strings.Contains(string(b), "Hunter2xyz") || strings.Contains(string(b), "hunter2") {
			t.Fatalf("%s keeps the password: %s", e.Name(), b)
		}
	}
}

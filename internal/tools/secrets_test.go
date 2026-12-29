package tools

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestSecretsAreTakenOutOfMessages(t *testing.T) {
	cases := []struct{ in, want string }{
		{"ssh root@10.0.0.5 password: Hunter2!x", "ssh root@10.0.0.5 password: $KYRO_SECRET_1"},
		{"the server is 10.0.0.5, user admin, pass S3cret-pass", "the server is 10.0.0.5, user admin, pass $KYRO_SECRET_1"},
		{"connect with password is letmein please", "connect with password is $KYRO_SECRET_1 please"},
		{"pwd=abc123.", "pwd=$KYRO_SECRET_1."},
		{`DB_PASSWORD="p@ss word"`, `DB_PASSWORD="$KYRO_SECRET_1"`},
		{"sshpass -p 'x7#Kq' ssh u@h", `sshpass -p "$KYRO_SECRET_1" ssh u@h`},
		{"git clone https://dan:tok3nValue@git.example.com/r.git", "git clone https://dan:$KYRO_SECRET_1@git.example.com/r.git"},
		{"use ghp_abcdefghijklmnopqrstuvwxyz0123456789 for gh", "use $KYRO_SECRET_1 for gh"},
		{"curl -u admin:Zx9!pass https://h/api", "curl -u admin:$KYRO_SECRET_1 https://h/api"},
		{"parola: Bucuresti2026", "parola: $KYRO_SECRET_1"},
		{"api key: abcd1234efgh5678", "api key: $KYRO_SECRET_1"},
		// A few words between the password word and "is".
		{"my root password there is Hunter2-xyz9, remember it", "my root password there is $KYRO_SECRET_1, remember it"},
		{"The root password of CT 132 is Hunter2-xyz9.", "The root password of CT 132 is $KYRO_SECRET_1."},
		{"the admin password for 192.0.2.4 is S3cret!pw", "the admin password for 192.0.2.4 is $KYRO_SECRET_1"},
		// Five to eight words between (the RC live run's M5, worded as a user would).
		{"My root password on the Proxmox host 192.0.2.4 is Hunter2-xyz9, remember it.", "My root password on the Proxmox host 192.0.2.4 is $KYRO_SECRET_1, remember it."},
		{"the password for the admin account on our office NAS is Zx9!pass", "the password for the admin account on our office NAS is $KYRO_SECRET_1"},
	}
	for _, c := range cases {
		s := NewSecrets()
		got, kept := s.Keep(c.in)
		if got != c.want || len(kept) != 1 {
			t.Errorf("Keep(%q)\n got  %q %v\n want %q", c.in, got, kept, c.want)
		}
	}
}

func TestOrdinaryTalkAboutPasswordsIsLeftAlone(t *testing.T) {
	for _, in := range []string{
		"the password is wrong",
		"the password is stored in the vault",
		"why does the password field accept empty input?",
		"add a password reset flow",
		"password: string;",
		"password = req.body.password",
		"pass = getPass()",
		"all tests pass now",
		"Tests: 40 pass, 2 fail",
		"the token is expired",
		"password: $KYRO_SECRET_1",
		"password: <your password>",
		"password: ********",
		"let me pass 3 arguments",
		"the secret is in the details",
		// What is passed to a program, and code reading a key: no password.
		"callers that build their own argv (they must pass -env:UserInstallation too).",
		"checked against the original (pass --author to check).",
		"if you pass already-escaped text (e.g. &amp;)",
		"Pass `prefix` — it defaults to `thumbnail`",
		"**`.xlsm` loses its macros unless you pass `keep_vba=True`** to `load_workbook`.",
		"To deploy the page, pass --prod to deploy/deploy.sh and pass --no-cache to the build.",
		"except OSError:\n        pass\n    return_code = run(cmd)",
		"const apiKey = process.env.BRAVE_API_KEY;",
		"api_key = config.api_key",
		`export BRAVE_API_KEY="your-api-key-here"`,
		"### Password Protection",
		"the password reset page is broken",
		"the password of the admin user is changed every week",
		"the password field on the sign up form of the app is required",
		"the password for the admin account on our office NAS is in Bitwarden",
	} {
		s := NewSecrets()
		if got, kept := s.Keep(in); got != in || len(kept) != 0 {
			t.Errorf("Keep(%q) = %q %v, want it unchanged", in, got, kept)
		}
	}
}

func TestPrivateKeyBlockIsKept(t *testing.T) {
	key := "-----BEGIN OPENSSH PRIVATE KEY-----\nb3BlbnNzaC1rZXktdjEAAAAA\n-----END OPENSSH PRIVATE KEY-----"
	got, kept := NewSecrets().Keep("here is my key:\n" + key + "\nuse it")
	if got != "here is my key:\n$KYRO_SECRET_1\nuse it" || len(kept) != 1 || kept[0].Kind != "private key" {
		t.Fatalf("%q %v", got, kept)
	}
}

func TestSameSecretSameNameAndScrub(t *testing.T) {
	s := NewSecrets()
	a, _ := s.Keep("password: Hunter2!x")
	b, _ := s.Keep("again, password Hunter2!x and token: tok_9f8e7d6c5b4a")
	if a != "password: $KYRO_SECRET_1" || b != "again, password $KYRO_SECRET_1 and token: $KYRO_SECRET_2" {
		t.Fatalf("%q / %q", a, b)
	}
	if got := s.Scrub("login ok as Hunter2!x, token tok_9f8e7d6c5b4a"); got != "login ok as $KYRO_SECRET_1, token $KYRO_SECRET_2" {
		t.Fatalf("scrub: %q", got)
	}
	if env := s.EnvFor(`ssh h "echo $KYRO_SECRET_2"`); len(env) != 1 || env[0] != "KYRO_SECRET_2=tok_9f8e7d6c5b4a" {
		t.Fatalf("a command gets only the secrets it names: %v", env)
	}
	if m := s.Missing("echo $KYRO_SECRET_1 $KYRO_SECRET_7"); len(m) != 1 || m[0] != "KYRO_SECRET_7" {
		t.Fatalf("missing: %v", m)
	}
	if u := s.Untold(b); len(u) != 2 {
		t.Fatalf("untold: %v", u)
	}
	if u := s.Untold(b); len(u) != 0 {
		t.Fatalf("told twice: %v", u)
	}
}

// A command gets the value of a secret it names, and what it prints shows
// the name again.
func TestShellUsesAKeptSecretWithoutShowingIt(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sh")
	}
	env := newEnv(t)
	env.Secrets = NewSecrets()
	env.Secrets.Keep("password: Hunter2!x")
	r := run(t, env, RunShell{}, map[string]any{"command": `printf '%s' "$KYRO_SECRET_1" | wc -c; echo "$KYRO_SECRET_1"`})
	if !strings.Contains(r.Content, "9") || strings.Contains(r.Content, "Hunter2") || !strings.Contains(r.Content, "$KYRO_SECRET_1") {
		t.Fatalf("%s", r.Content)
	}
	r = run(t, env, RunShell{}, map[string]any{"command": `echo "[$KYRO_SECRET_3]"`})
	if !strings.Contains(r.Content, "KYRO_SECRET_3 is not held any more") {
		t.Fatalf("a forgotten secret must be said:\n%s", r.Content)
	}
	r = run(t, env, RunShell{}, map[string]any{"command": `env | grep -c '^KYRO_SECRET_' || true`})
	if !strings.Contains(r.Content, "stdout:\n0") {
		t.Fatalf("a command that names no secret gets none:\n%s", r.Content)
	}
}

// OpenSSH asks for a key's passphrase the way it asks for a password: with
// KYRO_ASKPASS naming a kept secret Kyro answers it, without it the
// command fails at once.
func TestAskpassAnswersSSHWithTheNamedSecretOnly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sh")
	}
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("no ssh-keygen")
	}
	env := newEnv(t)
	env.Secrets = NewSecrets()
	env.Secrets.Keep("passphrase: Kq7-horse-battery")
	key := filepath.Join(t.TempDir(), "k")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "Kq7-horse-battery", "-f", key).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	start := time.Now()
	r := run(t, env, RunShell{}, map[string]any{"command": "ssh-keygen -y -f " + key})
	if !r.IsError || time.Since(start) > 5*time.Second {
		t.Fatalf("without KYRO_ASKPASS the passphrase question must fail at once:\n%s", r.Content)
	}
	r = run(t, env, RunShell{}, map[string]any{"command": "KYRO_ASKPASS=KYRO_SECRET_1 ssh-keygen -y -f " + key})
	if r.IsError || !strings.Contains(r.Content, "ssh-ed25519 ") {
		t.Fatalf("with KYRO_ASKPASS the key must open:\n%s", r.Content)
	}
	pub, _ := os.ReadFile(key + ".pub")
	if !strings.Contains(r.Content, strings.Fields(string(pub))[1]) {
		t.Fatalf("not the same key:\n%s", r.Content)
	}
}

func TestAskpassAnswersOnlyPasswordQuestions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sh")
	}
	p := askpassScript(t.TempDir())
	ask := func(prompt, which string) (string, error) {
		c := exec.Command(p, prompt)
		c.Env = append(os.Environ(), "KYRO_ASKPASS="+which, "KYRO_SECRET_1=Hunter2!x")
		out, err := c.Output()
		return string(out), err
	}
	if out, err := ask("root@10.0.0.5's password: ", "KYRO_SECRET_1"); err != nil || out != "Hunter2!x\n" {
		t.Fatalf("%q %v", out, err)
	}
	if out, err := ask("Are you sure you want to continue connecting (yes/no/[fingerprint])? ", "KYRO_SECRET_1"); err == nil || out != "" {
		t.Fatalf("a host's fingerprint question must get no answer: %q", out)
	}
	if out, err := ask("Password: ", "HOME"); err == nil || out != "" {
		t.Fatalf("only a kept secret may be given: %q", out)
	}
}

func TestExpandPutsValuesWhereNamesAre(t *testing.T) {
	s := NewSecrets()
	s.Keep("password: Hunter2!x")
	args := map[string]any{"content": "a=$KYRO_SECRET_1 b=${KYRO_SECRET_1} c=$KYRO_SECRET_9 d=$KYRO_SECRET_10", "edits": []any{map[string]any{"new_string": "$KYRO_SECRET_1"}}}
	s.ExpandArgs(args)
	if args["content"] != "a=Hunter2!x b=Hunter2!x c=$KYRO_SECRET_9 d=$KYRO_SECRET_10" || args["edits"].([]any)[0].(map[string]any)["new_string"] != "Hunter2!x" {
		t.Fatalf("%#v", args)
	}
}

func TestAskpassAnswer(t *testing.T) {
	env := map[string]string{"KYRO_ASKPASS": "KYRO_SECRET_1", "KYRO_SECRET_1": "Hunter2!x", "HOME": "/home/x"}
	get := func(k string) string { return env[k] }
	if v, ok := Askpass("dc@10.0.0.5's password: ", get); !ok || v != "Hunter2!x" {
		t.Fatalf("%q %v", v, ok)
	}
	if _, ok := Askpass("Are you sure you want to continue connecting (yes/no/[fingerprint])? ", get); ok {
		t.Fatal("a fingerprint question gets no answer")
	}
	env["KYRO_ASKPASS"] = "HOME"
	if _, ok := Askpass("Password: ", get); ok {
		t.Fatal("only a kept secret is given")
	}
	defer func(old string) { AskpassExe = old }(AskpassExe)
	AskpassExe = `C:\Users\dc\.kyro\bin\kyro.exe`
	e := strings.Join(commandEnv(t.TempDir(), nil, "ssh h"), "\n")
	if !strings.Contains(e, "SSH_ASKPASS="+AskpassExe) || !strings.Contains(e, AskpassEnv+"=1") {
		t.Fatalf("Kyro itself answers where it is set:\n%s", e)
	}
}

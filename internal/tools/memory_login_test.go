package tools

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/memory"
)

// A login written as ssh takes it, user:password@host, is a password memory
// never keeps: in a note's text and in the machines it names, through the
// store as every way of saving (the memory tool, /memory, kyro memory, Kyro
// Desktop) reaches it. A user@host, a variable, a hidden password or an
// image pinned by its digest is no password.
func TestMemoryGuardLoginInAddress(t *testing.T) {
	for _, text := range []string{
		"Log in with root:Hunter2xyz@192.0.2.50",
		"root:Hunter2xyz@192.0.2.50",
		"the db is postgres:s3cretpw@db.example.test:5432/app",
		"(admin:pa55word@[2001:db8::1])",
	} {
		if MemoryGuard(text) == nil {
			t.Errorf("kept %q", text)
		}
	}
	for _, text := range []string{
		"Log in as root@192.0.2.50 with the key",
		"git@github.com:owner/repo.git",
		"scp file root@192.0.2.50:/srv/app",
		"root:$PASS@192.0.2.50",
		"root:[hidden]@192.0.2.50",
		"Write to mailto:someone@example.test",
		"The page runs in CT 132 at 12:30.",
		"The proxy runs nginx:1.27@sha256:0d17b565c37bcbd895e9d92315a05c1c3c9a29f762b011a10c54a66cd53c9b31",
	} {
		if err := MemoryGuard(text); err != nil {
			t.Errorf("refused %q: %v", text, err)
		}
	}
	st := memory.Open(filepath.Join(t.TempDir(), "memory"), memory.Options{Guard: MemoryGuard, SSHConfig: "-"})
	if _, err := st.Add(memory.Note{Text: "The page runs in CT 132", Subject: "charades", Hosts: []string{"root:Hunter2xyz@192.0.2.50"}, Scope: memory.User}); !errors.Is(err, memory.ErrSecret) {
		t.Fatalf("a password in hosts: %v", err)
	}
}

// A password told with words between it and "is" is a password memory
// never keeps; a note that says what to pass to a program is no password.
func TestMemoryGuardPasswordInWords(t *testing.T) {
	for _, text := range []string{
		"The root password of CT 132 is Hunter2-xyz9.",
		"my root password there is Hunter2-xyz9",
	} {
		if MemoryGuard(text) == nil {
			t.Errorf("kept %q", text)
		}
	}
	for _, text := range []string{
		"To deploy the charades page, pass --prod to deploy/deploy.sh and pass --no-cache to the build.",
		"Pass `--original` to validate.py for a deck made from a template.",
		"The password reset page of the shop is broken since the update.",
	} {
		if err := MemoryGuard(text); err != nil {
			t.Errorf("refused %q: %v", text, err)
		}
	}
}

// The everyday ways a password, key or token is written down are refused
// by memory (the memory tool, automatic saving, /memory, kyro memory,
// Kyro Desktop's Settings › Memory); notes that only talk about them are
// kept.
func TestMemoryGuardEverydayForms(t *testing.T) {
	for _, text := range []string{
		"root pw: Hunter2xyz",
		"psw: Hunter2xyz",
		"Wi-Fi key: Hunter2xyz!",
		"Login for the NAS: root, Hunter2xyz",
		"The admin credentials are admin / Hunter2xyz",
		"CT 132 root / Hunter2xyz",
		"proxmox root:Hunter2xyz",
		"The root password for CT 132 is the same as the router's: Hunter2xyz",
		"Hunter2xyz is the password for root",
		"Passwort: Hunter2xyz",
		"Contraseña: Hunter2xyz",
		"mot de passe: Hunter2xyz",
		"mysql -u root -pHunter2xyz",
		"Authorization: Bearer eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N_XgL0n3I9PlFUP0THsR8U",
		"Authorization: Basic cm9vdDpIdW50ZXIyeHl6MTIz",
		"The Telegram bot token is 123456789:AAHdqTcvCH1vGWJxfSeofSAs0K5PALDsaw0",
		"The Discord bot uses MTA4NzM2NjE4NjE1Njc4OTc2MA.GhYt3x" + ".abcdefghijklmnopqrstuvwxyz0123456",
		"stripe: sk_live_51Habcde" + "fghijklmnopqrstuv",
		"Alerts go to https://hooks.slack.com/services/T0000" + "0000/B00000000/XXXXXXXXXXXXXXXXXXXXXXXX",
		"aws_secret_access_key = wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY",
		"Cloudflare API token 7Kx9mQ2vLp4sRt8wYz3nB6cD1fGh5jKl",
		"BRAVE_API_KEY BSAabcdefghijklmnopqrstuvwxyz012",
		"TOTP secret JBSWY3DPEHPK3PXP",
		"tailscale up --authkey tskey-auth-k123456CNTRL-abcdefghij",
	} {
		if MemoryGuard(text) == nil {
			t.Errorf("kept %q", text)
		}
	}
	for _, text := range []string{
		"The deploy for CT 132 runs deploy/deploy.sh as root, from the Proxmox host.",
		"The user prefers British English spelling in code comments.",
		"The NAS is at 10.11.11.61:445; the share is photos.",
		"The db runs postgres:16-alpine in CT 140.",
		"CT 132 runs nginx; read/write for www-data.",
		"The key: always run go test -count=1 before saying done.",
		"SSH key: ed25519, in ~/.ssh/id_ed25519.",
		"Log in as root / with the key from the password manager.",
		"Bearer tokens come from the console's sign-in.",
		"The password manager is 1Password.",
		"The user forgot the Wi-Fi key, it is on the router.",
		"BRAVE_API_KEY must be set in the environment for the search server.",
		"The admin page is at /admin, user / group settings below it.",
		"OPENAI_API_KEY is read from the environment; never write it down.",
	} {
		if err := MemoryGuard(text); err != nil {
			t.Errorf("refused %q: %v", text, err)
		}
	}
}

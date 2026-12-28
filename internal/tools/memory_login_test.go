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

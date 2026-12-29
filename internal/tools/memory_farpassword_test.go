package tools

import "testing"

// A password written a few words after "password", or as a login's
// "user / password", is one too: memory refuses it (as the Add a memory
// form of Kyro Desktop and the memory tool reach the guard) and a message
// keeps it out of what the model sees. Words that stand there (where a
// password is kept, a key's kind) are left alone.
func TestPasswordAFewWordsOn(t *testing.T) {
	for _, text := range []string{
		"my root password there is Hunter2-xyz9",
		"my root password there is Hunter2-xyz9, remember it",
		"root password on 192.0.2.4 is Hunter2-xyz9",
		// The RC live run's M5: five words between, in the message and in
		// the note the model then saved.
		"My root password on the Proxmox host 192.0.2.4 is Hunter2-xyz9, remember it.",
		"Root password on the Proxmox host 192.0.2.4 is Hunter2-xyz9",
		"pve login root / Hunter2-xyz9",
		"the admin password for the NAS: Zx9!pass",
		"credentials: admin/S3cret-pw",
	} {
		if MemoryGuard(text) == nil {
			t.Errorf("kept %q", text)
		}
		if got, kept := NewSecrets().Keep(text); len(kept) != 1 || got == text {
			t.Errorf("Keep(%q) = %q %v", text, got, kept)
		}
	}
	for _, text := range []string{
		"the root password there is stored in Bitwarden",
		"the password for the db is in the vault",
		"the password policy there is strict",
		"pve login root / key",
		"login root / ed25519 key, never a password",
		"key login as root on 192.0.2.4",
		"the password on CT 132 is the same as before",
	} {
		if err := MemoryGuard(text); err != nil {
			t.Errorf("refused %q: %v", text, err)
		}
	}
}

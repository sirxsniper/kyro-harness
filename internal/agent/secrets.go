package agent

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// KeepSecrets takes the passwords, keys and tokens out of what the user
// typed before anything else sees it: the model, the session file, the
// screen's history. Each stands there as its name ($KYRO_SECRET_1); Kyro
// holds the values in memory for this session only.
func (a *Agent) KeepSecrets(text string) (string, []tools.Kept) {
	return a.secrets().Keep(text)
}

// ScrubSecrets writes any kept secret in text back as its name.
func (a *Agent) ScrubSecrets(text string) string { return a.secrets().Scrub(text) }

func (a *Agent) secrets() *tools.Secrets {
	if a.env == nil {
		return nil
	}
	return a.env.Secrets
}

// secretsNote tells the model, once for each, what the secrets in a message
// are and how to use them without seeing them.
func (a *Agent) secretsNote(text string) string {
	kept := a.secrets().Untold(text)
	if len(kept) == 0 {
		return ""
	}
	var names []string
	password, other := "", false
	for _, k := range kept {
		names = append(names, fmt.Sprintf("$%s (a %s)", k.Name, k.Kind))
		if k.Kind == "password" && password == "" {
			password = k.Name
		} else if k.Kind != "password" {
			other = true
		}
	}
	ref := "\"$" + kept[0].Name + "\""
	if sh := strings.ToLower(filepath.Base(a.cfg.Shell)); strings.Contains(sh, "powershell") || strings.Contains(sh, "pwsh") {
		ref = "$env:" + kept[0].Name
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Kyro took %s out of this message before you saw it: %s. You never see the value; a command that names it gets it (%s in the command).", count(len(kept), "secret"), strings.Join(names, ", "), ref)
	if password != "" {
		fmt.Fprintf(&b, " For a password prompt (ssh, scp, ssh-copy-id, sudo -A), put KYRO_ASKPASS=%s before the command and Kyro answers it; a new host needs -o StrictHostKeyChecking=accept-new.", password)
	}
	b.WriteString(" Use it only for what the user asked. Put it in a file only when they ask: write its name and Kyro writes the value; a file that holds it shows the name, so keep the name when you edit there.")
	if password != "" {
		b.WriteString(" If it opens a machine, set up key login first: ssh-keygen -t ed25519 if there is no key in ~/.ssh, ssh-copy-id with KYRO_ASKPASS (Kyro asks the user before a key goes on another machine, every time: after a no, use the password for what they asked and leave the key), then check that ssh -o BatchMode=yes gets in. Then tell the user it works with the key and that they should change that password, since it was typed into the chat.")
	}
	if other {
		b.WriteString(" When the work with a token or key is done, tell the user to revoke it and make a new one, since it was typed into the chat.")
	}
	// A model that was asked to remember it says so plainly: the RC live
	// run's model answered "Remembered" for a password held this session
	// only, which memory refuses.
	b.WriteString(" Kyro forgets it when this session closes, and memory never keeps it: if the user asked you to remember it, tell them it is kept for this session only.")
	return b.String()
}

func count(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

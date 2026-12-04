package agent

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
)

// affinity is the id the server keeps this conversation's cache by
// (provider.Request.Session): for the main conversation the session's own,
// the same across kyro -c and /resume and another after /new; for a helper
// the session's with its own conversation's after it. Each bench run has a
// session of its own, so an id of its own. Without a session log, an id of
// this agent's own.
func (a *Agent) affinity() string {
	a.mu.Lock()
	id := a.cfg.Log.ID()
	if id == "" {
		if a.ownID == "" {
			var b [12]byte
			rand.Read(b[:])
			a.ownID = "kyro-" + hex.EncodeToString(b[:])
		}
		id = a.ownID
	}
	a.mu.Unlock()
	if a.sub == "" {
		return id
	}
	return id + ":" + a.convID()
}

// answeredLine is the line saying which model answered, when the server
// says another than the one asked for answered: once for each change, not
// at every step. "" when there is nothing to say.
func (a *Agent) answeredLine(asked, answered string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if answered == "" {
		return ""
	}
	if sameModel(asked, answered) {
		a.answeredBy = ""
		return ""
	}
	if strings.EqualFold(a.answeredBy, answered) {
		return ""
	}
	a.answeredBy = answered
	return fmt.Sprintf("The reply came from %s, not %s.", answered, asked)
}

// sameModel reports a model the server names as the one asked for: the same
// name in any case, a dated version of it (gpt-4o and gpt-4o-2024-08-06), or
// the same name under a provider's prefix (models/x and x).
func sameModel(asked, answered string) bool {
	a, b := strings.ToLower(strings.TrimSpace(asked)), strings.ToLower(strings.TrimSpace(answered))
	if a == "" || a == b || strings.HasPrefix(b, a+"-") {
		return true
	}
	return a[strings.LastIndex(a, "/")+1:] == b[strings.LastIndex(b, "/")+1:]
}

package signin

import (
	"context"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// Kyro Cloud's 403s are the console's own lines (it switched Kyro Cloud off
// for the account or for everyone, or this sign-in cannot use it): said as
// they are, never as "HTTP 403: …", and never tried again.
func TestKyroCloudForbiddenIsTheConsolesLine(t *testing.T) {
	home(t)
	useClock(t)
	c := newConsole(t)
	s := c.signIn(t, "kyro", time.Hour)
	for _, msg := range []string{
		"Kyro Cloud is switched off for your account. Ask the console's owner to switch it on.",
		"Kyro Cloud is switched off on this console.",
		"Kyro Cloud works in Kyro Code and Kyro Desktop.",
	} {
		c.forbid = msg
		_, err := clientOn(c, s).Models(context.Background())
		if err == nil || err.Error() != msg || provider.SignInLine(err) != msg || provider.Transient(err) {
			t.Errorf("%s: %v (line %q)", msg, err, provider.SignInLine(err))
		}
	}
	// Any other 403 is left as the server said it.
	c.forbid = "Only the owner loads models."
	_, err := clientOn(c, s).Models(context.Background())
	if err == nil || provider.SignInLine(err) != "" {
		t.Errorf("another 403 got a line: %v", err)
	}
}

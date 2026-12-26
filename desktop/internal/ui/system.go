package ui

import (
	"errors"
	"net/url"
	"strings"

	"github.com/sirxsniper/kyro-harness/desktop/internal/api"
)

// The system's own things: files opened, dialogs, the clipboard and the
// notifications. Built in the services phase (docs/desktop/PLAN.md, S4).

// OpenPath opens a file or folder.
func (d *Desktop) OpenPath(req api.OpenPathRequest) error { return errNotYet }

// PickFiles asks for files.
func (d *Desktop) PickFiles(req api.PickRequest) ([]string, error) { return nil, errNotYet }

// PickSave asks where to save a file.
func (d *Desktop) PickSave(req api.PickRequest) (string, error) { return "", errNotYet }

// ClipboardWrite puts text on the clipboard.
func (d *Desktop) ClipboardWrite(text string) error {
	if d.app == nil {
		return errors.New("no app")
	}
	if !d.app.Clipboard.SetText(text) {
		return errors.New("the clipboard could not be written")
	}
	return nil
}

// EditText opens text in the user's editor and returns it as saved.
func (d *Desktop) EditText(text string) (string, error) { return text, errNotYet }

// notify shows a session's call as the system's notification while the
// window is not in front (S4 builds it; Prefs.Notify decides when).
func (d *Desktop) notify(session, title, body string) {}

// safeURL reports an address OpenExternal may open: http, https or mailto.
func safeURL(s string) bool {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil {
		return false
	}
	switch u.Scheme {
	case "http", "https":
		return u.Host != ""
	case "mailto":
		return u.Opaque != ""
	}
	return false
}

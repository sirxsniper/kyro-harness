package ui

import "github.com/sirxsniper/kyro-harness/desktop/internal/api"

// Files made ready for a message: pictures and texts attached (their blobs
// made for the window), other files mentioned as @path. Built in the
// services phase (docs/desktop/PLAN.md, S2).

// Attach prepares local files for a message.
func (d *Desktop) Attach(paths []string) ([]api.AttachFile, error) { return nil, errNotYet }

// AttachData saves data the window has as a file to attach.
func (d *Desktop) AttachData(name, mime, base64 string) (api.AttachFile, error) {
	return api.AttachFile{}, errNotYet
}

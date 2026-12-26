package ui

import "github.com/sirxsniper/kyro-harness/desktop/internal/api"

// Kyro Desktop's own updates: its releases, never Kyro Code's. Built in
// the services phase (docs/desktop/PLAN.md, S5).

// Update says whether a newer Kyro Desktop is out.
func (d *Desktop) Update(check bool) (api.UpdateInfo, error) {
	return api.UpdateInfo{Current: Version, State: "off"}, nil
}

// InstallUpdate installs the newer version and restarts.
func (d *Desktop) InstallUpdate() error { return errNotYet }

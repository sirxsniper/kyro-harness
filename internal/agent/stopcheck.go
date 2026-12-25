package agent

import (
	"github.com/sirxsniper/kyro-harness/internal/bg"
	"github.com/sirxsniper/kyro-harness/internal/permission"
)

// stopTable is the process list the permission check judges a stop by:
// which processes this Kyro started (see bg.RunningProcs).
func stopTable() ([]permission.Proc, error) {
	rs, err := bg.RunningProcs()
	if err != nil {
		return nil, err
	}
	out := make([]permission.Proc, 0, len(rs))
	for _, r := range rs {
		out = append(out, permission.Proc{PID: r.PID, Name: r.Name, Cmd: r.Cmd, Own: r.Own})
	}
	return out, nil
}

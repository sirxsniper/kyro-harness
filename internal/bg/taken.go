package bg

import "sync"

// Jobs an earlier Kyro Code left running when it was asked to stop (see
// tools.TakeLeftJobs) are taken over by a later one: their processes count
// as its own for the stop check, as the jobs it started itself do, so it
// may stop them. A job is its process group, as it was started in one.

type takenGroup struct {
	pgid    int
	created string // the group's first process began no earlier
}

var (
	takenMu sync.Mutex
	taken   []takenGroup
	// groupProcs lists a group's processes; a variable so tests can give
	// their own.
	groupProcs = GroupProcs
)

// TakeGroup makes the processes of process group pgid that began no
// earlier than created count as this Kyro Code's own (RunningProcs).
func TakeGroup(pgid int, created string) {
	takenMu.Lock()
	defer takenMu.Unlock()
	for _, g := range taken {
		if g.pgid == pgid {
			return
		}
	}
	taken = append(taken, takenGroup{pgid, created})
}

// DropGroup ends what TakeGroup gave: the group has ended.
func DropGroup(pgid int) {
	takenMu.Lock()
	defer takenMu.Unlock()
	for i, g := range taken {
		if g.pgid == pgid {
			taken = append(taken[:i], taken[i+1:]...)
			return
		}
	}
}

// markTaken marks the processes of the groups taken over as this Kyro
// Code's own.
func markTaken(all []Running) []Running {
	takenMu.Lock()
	groups := append([]takenGroup(nil), taken...)
	takenMu.Unlock()
	if len(groups) == 0 {
		return all
	}
	own := map[int]bool{}
	for _, g := range groups {
		for _, p := range groupProcs(g.pgid, g.created) {
			own[p.PID] = true
		}
	}
	for i := range all {
		if own[all[i].PID] && all[i].Mine {
			all[i].Own = true
		}
	}
	return all
}

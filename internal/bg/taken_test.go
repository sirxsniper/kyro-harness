package bg

import "testing"

// H7: the processes of a job an earlier Kyro Code left running, once this
// one took it over, count as its own for the stop check; another user's
// never do, and none do once the job has ended.
func TestTakenGroupsAreOwn(t *testing.T) {
	groupProcs = func(pgid int, after string) []Running {
		if pgid == 700 && after == "1234" {
			return []Running{{Proc: Proc{PID: 700}}, {Proc: Proc{PID: 701}}}
		}
		return nil
	}
	t.Cleanup(func() { groupProcs = GroupProcs })
	all := []Running{{Proc: Proc{PID: 700}, Mine: true}, {Proc: Proc{PID: 701}}, {Proc: Proc{PID: 900}, Mine: true}}
	if got := markTaken(append([]Running(nil), all...)); got[0].Own || got[2].Own {
		t.Fatalf("nothing taken yet: %+v", got)
	}
	TakeGroup(700, "1234")
	TakeGroup(700, "1234")
	got := markTaken(append([]Running(nil), all...))
	if !got[0].Own || got[1].Own || got[2].Own {
		t.Fatalf("taken: %+v", got)
	}
	DropGroup(700)
	if got := markTaken(append([]Running(nil), all...)); got[0].Own {
		t.Fatalf("dropped: %+v", got)
	}
}

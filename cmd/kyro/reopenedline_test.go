package main

import (
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// Reopening a session from /resume says how to carry on a running
// workflow, and only that: a workflow dropped on the reopen is not one to
// carry on. A goal still set follows in sentences of its own.
func TestReopenedLine(t *testing.T) {
	active := &tools.Goal{Status: "active", Text: "The tags work."}
	paused := &tools.Goal{Status: "paused", Why: "you paused it", Text: "The tags work"}
	for _, c := range []struct {
		r    agent.Resumed
		want string
	}{
		{agent.Resumed{}, "Reopened “tags” · 4 messages. Carry on where you left off."},
		{agent.Resumed{Phase: "review"}, "Reopened “tags” · 4 messages. The workflow was in Review when Kyro closed: say \"carry on with the workflow\" to go on."},
		{agent.Resumed{Dropped: true, PlanFile: ".kyro/plans/tags.md"}, "Reopened “tags” · 4 messages. The workflow was still planning when Kyro closed, so it was not reopened; its plan stays in .kyro/plans/tags.md."},
		{agent.Resumed{Goal: active}, "Reopened “tags” · 4 messages. The goal is still set: The tags work (0 of 0 criteria passed before Kyro closed). Your next message carries it on, or /goal resume."},
		{agent.Resumed{Phase: "build", Goal: active}, "Reopened “tags” · 4 messages. The workflow was in Build when Kyro closed: say \"carry on with the workflow\" to go on. The goal is still set: The tags work (0 of 0 criteria passed before Kyro closed). Your next message carries it on, or /goal resume."},
		{agent.Resumed{Goal: paused}, "Reopened “tags” · 4 messages. The goal is paused: you paused it. Goal: The tags work. /goal resume carries it on; /goal clear ends it."},
		{agent.Resumed{Goal: &tools.Goal{Status: "paused", Why: "you paused it", Text: "Make the tags work!"}}, "Reopened “tags” · 4 messages. The goal is paused: you paused it. Goal: Make the tags work! /goal resume carries it on; /goal clear ends it."},
		{agent.Resumed{Dropped: true, Goal: paused}, "Reopened “tags” · 4 messages. The workflow was still planning when Kyro closed, so it was not reopened. The goal is paused: you paused it. Goal: The tags work. /goal resume carries it on; /goal clear ends it."},
	} {
		if got := reopenedLine("“tags”", 4, c.r); got != c.want {
			t.Errorf("%+v:\n got %q\nwant %q", c.r, got, c.want)
		}
	}
}

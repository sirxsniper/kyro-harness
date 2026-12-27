package coretest

import (
	"strings"
	"testing"

	fm "github.com/sirxsniper/kyro-harness/desktop/test/fakemodel"
)

// A subagent runs on the same server with its own instructions and comes
// back as an agent item with its report; a background job shows as a job
// item and ends.
func TestSubagentAndBackgroundJob(t *testing.T) {
	sc := oneModel(
		fm.Turn{Name: "helper", Times: 1, Match: fm.Match{User: "^use a helper"}, Reply: []fm.Step{
			{Tool: "agent", Args: raw(`{"role":"explorer","task":"List the files here and report them.","title":"Look around"}`)},
		}},
		fm.Turn{Name: "sub", Match: fm.Match{User: "List the files here and report them"}, Reply: []fm.Step{{Text: "Report: one file, README.md."}}},
		fm.Turn{Name: "after-agent", Match: fm.Match{Tool: "agent"}, Reply: []fm.Step{{Text: "The helper said: {{tool_result}}"}}},
		fm.Turn{Name: "job", Times: 1, Match: fm.Match{User: "^start a job"}, Reply: []fm.Step{
			{Tool: "run_shell_command", Args: raw(`{"command":"ping -n 3 127.0.0.1","is_background":true}`)},
		}},
		fm.Turn{Name: "after-job", Match: fm.Match{Tool: "run_shell_command"}, Reply: []fm.Step{{Text: "The job runs."}}},
	)
	s, srv, _ := ready(t, sc, HomeOptions{Files: map[string]string{"README.md": "# Project\n"}}, StartOptions{Args: []string{"--mode", "auto"}})
	s.Idle()

	s.Turn("use a helper")
	agent := s.WaitItem("the agent item", Kind("agent"))
	if agent.Fields["view"] != "work" {
		t.Fatalf("agent item %+v", agent.Fields)
	}
	sub := false
	for _, c := range srv.Chats() {
		sub = sub || c.Turn == "sub"
	}
	if !sub {
		var turns []string
		for _, c := range srv.Chats() {
			turns = append(turns, c.Turn+": "+strings.SplitN(c.System, "\n", 2)[0])
		}
		t.Fatalf("the subagent did not ask the model: %v", turns)
	}
	s.WaitItem("the agent's report", func(it Item) bool {
		return it.Kind == "agent" && strings.Contains(it.Str("report"), "Report: one file")
	})
	s.WaitItem("the main reply", Kind("assistant_message", "The helper said: Report: one file"))
	s.Idle()

	s.Turn("start a job")
	job := s.WaitItem("the job item", Kind("job"))
	if job.Fields["view"] != "work" {
		t.Fatalf("job item %+v", job.Fields)
	}
	s.WaitItem("the job ended", func(it Item) bool {
		st := it.Str("state")
		return it.Kind == "job" && st != "" && st != "running" && st != "starting"
	})
}

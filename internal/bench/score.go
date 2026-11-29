package bench

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// A judged run gets a score out of 100: 60 for what the prompt asks for,
// 25 for working, 15 for how it got there. The judge says what is met and
// what works; Kyro does the sums, the same way every time.

// How a requirement is met.
const (
	Met     = "met"
	Partial = "partial"
	Missing = "missing"
)

// Requirement is one thing the prompt asks for, as the judge read it, and
// how the work meets it.
type Requirement struct {
	Text     string `json:"requirement"`
	Result   string `json:"result"`
	Evidence string `json:"evidence,omitempty"`
}

// Works is whether what the run made works, as the judge and Kyro found
// it.
type Works struct {
	Starts       bool     `json:"starts"`        // it opens or starts without errors
	ScriptErrors bool     `json:"script_errors"` // its page has script errors
	TestsFail    bool     `json:"tests_fail"`    // its own tests fail
	PhoneBroken  bool     `json:"phone_broken"`  // its page breaks at phone width
	Problems     []string `json:"problems,omitempty"`
}

// Shot is a picture Kyro took of the page, saved in the run folder.
type Shot struct {
	File         string   `json:"file"` // its name in the run folder
	Width        int      `json:"width"`
	Height       int      `json:"height"`
	ScriptErrors int      `json:"script_errors,omitempty"`
	Console      []string `json:"console,omitempty"`
}

// Judgement is what the judge made of a run.
type Judgement struct {
	Checklist []Requirement `json:"checklist,omitempty"`
	Works     Works         `json:"works"`
	Run       string        `json:"run,omitempty"` // how to run it, when it is not a page
	Shots     []Shot        `json:"shots,omitempty"`
	MS        int64         `json:"ms"`
	Calls     int           `json:"calls,omitempty"` // the judge's model calls
	Tools     int           `json:"tools,omitempty"` // and tool calls
	Tokens    int           `json:"tokens,omitempty"`
	Error     string        `json:"error,omitempty"` // why it was not judged ("" when it was)
}

// Rating is the user's own score of a run.
type Rating struct {
	Score int       `json:"score"` // 1 to 10
	Note  string    `json:"note,omitempty"`
	At    time.Time `json:"at"`
}

// Score is a judged run's score and its parts.
type Score struct {
	Total        int `json:"total"`
	Requirements int `json:"requirements"` // of 60
	Met          int `json:"met"`
	Partial      int `json:"partial,omitempty"`
	Of           int `json:"of"` // requirements in all
	Works        int `json:"works"`
	// Problems are what took points off working, in a few words each.
	Problems   []string `json:"problems,omitempty"`
	Efficiency int      `json:"efficiency"` // of 15
}

// Most points each part gives.
const (
	RequirementsMost = 60
	WorksMost        = 25
	EfficiencyMost   = 15
)

// ComputeScore is the score of a judged run (nil when the judge gave no
// checklist). earlier are the earlier runs of the same test: on a later
// run, efficiency is also scaled by the time and tokens of the best of
// them that finished.
func ComputeScore(r *PromptResult, earlier []*PromptResult) *Score {
	j := r.Judge
	if j == nil || j.Error != "" || len(j.Checklist) == 0 {
		return nil
	}
	s := &Score{Of: len(j.Checklist)}
	for _, q := range j.Checklist {
		switch q.Result {
		case Met:
			s.Met++
		case Partial:
			s.Partial++
		}
	}
	req := float64(RequirementsMost) * (float64(s.Met) + float64(s.Partial)/2) / float64(s.Of)
	s.Requirements = int(math.Round(req))

	s.Works = WorksMost
	take := func(n int, why string) {
		s.Works -= n
		s.Problems = append(s.Problems, why)
	}
	if !j.Works.Starts {
		take(25, "it does not start")
	}
	if j.Works.ScriptErrors {
		take(10, "script errors")
	}
	if j.Works.TestsFail {
		take(10, "failing tests")
	}
	if j.Works.PhoneBroken {
		take(5, "a broken phone layout")
	}
	s.Works = max(s.Works, 0)

	eff := float64(max(EfficiencyMost-2*r.Refused-r.ToolErrors, 0))
	s.Efficiency = int(math.Round(eff * ScaleFactor(r, earlier)))
	s.Total = s.Requirements + s.Works + s.Efficiency
	return s
}

// bestEarlier is the fastest time and the fewest tokens of the earlier
// runs that finished (0 when none did), which a later run's efficiency is
// scaled against.
func bestEarlier(earlier []*PromptResult) (ms int64, tokens int) {
	for _, e := range earlier {
		if e.Outcome != Finished || e.AgentMS <= 0 {
			continue
		}
		if ms == 0 || e.AgentMS < ms {
			ms = e.AgentMS
		}
		if t := e.Tokens(); t > 0 && (tokens == 0 || t < tokens) {
			tokens = t
		}
	}
	return ms, tokens
}

// ScaleFactor is what a run's efficiency is scaled by against the earlier
// runs of its test: the mean of its time and its tokens, each against the
// best of the earlier runs that finished and at most 1. It is 1 when none
// of them finished, or the run did no work.
func ScaleFactor(r *PromptResult, earlier []*PromptResult) float64 {
	bestMS, bestTokens := bestEarlier(earlier)
	if bestMS <= 0 || r.AgentMS <= 0 {
		return 1
	}
	ft := math.Min(1, float64(bestMS)/float64(r.AgentMS))
	fk := 1.0
	if bestTokens > 0 && r.Tokens() > 0 {
		fk = math.Min(1, float64(bestTokens)/float64(r.Tokens()))
	}
	return (ft + fk) / 2
}

// FirstRunWords says a run is the first of its test: "this is the first
// run of this test", on this project for a test on a copy of the project,
// which may have run on another.
func FirstRunWords(r *PromptResult) string {
	if r.Project != "" {
		return "this is the first run of this test on this project"
	}
	return "this is the first run of this test"
}

// JudgeTime is the judging's time, took, on the Time line: "judged in
// 1m 20s", or "the judge 2.0s" for one that gave no judgement (stopped or
// failed).
func JudgeTime(j *Judgement, took string) string {
	if j.Error != "" {
		return "the judge " + took
	}
	return "judged in " + took
}

// ScoreWords is a run's score and its parts in a line: "82 · requirements
// 13 of 16 · works · efficiency 11 of 15", with the user's own score
// when there is one: "Kyro 82 · you 7/10 · requirements ...".
func ScoreWords(r *PromptResult) string {
	s := r.Score
	if s == nil {
		return ""
	}
	head := fmt.Sprint(s.Total)
	if r.Rating != nil {
		head = fmt.Sprintf("Kyro %d · you %d/10", s.Total, r.Rating.Score)
	}
	return head + " · " + s.Parts()
}

// Parts are the score's parts in words.
func (s *Score) Parts() string {
	req := fmt.Sprintf("requirements %d of %d", s.Met, s.Of)
	if s.Partial > 0 {
		req += fmt.Sprintf(" (%d in part)", s.Partial)
	}
	works := "works"
	if s.Works < WorksMost {
		works = fmt.Sprintf("works %d of %d (%s)", s.Works, WorksMost, strings.Join(s.Problems, ", "))
	}
	return req + " · " + works + fmt.Sprintf(" · efficiency %d of %d", s.Efficiency, EfficiencyMost)
}

// BothScores is Kyro's score and the user's in a few words: "Kyro 82 ·
// you 7/10", either alone, or "" with neither.
func BothScores(r *PromptResult) string {
	var parts []string
	if r.Score != nil {
		parts = append(parts, fmt.Sprintf("Kyro %d", r.Score.Total))
	}
	if r.Rating != nil {
		parts = append(parts, fmt.Sprintf("you %d/10", r.Rating.Score))
	}
	return strings.Join(parts, " · ")
}

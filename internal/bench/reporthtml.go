package bench

import (
	"bytes"
	"fmt"
	"html/template"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// Every run leaves report.html in its folder: the score and its parts,
// the checklist with its evidence, the pictures of the page, the figures,
// the earlier runs of the test and the user's own score. It is one file
// with its style inside, the pictures beside it, in Kyro's colours, light
// or dark as the system is, and it reads on a phone.

// ReportName is the report's file in the run folder; a run that made a
// file of that name itself keeps it, and the report is BenchReportName.
const (
	ReportName      = "report.html"
	BenchReportName = "bench-report.html"
)

// WriteReport writes the run's report.html (again, when it has one) and
// keeps its path on r.
func WriteReport(r *PromptResult) error {
	if r.Dir == "" {
		return fmt.Errorf("the run has no folder")
	}
	path := r.Report
	if path == "" {
		path = filepath.Join(r.Dir, ReportName)
		if _, err := os.Stat(path); err == nil {
			path = filepath.Join(r.Dir, BenchReportName)
		}
	}
	r.Report = path
	var b bytes.Buffer
	if err := reportPage.Execute(&b, reportData(r)); err != nil {
		return err
	}
	return os.WriteFile(path, b.Bytes(), 0o644)
}

type reportRow struct{ Label, Value string }

type reportPart struct {
	Name       string
	Points     int
	Most       int
	Percent    int
	Text       string
	Muted      bool
	Background string
}

type reportEarlier struct {
	When, Outcome, Kyro, You, Time, Tokens string
	Line                                   string // the same in a line, for a narrow screen
}

type reportView struct {
	Title, Name, Category, When, Model, Outcome, OutcomeKind string
	Reason                                                   string // why the run ended so, under the outcome
	Prompt                                                   string
	Reply                                                    string
	Judged                                                   bool
	NotJudged                                                string
	Total                                                    int
	Parts                                                    []reportPart
	Rating                                                   *Rating
	Open                                                     template.URL
	OpenText                                                 string
	OpenNote                                                 string
	Run                                                      string
	Checklist                                                []Requirement
	Works                                                    []reportRow
	WorksOK                                                  bool
	Shots                                                    []Shot
	Figures                                                  []reportRow
	Earlier                                                  []reportEarlier
	LastRun, FirstRun                                        string
	Folder                                                   string
}

func reportData(r *PromptResult) reportView {
	v := reportView{
		Title: r.Name + " · Kyro bench", Name: r.Name, Category: r.Category,
		When: r.Started.Format("2 January 2006, 15:04"), Prompt: strings.TrimSpace(r.Prompt), Reply: r.Reply,
		Outcome: capital(r.Outcome), OutcomeKind: r.Outcome, Rating: r.Rating, Folder: r.Dir,
	}
	if why := strings.TrimSpace(r.Reason); why != "" {
		v.Reason = capital(why)
		if !strings.ContainsAny(why[len(why)-1:], ".!?") {
			v.Reason += "."
		}
	}
	v.Model = r.Model
	switch r.Effort {
	case "":
	case "none":
		v.Model += " · no reasoning"
	default:
		v.Model += " · " + r.Effort + " reasoning"
	}
	j := r.Judge
	switch {
	case r.Score != nil:
		s := r.Score
		v.Judged, v.Total = true, s.Total
		req := fmt.Sprintf("%d of %d met", s.Met, s.Of)
		if s.Partial > 0 {
			req += fmt.Sprintf(", %d in part", s.Partial)
		}
		works := "Opens and runs without errors."
		if len(s.Problems) > 0 {
			works = capital(strings.Join(s.Problems, ", ")) + "."
		}
		eff := "No refused actions and no tool errors."
		var cost []string
		if r.Refused > 0 {
			cost = append(cost, countWords(r.Refused, "refused action", "refused actions"))
		}
		if r.ToolErrors > 0 {
			cost = append(cost, countWords(r.ToolErrors, "tool error", "tool errors"))
		}
		if len(cost) > 0 {
			eff = capital(strings.Join(cost, " and ")) + "."
		}
		// Said only when the scaling took points off: rounding can keep the
		// full figure, and a figure at 0 has none to lose.
		if unscaled := max(EfficiencyMost-2*r.Refused-r.ToolErrors, 0); s.Efficiency < unscaled {
			eff += " " + scaledWords(r)
		}
		v.Parts = []reportPart{
			{Name: "Requirements", Points: s.Requirements, Most: RequirementsMost, Text: req},
			{Name: "Works", Points: s.Works, Most: WorksMost, Text: works},
			{Name: "Efficiency", Points: s.Efficiency, Most: EfficiencyMost, Text: eff},
		}
		for i := range v.Parts {
			p := &v.Parts[i]
			p.Percent = p.Points * 100 / p.Most
		}
	case j != nil && j.Error != "":
		v.NotJudged = "Not judged: " + j.Error + "."
	default:
		v.NotJudged = "Not judged: " + notJudgedWhy(r) + "."
	}
	if j != nil {
		v.Checklist = j.Checklist
		v.Shots = j.Shots
		v.Run = j.Run
		if j.Error == "" && len(j.Checklist) > 0 {
			w := j.Works
			v.WorksOK = w.Starts && !w.ScriptErrors && !w.TestsFail && !w.PhoneBroken
			// Script errors and the phone width are a page's: a script, an
			// answer or a fix has none to check.
			page := len(j.Shots) > 0 || w.ScriptErrors || w.PhoneBroken ||
				r.Product != nil && (r.Product.Kind == ProductPage || r.Product.Kind == ProductServer)
			v.Works = []reportRow{{"Starts", yesNo(w.Starts, "opens or starts without errors", "does not open or start without errors")}}
			if page {
				v.Works = append(v.Works, reportRow{"Script errors", yesNo(!w.ScriptErrors, "none in the page", "the page logs script errors")})
			}
			v.Works = append(v.Works, reportRow{"Its tests", yesNo(!w.TestsFail, "pass, or there are none", "fail")})
			if page {
				v.Works = append(v.Works, reportRow{"Phone width", yesNo(!w.PhoneBroken, "nothing breaks at 390x844", "the layout breaks at 390x844")})
			}
			for _, p := range w.Problems {
				v.Works = append(v.Works, reportRow{"Problem", p})
			}
		}
	}
	if p := r.Product; p != nil {
		switch {
		case p.Kind == ProductPage:
			v.Open, v.OpenText = template.URL(relHref(r, p.Path)), "Open "+p.Path
		case p.Kind == ProductServer && p.URL != "":
			v.Open, v.OpenText = template.URL(p.URL), "Open "+p.URL
			v.OpenNote = "Served by " + p.Command + ", which Kyro started; it answers while that job runs."
		case p.Kind == ProductServer:
			v.Open, v.OpenText = template.URL(relHref(r, ".")), "Open the folder"
			v.OpenNote = "Start it with " + p.Command + " in the folder."
		default:
			v.Open, v.OpenText = template.URL(relHref(r, ".")), "Open the folder"
			if v.Run == "" {
				v.Run = p.Command
			}
		}
	}
	took := tools.Took(time.Duration(r.AgentMS) * time.Millisecond)
	if r.CheckMS >= 1000 {
		took += " · the checks " + tools.Took(time.Duration(r.CheckMS)*time.Millisecond)
	}
	if j != nil && j.MS > 0 {
		took += " · " + JudgeTime(j, tools.Took(time.Duration(j.MS)*time.Millisecond))
	}
	tok := shortTokens(r.PromptTokens) + " read"
	if r.CachedTokens > 0 {
		tok += " (" + shortTokens(r.CachedTokens) + " from the cache)"
	}
	tok += " · " + shortTokens(r.CompletionTokens) + " written"
	v.Figures = []reportRow{
		{"Time", took},
		{"Model", v.Model + " · Auto"},
		{"Calls", countWords(r.ModelCalls, "model call", "model calls") + " · " + countWords(r.ToolCalls, "tool call", "tool calls")},
		{"Tokens", tok},
		{"Questions", noneOr(r.Questions, "answered with a default", "answered with a default")},
		{"Refused", noneOr(r.Refused, "action that needed approval", "actions that needed approval")},
		{"Tool errors", noneOr(r.ToolErrors, "", "")},
		{"Files", filesLine(r)},
		{"Checks", checksLine(r)},
	}
	if j != nil && j.Calls > 0 {
		v.Figures = append(v.Figures, reportRow{"The judge", countWords(j.Calls, "model call", "model calls") + " · " + countWords(j.Tools, "tool call", "tool calls") + " · " + shortTokens(j.Tokens) + " tokens"})
	}
	for i := len(r.Earlier) - 1; i >= 0 && len(v.Earlier) < 10; i-- {
		e := r.Earlier[i]
		kyro, you := "", ""
		if e.Score != nil {
			kyro = strconv.Itoa(e.Score.Total)
		}
		if e.Rating != nil {
			you = fmt.Sprintf("%d/10", e.Rating.Score)
		}
		row := reportEarlier{When: e.Started.Format("2 Jan 15:04"), Outcome: e.Outcome, Kyro: kyro, You: you,
			Time: tools.Took(time.Duration(e.AgentMS) * time.Millisecond), Tokens: shortTokens(e.Tokens())}
		line := []string{row.Outcome}
		if both := BothScores(e); both != "" {
			line = append(line, both)
		}
		row.Line = strings.Join(append(line, row.Time, row.Tokens+" tokens"), " · ")
		v.Earlier = append(v.Earlier, row)
	}
	if p := r.Previous; p != nil {
		v.LastRun = "Against the last run: " + againstLast(r, p) + "."
	}
	v.FirstRun = "None: " + FirstRunWords(r) + "."
	return v
}

// notJudgedWhy says why a run that has no judgement was not judged.
func notJudgedWhy(r *PromptResult) string {
	switch {
	case r.StoppedByYou():
		return "you stopped the run"
	case r.Outcome == Failed && r.AgentMS == 0:
		return "the run failed before the work started"
	}
	return "the run did not get that far"
}

// againstLast sets a run against the one before: "30s faster and 12k
// fewer tokens; Kyro 74 then, 82 now".
func againstLast(r, p *PromptResult) string {
	var parts []string
	d := time.Duration(r.AgentMS-p.AgentMS) * time.Millisecond
	switch {
	case d.Abs() < time.Second:
		parts = append(parts, "the same time")
	case d < 0:
		parts = append(parts, tools.Took(-d)+" faster")
	default:
		parts = append(parts, tools.Took(d)+" slower")
	}
	switch t := r.Tokens() - p.Tokens(); {
	case t == 0:
		parts = append(parts, "the same tokens")
	case t < 0:
		parts = append(parts, shortTokens(-t)+" fewer tokens")
	default:
		parts = append(parts, shortTokens(t)+" more tokens")
	}
	s := strings.Join(parts, " and ")
	if then := BothScores(p); then != "" {
		s += "; then " + then
	}
	return s
}

func relHref(r *PromptResult, rel string) string {
	base := filepath.Dir(r.Report)
	if base == "." || base == "" {
		base = r.Dir
	}
	p, err := filepath.Rel(base, filepath.Join(r.Dir, filepath.FromSlash(rel)))
	if err != nil {
		return rel
	}
	p = filepath.ToSlash(p)
	if p == "." {
		return "./"
	}
	return p
}

func yesNo(ok bool, yes, no string) string {
	if ok {
		return "✓ " + yes
	}
	return "✗ " + no
}

func capital(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func countWords(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

func noneOr(n int, one, many string) string {
	if n == 0 {
		return "none"
	}
	w := many
	if n == 1 {
		w = one
	}
	return strings.TrimSpace(fmt.Sprintf("%d %s", n, w))
}

// scaledWords says how far a run's efficiency was scaled, and against the
// fastest time and the fewest tokens of the earlier runs, which may be two
// different runs.
func scaledWords(r *PromptResult) string {
	pct := int(math.Floor(ScaleFactor(r, r.Earlier) * 100))
	ms, tokens := bestEarlier(r.Earlier)
	best := tools.Took(time.Duration(ms) * time.Millisecond)
	if tokens > 0 && r.Tokens() > 0 {
		return fmt.Sprintf("Scaled to %d%% against the fastest earlier time, %s, and the fewest earlier tokens, %s.", pct, best, shortTokens(tokens))
	}
	return fmt.Sprintf("Scaled to %d%% against the fastest earlier time, %s.", pct, best)
}

// shortTokens is a count of tokens short: 950, 4.2k, 120k, 1.3M.
func shortTokens(n int) string {
	switch {
	case n >= 999_500:
		return strconv.FormatFloat(float64(n)/1e6, 'f', 1, 64) + "M"
	case n >= 9_950:
		return strconv.Itoa((n+500)/1000) + "k"
	case n >= 1000:
		return strconv.FormatFloat(float64(n)/1000, 'f', 1, 64) + "k"
	}
	return strconv.Itoa(n)
}

func filesLine(r *PromptResult) string {
	verb := "made"
	if r.FromProject {
		verb = "made or changed"
	}
	if r.FileCount == 0 {
		return "none " + verb
	}
	names := r.Files
	if len(names) > 6 {
		names = names[:6]
	}
	s := fmt.Sprintf("%d %s: %s", r.FileCount, verb, strings.Join(names, ", "))
	if r.FileCount > len(names) {
		s += fmt.Sprintf(" and %d more", r.FileCount-len(names))
	}
	return s
}

func checksLine(r *PromptResult) string {
	switch {
	case len(r.Checks) > 0:
	case r.ChecksStopped:
		return "stopped while they ran"
	case r.ChecksRun:
		return "none found: no tests or build Kyro can run in the folder"
	default:
		return "not run"
	}
	var parts []string
	for _, c := range r.Checks {
		mark := "✓ "
		if !c.OK {
			mark = "✗ "
		}
		parts = append(parts, mark+c.Command)
	}
	return strings.Join(parts, " · ")
}

var reportPage = template.Must(template.New("report").Funcs(template.FuncMap{
	"pill": func(res string) string {
		switch res {
		case Met:
			return "Met"
		case Partial:
			return "In part"
		}
		return "Missing"
	},
	"phone": func(s Shot) bool { return s.Width < 600 },
}).Parse(reportHTML))

const reportHTML = `<!doctype html>
<html lang="en-GB">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="color-scheme" content="light dark">
<title>{{.Title}}</title>
<style>
:root {
  --bg: #F5F8FE; --card: #FFFFFF; --text: #0B1530; --dim: #5B6B8C; --faint: #8A97B0;
  --line: #C9D3E6; --track: #D5DCEA; --accent: #1E56F0; --accent-soft: #E3EBFF;
  --ok: #0F7B55; --ok-soft: #E7F6EF; --bad: #B42318; --bad-soft: #FDF1F0; --warn: #A15C00; --warn-soft: #FFF1DB;
  --code: #EEF3FF;
}
@media (prefers-color-scheme: dark) {
  :root {
    --bg: #0B1020; --card: #0C1630; --text: #E3E8F2; --dim: #8B9AB8; --faint: #5D6B8A;
    --line: #2C3B5E; --track: #26324F; --accent: #7FA5FF; --accent-soft: #13265A;
    --ok: #34C77B; --ok-soft: #0E2E22; --bad: #FF6B5E; --bad-soft: #3A1418; --warn: #F5B547; --warn-soft: #3A2A0E;
    --code: #16223F;
  }
}
* { box-sizing: border-box; }
html { -webkit-text-size-adjust: 100%; }
body { margin: 0; background: var(--bg); color: var(--text); font: 16px/1.55 system-ui, -apple-system, "Segoe UI", Roboto, Ubuntu, sans-serif; }
main { max-width: 1040px; margin: 0 auto; padding: 28px 16px 48px; }
a { color: var(--accent); }
code, .mono { font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; font-size: .92em; }
code { background: var(--code); padding: .1em .35em; border-radius: 5px; overflow-wrap: anywhere; }
.brand { display: flex; align-items: center; gap: 10px; color: var(--accent); font-weight: 700; letter-spacing: .14em; font-size: 13px; }
.brand svg { flex: none; }
header h1 { font-size: clamp(28px, 6vw, 40px); line-height: 1.15; margin: 10px 0 6px; letter-spacing: -.01em; }
.meta { color: var(--dim); font-size: 15px; display: flex; flex-wrap: wrap; gap: 4px 14px; }
.outcome { display: inline-flex; align-items: center; gap: 6px; font-weight: 600; font-size: 14px; padding: 3px 10px; border-radius: 999px; }
.outcome.finished { color: var(--ok); background: var(--ok-soft); }
.outcome.stopped { color: var(--warn); background: var(--warn-soft); }
.outcome.failed { color: var(--bad); background: var(--bad-soft); }
.reason { margin: 8px 0 0; color: var(--dim); font-size: 15px; max-width: 46em; overflow-wrap: anywhere; }
section { margin-top: 22px; }
.card { background: var(--card); border: 1px solid var(--line); border-radius: 14px; padding: 20px; }
h2 { font-size: 13px; letter-spacing: .12em; text-transform: uppercase; color: var(--dim); margin: 0 0 12px; font-weight: 650; }
.score { display: grid; gap: 22px; grid-template-columns: 1fr; align-items: center; }
@media (min-width: 760px) { .score { grid-template-columns: 220px 1fr; } }
.total { display: flex; align-items: baseline; gap: 8px; }
.total b { font-size: 76px; line-height: 1; font-weight: 750; color: var(--accent); letter-spacing: -.03em; }
.total span { color: var(--dim); font-size: 18px; }
.rating { margin-top: 10px; font-size: 15px; color: var(--dim); }
.rating strong { color: var(--text); }
.rating code { white-space: nowrap; }
.parts { display: grid; gap: 14px; }
.part .head { display: flex; justify-content: space-between; gap: 12px; font-weight: 600; }
.part .head span { color: var(--dim); font-weight: 500; font-variant-numeric: tabular-nums; }
.bar { height: 8px; border-radius: 99px; background: var(--track); margin: 6px 0 4px; overflow: hidden; }
.bar i { display: block; height: 100%; border-radius: 99px; background: var(--accent); }
.part p { margin: 0; color: var(--dim); font-size: 14.5px; }
.notjudged { color: var(--dim); margin: 0; }
.try { display: flex; flex-wrap: wrap; align-items: center; gap: 10px 16px; }
.button { display: inline-flex; align-items: center; gap: 8px; background: var(--accent); color: #fff; text-decoration: none; font-weight: 600; padding: 10px 16px; border-radius: 10px; }
@media (prefers-color-scheme: dark) { .button { color: #0B1020; } }
.try p { margin: 0; color: var(--dim); font-size: 15px; }
blockquote { margin: 0; padding: 14px 16px; border-left: 3px solid var(--accent); background: var(--accent-soft); border-radius: 0 10px 10px 0; white-space: pre-wrap; }
.reply { white-space: pre-wrap; overflow-wrap: anywhere; max-height: 32em; overflow-y: auto; font-size: 15px; }
ol.checks { list-style: none; margin: 0; padding: 0; display: grid; gap: 0; }
ol.checks li { display: grid; grid-template-columns: 82px 1fr; gap: 4px 14px; padding: 12px 0; border-top: 1px solid var(--line); }
ol.checks li:first-child { border-top: 0; padding-top: 0; }
.pill { justify-self: start; font-size: 12.5px; font-weight: 650; padding: 2px 9px; border-radius: 999px; height: fit-content; }
.pill.met { color: var(--ok); background: var(--ok-soft); }
.pill.partial { color: var(--warn); background: var(--warn-soft); }
.pill.missing { color: var(--bad); background: var(--bad-soft); }
.req { font-weight: 600; }
.ev { grid-column: 2; color: var(--dim); font-size: 14.5px; overflow-wrap: anywhere; }
@media (max-width: 480px) { ol.checks li { grid-template-columns: 1fr; } .ev { grid-column: 1; } }
dl { margin: 0; display: grid; grid-template-columns: 1fr; gap: 0; }
dl div { display: grid; grid-template-columns: 130px 1fr; gap: 12px; padding: 9px 0; border-top: 1px solid var(--line); }
dl div:first-child { border-top: 0; padding-top: 0; }
dt { color: var(--dim); }
dd { margin: 0; overflow-wrap: anywhere; }
@media (max-width: 480px) { dl div { grid-template-columns: 1fr; gap: 2px; } }
.shots { display: grid; gap: 18px; grid-template-columns: 1fr; align-items: start; }
@media (min-width: 760px) { .shots { grid-template-columns: 3fr 1fr; } }
figure { margin: 0; }
figure img { display: block; width: 100%; height: auto; border-radius: 10px; border: 1px solid var(--line); background: #fff; }
figure.phone img { max-width: 260px; margin: 0 auto; }
figcaption { color: var(--dim); font-size: 14px; margin-top: 8px; text-align: center; }
.table { overflow-x: auto; }
table { width: 100%; border-collapse: collapse; font-size: 15px; font-variant-numeric: tabular-nums; }
th, td { text-align: left; padding: 8px 10px 8px 0; border-top: 1px solid var(--line); white-space: nowrap; }
th { color: var(--dim); font-weight: 600; border-top: 0; font-size: 13.5px; }
.last { margin: 0 0 12px; color: var(--dim); font-size: 15px; }
ul.runs { display: none; list-style: none; margin: 0; padding: 0; }
ul.runs li { padding: 9px 0; border-top: 1px solid var(--line); }
ul.runs li:first-child { border-top: 0; padding-top: 0; }
ul.runs b { display: block; font-weight: 600; }
ul.runs span { color: var(--dim); font-size: 15px; }
@media (max-width: 560px) { .table { display: none; } ul.runs { display: block; } }
footer { margin-top: 28px; color: var(--faint); font-size: 13.5px; overflow-wrap: anywhere; }
</style>
</head>
<body>
<main>
<header>
  <div class="brand"><svg width="22" height="22" viewBox="0 0 24 24" aria-hidden="true"><rect x="2" y="2" width="20" height="20" rx="6" fill="currentColor"/><path d="M8 7v10M8 12l6-5M10.5 10.2 16 17" stroke="#fff" stroke-width="2.2" fill="none" stroke-linecap="round" stroke-linejoin="round"/></svg>KYRO BENCH</div>
  <h1>{{.Name}}</h1>
  <div class="meta">{{if .Category}}<span>{{.Category}}</span>{{end}}<span>{{.When}}</span><span>{{.Model}}</span><span class="outcome {{.OutcomeKind}}">{{.Outcome}}</span></div>
  {{if .Reason}}<p class="reason">{{.Reason}}</p>{{end}}
</header>

<section class="card" aria-labelledby="score">
  <h2 id="score">Score</h2>
  {{if .Judged}}
  <div class="score">
    <div>
      <div class="total"><b>{{.Total}}</b><span>of 100</span></div>
      <div class="rating">{{if .Rating}}You: <strong>{{.Rating.Score}}/10</strong>{{if .Rating.Note}} · {{.Rating.Note}}{{end}}{{else}}Your own score: <code>/bench rate 1-10</code> in Kyro{{end}}</div>
    </div>
    <div class="parts">
      {{range .Parts}}<div class="part">
        <div class="head">{{.Name}}<span>{{.Points}} of {{.Most}}</span></div>
        <div class="bar" role="img" aria-label="{{.Points}} of {{.Most}}"><i style="width: {{.Percent}}%"></i></div>
        <p>{{.Text}}</p>
      </div>{{end}}
    </div>
  </div>
  {{else}}
  <p class="notjudged">{{.NotJudged}}</p>
  {{if .Rating}}<div class="rating">You: <strong>{{.Rating.Score}}/10</strong>{{if .Rating.Note}} · {{.Rating.Note}}{{end}}</div>{{end}}
  {{end}}
</section>

{{if .OpenText}}<section class="card" aria-labelledby="try">
  <h2 id="try">Try it</h2>
  <div class="try">
    <a class="button" href="{{.Open}}">{{.OpenText}}</a>
    {{if .OpenNote}}<p>{{.OpenNote}}</p>{{end}}
    {{if .Run}}<p>Run it with <code>{{.Run}}</code></p>{{end}}
  </div>
</section>{{end}}

<section class="card" aria-labelledby="prompt">
  <h2 id="prompt">The prompt</h2>
  <blockquote>{{.Prompt}}</blockquote>
</section>

{{if .Checklist}}<section class="card" aria-labelledby="checklist">
  <h2 id="checklist">What it asks for</h2>
  <ol class="checks">
    {{range .Checklist}}<li><span class="pill {{.Result}}">{{pill .Result}}</span><span class="req">{{.Text}}</span>{{if .Evidence}}<span class="ev">{{.Evidence}}</span>{{end}}</li>
    {{end}}
  </ol>
</section>{{end}}

{{if .Works}}<section class="card" aria-labelledby="works">
  <h2 id="works">Does it work</h2>
  <dl>{{range .Works}}<div><dt>{{.Label}}</dt><dd>{{.Value}}</dd></div>{{end}}</dl>
</section>{{end}}

{{if .Shots}}<section class="card" aria-labelledby="shots">
  <h2 id="shots">The page</h2>
  <div class="shots">
    {{range .Shots}}<figure{{if phone .}} class="phone"{{end}}><a href="{{.File}}"><img src="{{.File}}" width="{{.Width}}" height="{{.Height}}" alt="The page at {{.Width}}x{{.Height}}" loading="lazy"></a><figcaption>{{.Width}}x{{.Height}}{{if .ScriptErrors}} · {{.ScriptErrors}} script errors{{end}}</figcaption></figure>
    {{end}}
  </div>
</section>{{end}}

{{if .Reply}}<section class="card" aria-labelledby="reply">
  <h2 id="reply">Its last reply</h2>
  <div class="reply">{{.Reply}}</div>
</section>{{end}}

<section class="card" aria-labelledby="figures">
  <h2 id="figures">The run</h2>
  <dl>{{range .Figures}}<div><dt>{{.Label}}</dt><dd>{{.Value}}</dd></div>{{end}}</dl>
</section>

<section class="card" aria-labelledby="earlier">
  <h2 id="earlier">Earlier runs of this test</h2>
  {{if .Earlier}}
  {{if .LastRun}}<p class="last">{{.LastRun}}</p>{{end}}
  <div class="table"><table>
    <thead><tr><th>When</th><th>Outcome</th><th>Kyro</th><th>You</th><th>Time</th><th>Tokens</th></tr></thead>
    <tbody>{{range .Earlier}}<tr><td>{{.When}}</td><td>{{.Outcome}}</td><td>{{.Kyro}}</td><td>{{.You}}</td><td>{{.Time}}</td><td>{{.Tokens}}</td></tr>{{end}}</tbody>
  </table></div>
  <ul class="runs">{{range .Earlier}}<li><b>{{.When}}</b><span>{{.Line}}</span></li>{{end}}</ul>
  {{else}}<p class="last">{{.FirstRun}}</p>{{end}}
</section>

<footer>The run's folder: <span class="mono">{{.Folder}}</span></footer>
</main>
</body>
</html>
`

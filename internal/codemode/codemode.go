// Package codemode runs a short JavaScript script that calls tools and gives
// back one combined result, so many reads and searches take one step of the
// model instead of one each.
//
// Scripts run in goja, a JavaScript interpreter written in Go: it builds for
// every platform Kyro runs on without cgo, and local models write JavaScript
// more surely than any other scripting language (Starlark looks like Python
// but refuses f-strings, try and import, which they reach for at once). The
// interpreter has no file system, network, timers or modules: a script
// reaches the outside only through the tools it is given, and every call
// goes through the Call the caller passes.
package codemode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"runtime/metrics"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/dop251/goja"
)

// Call runs one tool for a script. The error's text is what the script sees
// when the call fails or is refused.
type Call func(ctx context.Context, tool string, args map[string]any) (string, error)

// Limits bound one script. A zero field takes its value from Defaults.
type Limits struct {
	Time   time.Duration // the whole script, its tool calls included
	Calls  int           // tool calls
	Output int           // characters of output, counted as runes; more stops the script
	Memory uint64        // growth of the live heap while it runs; more stops it
}

// Defaults are the limits of a script unless the caller sets others.
var Defaults = Limits{Time: 2 * time.Minute, Calls: 30, Output: 1_000_000, Memory: 256 << 20}

func (l Limits) filled() Limits {
	if l.Time <= 0 {
		l.Time = Defaults.Time
	}
	if l.Calls <= 0 {
		l.Calls = Defaults.Calls
	}
	if l.Output <= 0 {
		l.Output = Defaults.Output
	}
	if l.Memory == 0 {
		l.Memory = Defaults.Memory
	}
	return l
}

// Tools say what a script may call.
type Tools struct {
	// Allowed are callable as tools.<name>(args).
	Allowed []string
	// Refused are other tool names, each with why a script cannot call it,
	// so the script fails with that reason instead of "not a function".
	Refused map[string]string
	// Single names the argument a lone string fills, by tool:
	// tools.read_file("a.go") is tools.read_file({file_path: "a.go"}).
	Single map[string]string
}

// Result is how a script ended.
type Result struct {
	Output  string        // what it showed, in order, one item per line
	Calls   int           // tool calls it made
	Err     string        // why it failed; "" when it completed
	Line    int           // the script line it failed on (0: not known)
	Elapsed time.Duration // its wall time
}

// Failed reports whether the script ended on an error.
func (r Result) Failed() bool { return r.Err != "" }

// Message is the failure as one plain line: "line 3: TypeError: ...".
func (r Result) Message() string {
	if r.Line > 0 {
		return fmt.Sprintf("line %d: %s", r.Line, r.Err)
	}
	return r.Err
}

// scriptName is the file name the interpreter gives the script, found again
// in its stack traces for the line.
const scriptName = "script.js"

// halt stops a script from outside its code: try and catch cannot keep it
// going.
type halt struct{ why string }

func (h halt) String() string { return h.why }

// done ends a script that called exit(): it completed.
type done struct{}

func (done) String() string { return "exit" }

type script struct {
	vm    *goja.Runtime
	tools Tools
	call  Call
	lim   Limits
	ctx   context.Context

	mu    sync.Mutex
	out   []string
	size  int
	calls int
}

// Run runs code and returns what it showed. It never takes much longer than
// the time limit: a built-in that does not stop when asked is left to end
// on its own.
func Run(ctx context.Context, code string, t Tools, call Call, lim Limits) Result {
	start := time.Now()
	lim = lim.filled()
	ctx, cancel := context.WithTimeout(ctx, lim.Time)
	defer cancel()
	s := &script{vm: goja.New(), tools: t, call: call, lim: lim, ctx: ctx}
	s.vm.SetMaxCallStackSize(2000)
	if err := s.setup(); err != nil {
		return Result{Err: "the script could not start: " + err.Error()}
	}
	finished := make(chan Result, 1)
	go func() { finished <- s.run(code) }()

	base := liveHeap()
	tick := time.NewTicker(25 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case r := <-finished:
			r.Elapsed = time.Since(start)
			return r
		case <-ctx.Done():
			why := s.stopReason()
			s.vm.Interrupt(halt{why})
			select {
			case r := <-finished:
				r.Elapsed = time.Since(start)
				return r
			case <-time.After(2 * time.Second):
				out, calls := s.collected()
				return Result{Output: out, Calls: calls, Err: why, Elapsed: time.Since(start)}
			}
		case <-tick.C:
			if now := liveHeap(); base > 0 && now > base+lim.Memory {
				s.vm.Interrupt(halt{fmt.Sprintf("the script used more than %d MB of memory; count or filter in the script instead of keeping everything", lim.Memory>>20)})
			}
		}
	}
}

// liveHeap is the heap the last garbage collection kept, in bytes (0 when
// the runtime does not say).
func liveHeap() uint64 {
	sample := []metrics.Sample{{Name: "/gc/heap/live:bytes"}}
	metrics.Read(sample)
	if sample[0].Value.Kind() != metrics.KindUint64 {
		return 0
	}
	return sample[0].Value.Uint64()
}

// stopReason says why the script's context ended.
func (s *script) stopReason() string {
	if errors.Is(s.ctx.Err(), context.DeadlineExceeded) {
		return fmt.Sprintf("the script ran past its time limit of %s", durationText(s.lim.Time))
	}
	return "the script was stopped"
}

func (s *script) collected() (string, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Join(s.out, "\n"), s.calls
}

func (s *script) result(err string, line int) Result {
	out, calls := s.collected()
	return Result{Output: out, Calls: calls, Err: err, Line: line}
}

// setup gives the script its globals: tools, text, print, console and exit.
func (s *script) setup() error {
	if err := s.guard(); err != nil {
		return err
	}
	vm := s.vm
	obj := vm.NewObject()
	for _, name := range s.tools.Allowed {
		if err := obj.Set(name, s.toolFunc(name)); err != nil {
			return err
		}
	}
	for _, name := range s.tools.Allowed {
		// tools.readFile as well as tools.read_file: scripts write both.
		if c := camel(name); c != name && obj.Get(c) == nil {
			if err := obj.Set(c, s.toolFunc(name)); err != nil {
				return err
			}
		}
	}
	for name, why := range s.tools.Refused {
		if obj.Get(name) != nil {
			continue
		}
		msg := fmt.Sprintf("%s cannot be called from a script: %s", name, why)
		if err := obj.Set(name, func(goja.FunctionCall) goja.Value { panic(s.jsError(msg)) }); err != nil {
			return err
		}
	}
	if err := vm.Set("tools", obj); err != nil {
		return err
	}
	show := func(c goja.FunctionCall) goja.Value {
		parts := make([]string, 0, len(c.Arguments))
		for _, a := range c.Arguments {
			parts = append(parts, s.format(a))
		}
		s.add(strings.Join(parts, " "))
		return goja.Undefined()
	}
	console := vm.NewObject()
	for _, k := range []string{"log", "info", "warn", "error", "debug"} {
		if err := console.Set(k, show); err != nil {
			return err
		}
	}
	for name, v := range map[string]any{
		"console": console,
		"print":   show,
		"text": func(c goja.FunctionCall) goja.Value {
			s.add(s.format(c.Argument(0)))
			return goja.Undefined()
		},
		"exit": func(goja.FunctionCall) goja.Value {
			vm.Interrupt(done{})
			return goja.Undefined()
		},
	} {
		if err := vm.Set(name, v); err != nil {
			return err
		}
	}
	return nil
}

// add keeps one item of output; past the output limit it stops the script
// and reports true.
func (s *script) add(item string) bool {
	s.mu.Lock()
	s.size += utf8.RuneCountInString(item) + 1
	over := s.size > s.lim.Output
	if !over {
		s.out = append(s.out, item)
	}
	s.mu.Unlock()
	if over {
		s.vm.Interrupt(halt{s.outputLimit()})
	}
	return over
}

func (s *script) outputLimit() string {
	return fmt.Sprintf("the script's output passed %d characters; filter or count in the script and show less", s.lim.Output)
}

// format is a value as output shows it: a string as it is, anything else
// as JSON.
func (s *script) format(v goja.Value) string {
	if v == nil || goja.IsUndefined(v) {
		return "undefined"
	}
	if goja.IsNull(v) {
		return "null"
	}
	if str, ok := v.Export().(string); ok {
		return str
	}
	if _, ok := goja.AssertFunction(v); ok {
		return v.String()
	}
	if stringify, ok := goja.AssertFunction(s.vm.Get("JSON").ToObject(s.vm).Get("stringify")); ok {
		out, err := stringify(goja.Undefined(), v)
		if err == nil && !goja.IsUndefined(out) {
			return out.String()
		}
		// A value too big to show is the script's error, not a line of
		// "[object Object]".
		var ex *goja.Exception
		if errors.As(err, &ex) && isRangeError(ex.Value()) {
			panic(ex.Value())
		}
	}
	return v.String()
}

func isRangeError(v goja.Value) bool {
	o, ok := v.(*goja.Object)
	if !ok {
		return false
	}
	n := o.Get("name")
	return n != nil && n.String() == "RangeError"
}

func (s *script) jsError(msg string) *goja.Object {
	o, err := s.vm.New(s.vm.Get("Error"), s.vm.ToValue(msg))
	if err != nil {
		return s.vm.NewTypeError(msg)
	}
	return o
}

// toolFunc is tools.<name>: it runs the call and returns the tool's text,
// or throws an Error with the tool's own message.
func (s *script) toolFunc(name string) func(goja.FunctionCall) goja.Value {
	return func(c goja.FunctionCall) goja.Value {
		args, err := s.args(name, c.Argument(0))
		if err != nil {
			panic(s.jsError(err.Error()))
		}
		// The limit is checked before the call is counted, so the result
		// gives the calls that ran.
		s.mu.Lock()
		over := s.calls >= s.lim.Calls
		if !over {
			s.calls++
		}
		s.mu.Unlock()
		if over {
			s.vm.Interrupt(halt{fmt.Sprintf("the script made more than %d tool calls, the most one script may make", s.lim.Calls)})
			return goja.Undefined()
		}
		if s.ctx.Err() != nil {
			s.vm.Interrupt(halt{s.stopReason()})
			return goja.Undefined()
		}
		out, err := s.call(s.ctx, name, args)
		if s.ctx.Err() != nil {
			// The time ran out or the user stopped it while the tool ran:
			// that ends the script, not only this call.
			s.vm.Interrupt(halt{s.stopReason()})
			return goja.Undefined()
		}
		if err != nil {
			panic(s.jsError(name + ": " + err.Error()))
		}
		return s.vm.ToValue(out)
	}
}

// args turns a call's argument into the JSON object the tool takes, as the
// model would send it: numbers come as float64, as from JSON.
func (s *script) args(name string, v goja.Value) (map[string]any, error) {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return map[string]any{}, nil
	}
	if str, ok := v.Export().(string); ok {
		if k := s.tools.Single[name]; k != "" {
			return map[string]any{k: str}, nil
		}
	}
	obj, ok := v.(*goja.Object)
	if !ok || obj.ClassName() == "Array" || obj.ClassName() == "Function" {
		return nil, fmt.Errorf("%s takes one object of arguments, such as {%s}", name, example(s.tools.Single[name]))
	}
	b, err := json.Marshal(obj.Export())
	if err != nil {
		return nil, fmt.Errorf("%s: the arguments cannot be sent as JSON: %v", name, err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil || m == nil {
		return nil, fmt.Errorf("%s takes one object of arguments, such as {%s}", name, example(s.tools.Single[name]))
	}
	return m, nil
}

func example(key string) string {
	if key == "" {
		return `file_path: "main.go"`
	}
	return key + `: "..."`
}

// run compiles and runs the script. A script that is a plain program runs
// as one, and when it showed nothing its last expression is its result, as
// in a console; one with a top-level return or await runs as the body of an
// async function, and what it returns is its result.
func (s *script) run(code string) (r Result) {
	defer func() {
		if p := recover(); p != nil {
			if v, ok := p.(goja.Value); ok {
				r = s.result(s.reasonText(v), 0)
				return
			}
			r = s.result(fmt.Sprintf("the interpreter stopped: %v", p), 0)
		}
	}()
	code = stripFence(code)
	if strings.TrimSpace(code) == "" {
		return s.result("the script is empty: send JavaScript in code", 0)
	}
	if line := bigIntAt(code); line > 0 {
		return s.result("BigInt is not available in scripts: use ordinary numbers", line)
	}
	prg, err := goja.Compile(scriptName, code, false)
	plain := err == nil
	if err != nil {
		var werr error
		// The wrapper shares the first line, so line numbers stay the
		// script's own.
		prg, werr = goja.Compile(scriptName, "(async function () {"+code+"\n})()", false)
		if werr != nil {
			return s.result(compileMessage(werr), compileLine(werr))
		}
	}
	v, err := s.vm.RunProgram(prg)
	if err != nil {
		return s.thrown(err)
	}
	if p, ok := v.Export().(*goja.Promise); ok {
		switch p.State() {
		case goja.PromiseStateFulfilled:
			v = p.Result()
		case goja.PromiseStateRejected:
			reason := p.Result()
			return s.result(s.reasonText(reason), lineIn(s.stackOf(reason)))
		default:
			return s.result("the script waited on a promise that never settles; tool calls return at once, so nothing else can settle it", 0)
		}
	}
	if plain {
		// A loop's last push or a call's count is no answer: the value
		// counts only when the script showed nothing itself.
		if out, _ := s.collected(); out != "" {
			v = nil
		}
	}
	if v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) && s.add(s.format(v)) {
		return s.result(s.outputLimit(), 0)
	}
	return s.result("", 0)
}

// thrown turns what stopped a running script into its result.
func (s *script) thrown(err error) Result {
	var ie *goja.InterruptedError
	if errors.As(err, &ie) {
		switch v := ie.Value().(type) {
		case done:
			return s.result("", 0)
		case halt:
			return s.result(v.why, frameLine(ie.Stack()))
		}
		return s.result(fmt.Sprint(ie.Value()), frameLine(ie.Stack()))
	}
	var so *goja.StackOverflowError
	if errors.As(err, &so) {
		return s.result("the script recursed too deeply", frameLine(so.Stack()))
	}
	var ex *goja.Exception
	if errors.As(err, &ex) {
		line := frameLine(ex.Stack())
		if line == 0 {
			line = lineIn(s.stackOf(ex.Value()))
		}
		return s.result(s.reasonText(ex.Value()), line)
	}
	return s.result(err.Error(), 0)
}

// reasonText is a thrown value as one line: "TypeError: x is not a function".
func (s *script) reasonText(v goja.Value) string {
	if v == nil || goja.IsUndefined(v) {
		return "the script threw undefined"
	}
	if o, ok := v.(*goja.Object); ok {
		if msg := o.Get("message"); msg != nil && !goja.IsUndefined(msg) {
			name := "Error"
			if n := o.Get("name"); n != nil && !goja.IsUndefined(n) {
				name = n.String()
			}
			return firstLine(name + ": " + msg.String())
		}
	}
	return firstLine("the script threw " + s.format(v))
}

func (s *script) stackOf(v goja.Value) string {
	if o, ok := v.(*goja.Object); ok {
		if st := o.Get("stack"); st != nil && !goja.IsUndefined(st) {
			return st.String()
		}
	}
	return ""
}

var reScriptLine = regexp.MustCompile(regexp.QuoteMeta(scriptName) + `:(\d+):\d+`)

// lineIn is the first script line a stack trace names (0: none).
func lineIn(stack string) int {
	if m := reScriptLine.FindStringSubmatch(stack); m != nil {
		n, _ := strconv.Atoi(m[1])
		return n
	}
	return 0
}

// frameLine is the line of the innermost frame in the script itself.
func frameLine(frames []goja.StackFrame) int {
	for _, f := range frames {
		if f.SrcName() == scriptName {
			if p := f.Position(); p.Line > 0 {
				return p.Line
			}
		}
	}
	return 0
}

func compileMessage(err error) string {
	var se *goja.CompilerSyntaxError
	if errors.As(err, &se) {
		return "SyntaxError: " + firstLine(se.Message)
	}
	var re *goja.CompilerReferenceError
	if errors.As(err, &re) {
		return "ReferenceError: " + firstLine(re.Message)
	}
	return firstLine(err.Error())
}

func compileLine(err error) int {
	var se *goja.CompilerSyntaxError
	if errors.As(err, &se) && se.File != nil {
		return se.File.Position(se.Offset).Line
	}
	return lineIn(err.Error())
}

// stripFence takes off a Markdown code fence around the script, keeping its
// line numbers: the opening fence becomes an empty line.
func stripFence(code string) string {
	lines := strings.Split(code, "\n")
	if len(lines) == 0 || !strings.HasPrefix(strings.TrimSpace(lines[0]), "```") {
		return code
	}
	lines[0] = ""
	for i := len(lines) - 1; i > 0; i-- {
		t := strings.TrimSpace(lines[i])
		if t == "" {
			continue
		}
		if t == "```" {
			lines = lines[:i]
		}
		break
	}
	return strings.Join(lines, "\n")
}

// camel is a snake_case name in camelCase: read_file is readFile.
func camel(name string) string {
	parts := strings.Split(name, "_")
	for i := 1; i < len(parts); i++ {
		if p := parts[i]; p != "" {
			parts[i] = strings.ToUpper(p[:1]) + p[1:]
		}
	}
	return strings.Join(parts, "")
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	return s
}

func durationText(d time.Duration) string {
	switch {
	case d >= time.Minute && d%time.Minute == 0:
		n := int(d / time.Minute)
		if n == 1 {
			return "1 minute"
		}
		return fmt.Sprintf("%d minutes", n)
	case d >= time.Second:
		return strconv.FormatFloat(d.Seconds(), 'f', -1, 64) + " s"
	}
	return d.String()
}

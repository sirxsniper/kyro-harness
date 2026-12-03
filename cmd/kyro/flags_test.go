package main

import (
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/config"
)

func TestParseFlags(t *testing.T) {
	f, err := parseFlags([]string{"-C", "/work/proj", "sessions"})
	if err != nil || f.command == nil || f.prompt != "" || f.dir != "/work/proj" {
		t.Fatalf("a command after the flags must run as that command in the folder, not as a task: %+v %v", f, err)
	}
	f, err = parseFlags([]string{"--mode", "auto", "uninstall", "--all", "-y"})
	if err != nil || f.command == nil || f.prompt != "" {
		t.Fatalf("uninstall after a flag: %+v %v", f, err)
	}
	f, err = parseFlags([]string{"-C", "x", "fix", "the", "tests"})
	if err != nil || f.command != nil || f.prompt != "" || f.first != "fix the tests" {
		t.Fatalf("plain words open the screen with them as the first message: %+v %v", f, err)
	}
	f, err = parseFlags([]string{"-p", "sessions", "--output", "json"})
	if err != nil || f.command != nil || f.prompt != "sessions" || f.output != "json" {
		t.Fatalf("-p is always a task: %+v %v", f, err)
	}
	if _, err := parseFlags([]string{"--outptu", "json", "-p", "x"}); err == nil {
		t.Fatal("an unknown flag must be an error, so scripts see a non-zero exit")
	}
	if f, err := parseFlags([]string{"-C", "x", "-h"}); err != nil || f.command == nil {
		t.Fatalf("-h after a flag shows the help: %v", err)
	}
	// Without quotes, every word after -p is the task.
	f, err = parseFlags([]string{"--mode", "auto", "-p", "fix", "the", "bug"})
	if err != nil || f.prompt != "fix the bug" || f.mode != "auto" {
		t.Fatalf("-p without quotes: %+v %v", f, err)
	}
	// An option after such words is refused, not taken as part of the task.
	_, err = parseFlags([]string{"-p", "fix", "the", "bug", "--output", "json"})
	if err == nil || !strings.Contains(err.Error(), `kyro -p "fix the bug" --output json`) {
		t.Fatalf("an option after the words: %v", err)
	}
}

// A mistyped bench option ends with an error (a non-zero exit), not
// silently; -h shows the usage.
func TestBenchFlagErrors(t *testing.T) {
	for _, args := range [][]string{{"run", "--tsks", "a"}, {"list", "--bogus"}, {"report", "--nope"}, {"speed", "--runz", "3"}} {
		if err := runBench(args); err == nil || !strings.Contains(err.Error(), "kyro bench help") {
			t.Errorf("%q: %v", args, err)
		}
	}
	if err := runBench([]string{"list", "-h"}); err != nil {
		t.Fatalf("-h: %v", err)
	}
}

func TestKeyState(t *testing.T) {
	t.Setenv("KYRO_SWEEP_KEY", "")
	if got := keyState(config.Provider{KeyEnv: "KYRO_SWEEP_KEY"}); got != "no key: KYRO_SWEEP_KEY is not set" {
		t.Fatalf("a missing key must be named, got %q", got)
	}
	t.Setenv("KYRO_SWEEP_KEY", "sk-abcdefghijklmnop")
	if got := keyState(config.Provider{KeyEnv: "KYRO_SWEEP_KEY", BaseURL: "https://api.example.com/v1"}); !strings.HasPrefix(got, "key ") || strings.Contains(got, "abcdefghijklmnop") {
		t.Fatalf("a key is shown masked, got %q", got)
	}
	// A server saved to read its key from the environment at a plain http
	// address off the local network is not sent it, and /connect says why.
	if got := keyState(config.Provider{KeyEnv: "KYRO_SWEEP_KEY", BaseURL: "http://203.0.113.5:8443/v1"}); !strings.HasPrefix(got, "no key: $KYRO_SWEEP_KEY is not sent in plain text") || strings.Contains(got, "abcdefghijklmnop") {
		t.Fatalf("a key held back must say why, got %q", got)
	}
	if got := keyState(config.Provider{}); got != "no key needed" {
		t.Fatalf("got %q", got)
	}
}

// --effort is for the session only: a later save (a mode change, a model
// picked) must not make it the default.
func TestEffortFlagIsNotSaved(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	s, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	got, err := effortFor(s, "low")
	if err != nil || got != "low" || s.Effort != "xhigh" {
		t.Fatalf("effort %q (%v); settings now say %q", got, err, s.Effort)
	}
	s.Mode = "auto"
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	if again, _ := config.Load(); again.Effort != "xhigh" {
		t.Fatalf("the flag was saved: %q", again.Effort)
	}
	if got, _ := effortFor(s, ""); got != "xhigh" {
		t.Fatalf("without the flag: %q", got)
	}
	if _, err := effortFor(s, "huge"); err == nil {
		t.Fatal("an unknown level is refused")
	}
}

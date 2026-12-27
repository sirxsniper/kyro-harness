package coretest

import (
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/desktop/test/fakemodel"
)

// fake starts a fake model server for one test.
func fake(t *testing.T, sc *fakemodel.Script) *fakemodel.Server {
	t.Helper()
	s, err := fakemodel.Start(fakemodel.Options{Script: sc, KeepBodies: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// ready makes a trusted home on a fake server and starts a session in it.
func ready(t *testing.T, sc *fakemodel.Script, o HomeOptions, so StartOptions) (*Session, *fakemodel.Server, *Home) {
	t.Helper()
	srv := fake(t, sc)
	o.Servers = append([]Server{{Name: "fake", URL: srv.URL()}}, o.Servers...)
	if o.Model == "" {
		o.Model = sc.Models[0].ID
	}
	o.Trust = true
	h := NewHome(t, o)
	s := Start(t, h, so).Ready()
	return s, srv, h
}

func TestATurnStreamsAndFolds(t *testing.T) {
	sc := &fakemodel.Script{
		Models: []fakemodel.Model{{ID: "fake-model", Context: 131072, Reasoning: true}},
		Turns: []fakemodel.Turn{{Name: "hello", Match: fakemodel.Match{User: "^hello"}, TPS: 500, Chunk: 2, Reply: []fakemodel.Step{
			{Reasoning: "Thinking about the greeting."},
			{Text: "Hello from the fake model, streamed in many small pieces so the core has to fold them."},
		}}},
	}
	s, srv, _ := ready(t, sc, HomeOptions{}, StartOptions{})
	s.Idle()
	t.Logf("status: %v", s.Status())
	_, before, _ := s.Counts()
	ack := s.Message("hello there")
	if ack.Status != "accepted" || ack.What != "started" {
		t.Fatalf("send: %+v", ack)
	}
	reply := s.WaitItem("the reply", func(it Item) bool {
		return it.Kind == "assistant_message" && strings.Contains(it.Str("text"), "fold them.")
	})
	s.Idle()
	frames, events, appends := s.Counts()
	t.Logf("reply %q; %d frames, %d events (%d before), %d appends", reply.Str("text"), frames, events, before, appends)
	if appends > 40 {
		t.Fatalf("%d appends for a reply streamed in about 45 pieces: the core did not fold", appends)
	}
	if _, err := s.Find(Kind("reasoning")); err != nil {
		t.Fatal("no reasoning item")
	}
	if _, err := s.Find(Kind("turn_end")); err != nil {
		t.Fatal("no turn_end")
	}
	chats := srv.Chats()
	var main *fakemodel.Request
	for i := range chats {
		if chats[i].Turn == "hello" {
			main = &chats[i]
		}
	}
	if main == nil {
		t.Fatalf("the script's turn was not asked for: %+v", chats)
	}
	for _, c := range chats {
		t.Logf("request %d turn=%s last=%s tools=%d user=%.60q system=%.80q", c.N, c.Turn, c.LastRole, len(c.Tools), c.User, c.System)
	}
	if len(main.Tools) == 0 || !strings.Contains(main.System, "Kyro") || main.Model != "fake-model" {
		t.Fatalf("request: tools %v model %q system %.200q", main.Tools, main.Model, main.System)
	}
	if bye := s.Quit(); bye.Why != "ended" {
		t.Fatalf("bye %+v", bye)
	}
}

package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tui"
)

// The helpers' models are connected in the background, at start and after
// a vision model is chosen. A subagent model chosen while that runs, Same
// as main or another, is the one helpers use once both are done: the model
// connected for the earlier choice is never handed in under the new one's
// name. With nothing chosen meanwhile, the model connected goes in.
func TestAChoiceWhileTheHelpersConnectStands(t *testing.T) {
	tiny := &tui.ModelChoice{Provider: "llama", Info: provider.ModelInfo{ID: "tiny"}}
	for _, tc := range []struct {
		name         string
		choose       bool
		pick         *tui.ModelChoice
		ref, helpers string
	}{
		{"nothing chosen", false, nil, "llama/small", "llama · small · 4 at once"},
		{"same as main", true, nil, "", "same as main · 1 at a time"},
		{"another model", true, tiny, "llama/tiny", "llama · tiny · 4 at once"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("KYRO_HOME", t.TempDir())
			// The main model is on a console with one chat, and sees, so no
			// vision model is looked for; the helpers' server is a llama.cpp
			// server of four slots whose first model list waits until let go.
			console := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1/models" {
					http.NotFound(w, r)
					return
				}
				fmt.Fprint(w, `{"object":"list","data":[{"id":"big","object":"model","loaded":true,"context_length":262144,"input_modalities":["text","image"],"parallel":{"chats":1,"context_per_chat":262144}}]}`)
			}))
			defer console.Close()
			reached, release := make(chan struct{}), make(chan struct{})
			var letGo sync.Once
			free := func() { letGo.Do(func() { close(release) }) }
			var first atomic.Bool
			llama := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1/models":
					if first.CompareAndSwap(false, true) {
						close(reached)
						<-release
					}
					fmt.Fprint(w, `{"object":"list","data":[{"id":"small","object":"model","owned_by":"llamacpp","meta":{"n_ctx_train":131072}},{"id":"tiny","object":"model","owned_by":"llamacpp","meta":{"n_ctx_train":131072}}]}`)
				case "/props":
					fmt.Fprint(w, `{"default_generation_settings":{"n_ctx":65536},"n_parallel":4}`)
				default:
					http.NotFound(w, r)
				}
			}))
			defer llama.Close()
			defer free()
			s := &config.Settings{
				Providers: []config.Provider{
					{Name: "console", Kind: provider.KindOpenAI, BaseURL: console.URL + "/v1"},
					{Name: "llama", Kind: provider.KindOpenAI, BaseURL: llama.URL + "/v1"},
				},
				Model:         config.ModelRef{Provider: "console", Model: "big"},
				SubagentModel: config.ModelRef{Provider: "llama", Model: "small"},
			}
			main, err := connectModel(s, s.Model)
			if err != nil {
				t.Fatal(err)
			}
			subs := newSubChoice(s, "", main.Provider)
			a := agent.New(agent.Config{Root: t.TempDir(), Main: main, SubagentRef: subs.get().String(), MaxSubagents: config.SubagentsAuto}, tui.NewBridge())

			done := make(chan struct{})
			go func() { refreshHelpers(a, s, subs, main); close(done) }() // as the screen does at start
			select {
			case <-reached:
			case <-time.After(10 * time.Second):
				t.Fatal("the subagent model was not being connected")
			}
			if tc.choose {
				// As the screen makes a choice: connected, then handed in.
				sm, err := chooseSubagent(s, subs, tc.pick)
				a.SetSubagent(subs.get().String(), sm, err)
			}
			free()
			select {
			case <-done:
			case <-time.After(10 * time.Second):
				t.Fatal("the helpers' models were not connected")
			}
			if ref, line := a.SubagentRef(), a.HelpersLine(); ref != tc.ref || line != tc.helpers {
				t.Fatalf("helpers on %q, %q; want %q, %q", ref, line, tc.ref, tc.helpers)
			}
		})
	}
}

package tools

import (
	"context"
	"testing"
)

// offeredIdentity is a question about who to commit as with the last
// author's name and email, read from git log, as the first choice.
func offeredIdentity() map[string]any {
	return map[string]any{
		"question": "Git has no `user.name`/`user.email` configured (only the local repo setting is empty; history was written by \"Sam Taylor <sam@example.com>\"). What name and email should the search commit be authored as?",
		"header":   "Commit author",
		"options": []any{
			map[string]any{"label": "Sam Taylor <sam@example.com>", "description": "Set it locally for this repo only, matching what every existing commit in this repository uses."},
			map[string]any{"label": "Commit as Admin", "description": "Use the name Admin with an email you give me."},
		},
	}
}

const askNoOptions = "Ask what to commit as with no options: the user types their own name and email. Never offer one taken from the history or made up."

func TestAskRefusesAnOfferedIdentity(t *testing.T) {
	asked := 0
	env := &Env{Root: t.TempDir(), State: NewState(), Ask: func(ctx context.Context, q Question) (string, error) {
		asked++
		return "Dan Smith <dan@example.org>", nil
	}}
	r := (AskUser{}).Run(context.Background(), env, offeredIdentity())
	if !r.IsError || r.Content != askNoOptions || asked != 0 {
		t.Fatalf("the offer is refused before the user sees it: %+v (asked %d)", r, asked)
	}
}

func TestAskIdentityWithNoOptionsReachesTheUser(t *testing.T) {
	var got Question
	env := &Env{Root: t.TempDir(), State: NewState(), Ask: func(ctx context.Context, q Question) (string, error) {
		got = q
		return "Dan Smith <dan@example.org>", nil
	}}
	args := offeredIdentity()
	delete(args, "options")
	r := (AskUser{}).Run(context.Background(), env, args)
	if r.IsError || r.Content != "The user answered: Dan Smith <dan@example.org>" || got.Text != args["question"] || len(got.Options) != 0 {
		t.Fatalf("with no options the user types it: %+v, asked %+v", r, got)
	}
}

func TestAskKeepsOtherEmailChoices(t *testing.T) {
	asked := 0
	env := &Env{Root: t.TempDir(), State: NewState(), Ask: func(ctx context.Context, q Question) (string, error) {
		asked++
		return q.Options[0], nil
	}}
	r := (AskUser{}).Run(context.Background(), env, map[string]any{
		"question": "What address should the contact form send to?", "header": "Contact form",
		"options": []any{"hello@example.com", "sales@example.com"},
	})
	if r.IsError || asked != 1 || r.Content != "The user answered: hello@example.com" {
		t.Fatalf("a contact address is an ordinary choice: %+v (asked %d)", r, asked)
	}
}

func TestAskIdentityInBypassLeavesTheCommitUndone(t *testing.T) {
	const undone = "Leave the commit undone: git has no name and email set here, and Kyro never picks one. Tell the user to set them (git config user.name and user.email) and commit again."
	never := func(ctx context.Context, q Question) (string, error) {
		t.Errorf("asked in Bypass: %q", q.Text)
		return "", nil
	}
	for name, env := range map[string]*Env{
		"bypass":            {Root: t.TempDir(), State: NewState(), AutoApprove: true},
		"bypass with offer": {Root: t.TempDir(), State: NewState(), AutoApprove: true, Ask: never, Offer: func(Question) { t.Error("offered in Bypass") }},
		"headless":          {Root: t.TempDir(), State: NewState()},
	} {
		if r := (AskUser{}).Run(context.Background(), env, offeredIdentity()); !r.IsError || r.Content != undone {
			t.Errorf("%s: %+v", name, r)
		}
	}
}

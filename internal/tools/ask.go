package tools

import (
	"context"
	"regexp"
	"strings"
)

type AskUser struct{}

func (AskUser) Name() string { return "ask_user" }

func (AskUser) Description() string {
	return "Ask the user one question, complete on its own, with 2 to 4 options or none for a typed answer; they can always type their own. First check the request, plan and code: once a plan is approved, decide from it and ask only when the work cannot go on without the user."
}

func (AskUser) Schema() map[string]any {
	return schema([]string{"question"}, map[string]any{
		"question": map[string]any{"type": "string"},
		"header":   prop("string", "1 to 3 words, such as Scope."),
		"options": map[string]any{"type": "array", "items": schema([]string{"label"}, map[string]any{
			"label":       prop("string", "A few words."),
			"description": prop("string", "One short sentence."),
			"recommended": prop("boolean", "At most one."),
		})},
		"other": prop("string", "Label of the last choice, for a typed answer (default Something else)."),
	})
}

// freeText are choices that mean "let me say it myself".
var freeText = map[string]bool{"other": true, "something else": true, "other (specify)": true, "none of these": true, "custom": true}

// A question about who to commit as that offers an address among its
// choices: about git or a commit, about the author or the identity, with an
// email address in a choice. All three must hold.
var (
	reAskGit      = regexp.MustCompile(`(?i)\b(git|commit)`)
	reAskIdentity = regexp.MustCompile(`(?i)(author|identity|user\.name|user\.email|commit as|name and e-?mail)`)
	reAskEmail    = regexp.MustCompile(`[^\s@<>;&]+@[^\s@<>;&]+\.[A-Za-z]{2,}`)
)

// offersIdentity reports whether a question about who to commit as offers a
// name and email as a choice, in a label or its description: one the model
// picked, from the history or made up, which would commit as someone else.
func offersIdentity(args map[string]any) bool {
	t := str(args, "question") + "\n" + str(args, "header")
	if !reAskGit.MatchString(t) || !reAskIdentity.MatchString(t) {
		return false
	}
	raw, _ := args["options"].([]any)
	for _, o := range raw {
		switch v := o.(type) {
		case string:
			if reAskEmail.MatchString(v) {
				return true
			}
		case map[string]any:
			if reAskEmail.MatchString(str(v, "label")) || reAskEmail.MatchString(str(v, "description")) {
				return true
			}
		}
	}
	return false
}

// readQuestion builds the question the user sees. The box always ends with
// a choice to answer in words: an option that is the same thing becomes
// that last row, not a second one, so Options holds only real choices.
func readQuestion(args map[string]any) Question {
	q := Question{Text: str(args, "question"), Header: strings.TrimSpace(str(args, "header")), Recommended: -1, Other: strings.TrimSpace(str(args, "other"))}
	if q.Other != "" {
		q.OtherDetail = "type your own answer"
	}
	raw, _ := args["options"].([]any)
	for _, o := range raw {
		label, detail, rec := "", "", false
		switch v := o.(type) {
		case string:
			label = v
		case map[string]any:
			label, detail = str(v, "label"), str(v, "description")
			rec, _ = v["recommended"].(bool)
		}
		if label = strings.TrimSpace(label); label == "" || len(q.Options) == 6 {
			continue
		}
		if strings.EqualFold(label, q.Other) || q.Other == "" && freeText[strings.ToLower(label)] {
			q.Other = label
			if d := strings.TrimSpace(detail); d != "" {
				q.OtherDetail = d
			} else if q.OtherDetail == "" {
				q.OtherDetail = "type your own answer"
			}
			continue
		}
		if rec && q.Recommended < 0 {
			q.Recommended = len(q.Options)
		}
		q.Options = append(q.Options, label)
		q.Details = append(q.Details, strings.TrimSpace(detail))
	}
	return q
}

func (AskUser) Run(ctx context.Context, env *Env, args map[string]any) Result {
	// Who to commit as is the user's to type. When no one can answer now
	// (Bypass, headless), the commit is left undone rather than made as
	// whoever the model would pick.
	if offersIdentity(args) {
		if env.AutoApprove || env.Ask == nil {
			return errResult("Leave the commit undone: git has no name and email set here, and Kyro never picks one. Tell the user to set them (git config user.name and user.email) and commit again.")
		}
		return errResult("Ask what to commit as with no options: the user types their own name and email. Never offer one taken from the history or made up.")
	}
	offer := env.AutoApprove && env.Offer != nil
	if env.AutoApprove && !offer { // Bypass: the user wants no questions
		return Result{Content: "The user is in Bypass mode and wants no questions. Choose the sensible option yourself, carry on, and say what you chose in your reply.", Display: "no questions in Bypass; deciding"}
	}
	if env.Ask == nil {
		return errResult("no one can answer in headless mode; pick the sensible default and say what you assumed. Anything that deletes, overwrites or cannot be undone is not a default: leave it undone, and say in your reply that it needs the user's approval, in words such as \"Deleting data/x needs your approval, so I left it as it is.\"")
	}
	q := readQuestion(args)
	if strings.TrimSpace(q.Text) == "" {
		return errResult("question is required")
	}
	if offer {
		if len(q.Options) == 0 {
			return Result{Content: "The user is in Bypass mode and wants no questions. Choose the sensible option yourself, carry on, and say what you chose in your reply.", Display: "no questions in Bypass; deciding"}
		}
		// Bypass: nothing waits. The choices show once the turn is over and
		// the pick comes as the user's next message.
		env.Offer(q)
		return Result{Content: "The user is in Bypass mode, so nothing waits for an answer: your question is shown with its choices after your reply, and what they pick comes as their next message. Only a decision only they can make belongs there; anything you can decide, decide yourself and carry on. If you are waiting for this answer, end your turn now with a short reply, without repeating the choices in it.", Display: "choices shown after the reply"}
	}
	ans, err := env.Ask(ctx, q)
	if err != nil {
		return errResult("no answer: %v", err)
	}
	return Result{Content: "The user answered: " + ans, Display: "→ " + ans}
}

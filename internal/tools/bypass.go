package tools

import (
	"regexp"
	"strings"
)

// In Bypass the user is not the one who decides: the main model makes, in
// their place, every decision Kyro would put to them (its own questions,
// approving a plan and what comes next, a goal's criteria, a change to a
// workflow's checks, stopping a workflow), and nothing waits for them.
// Each decision shows as a line, goes to the session log and is listed by
// /context, so the user can read them afterwards. Two things are still
// asked in Bypass: what the user's latest message asks to be asked (or
// shown first), and a change to Kyro's own settings files, which the
// permission checker asks about in every mode.
//
// A decision made in Bypass counts in Bypass only: a plan approved there
// is kept as approved by Kyro, and Ask or Auto asks the user again.

// askMeWords is the user asking, in their own words, to be asked or shown
// something before Kyro goes on: "ask me", "tell me if you have any
// questions", "show me the plan first", "just a plan, do not build". A
// "do not build" counts only as a whole instruction (not "do not build X"),
// and "let me review" only with before or first after it.
var askMeWords = regexp.MustCompile(`(?i)\bask me\b|\bif you have (any )?questions\b|\bshow me (the |your |a |that )?plan\b|\bshow me\b[^.!?;\n]*\b(before|first)\b[^.!?;\n]*\bplan\b|\bshow me\b[^.!?;\n]*\bplan\b[^.!?;\n]*\b(before|first)\b|\bplan first\b|\b(just|only) (a|the) plan\b|\b(do not|don['’]?t) (build|implement)( (it|anything))?( yet)?\s*($|[.!;,])|\bcheck with me\b|\bwait for (me|my)\b|\bmy approval\b|\blet me (decide|choose|approve|pick)\b|\blet me review\b[^.!?;\n]*\b(before|first)\b`)

// notAskMe is "ask me" negated: "don't ask me", "without asking me",
// "no need to ask me", "never ask me". It asks for no question.
var notAskMe = regexp.MustCompile(`(?i)\b(don['’]?t|do not|never|no need to|without|stop|not)\s+(asking|ask)\s+me\b[^.!?;\n]*`)

// notWaitForMe is waiting for the user, or their approval, negated in the
// same words: "without my approval", "you don't need my approval", "no need
// to wait for me", "don't wait for me".
var notWaitForMe = regexp.MustCompile(`(?i)\b(without|no need (to|for)|(don['’]?t|do not|never)( need( to)?)?)\s+((wait(ing)?|ask(ing)?|get(ting)?)( for)?\s+)?(my approval|me)\b`)

// AsksToBeAsked reports whether the user's message explicitly asks to be
// asked, or to see something first, before Kyro goes on.
func AsksToBeAsked(msg string) bool {
	return askMeWords.MatchString(notWaitForMe.ReplaceAllString(notAskMe.ReplaceAllString(msg, " "), " "))
}

// latestWords is the user's latest message ("" for none): in a turn Kyro
// starts itself, the one they wrote before it, not the turn's own words.
func latestWords(env *Env) string {
	if env.LastTyped != nil {
		return env.LastTyped()
	}
	if env.UserWords == nil {
		return ""
	}
	words := env.UserWords()
	if len(words) == 0 {
		return ""
	}
	return words[len(words)-1]
}

// inBypass reports whether the session is in Bypass with someone at the
// screen: a headless run keeps its own defaults.
func inBypass(env *Env) bool {
	return env.Bypass != nil && env.Ask != nil && env.Bypass()
}

// DecidesItself reports whether the model makes a decision in the user's
// place: in Bypass, unless the user's latest message asks to be asked.
func DecidesItself(env *Env) bool {
	return inBypass(env) && !AsksToBeAsked(latestWords(env))
}

// decided records a decision made in the user's place in Bypass.
func decided(env *Env, what, why string) {
	what, why = oneLine(what), oneLine(why)
	if why == "" {
		why = "the model's own judgement"
	}
	if env.Decided != nil {
		env.Decided(what, why)
	}
}

// bypassWhy is the reason the model gave for a decision, else fallback.
func bypassWhy(args map[string]any, key, fallback string) string {
	if w := strings.TrimSpace(str(args, key)); w != "" {
		return w
	}
	return fallback
}

// DecideYourself is what ask_user answers in Bypass: the model decides.
const DecideYourself = "Bypass: decide this yourself from the request, the plan and the code; state your decision and why."

package tools

import "testing"

// What a review writes of each picture: by its number, by the order of the
// screens, or the one review for every picture, as written.
func TestReviewOfEachPicture(t *testing.T) {
	two := "#3 /index.html 1280×800: seen: Header and the three cards; wrong: none; missing: none\n" +
		"#4 /index.html 390×844:\nseen: the cards stacked\nwrong: the menu covers the title\nmissing: none\n"
	if r := reviewOf(two, 3, "a", nil); r != (PicReview{"Header and the three cards", "none", "none"}) {
		t.Fatalf("#3: %+v", r)
	}
	if r := reviewOf(two, 4, "b", nil); r != (PicReview{"the cards stacked", "the menu covers the title", "none"}) {
		t.Fatalf("#4: %+v", r)
	}
	together := "#5 and #6: seen: the form, sent; wrong: none; missing: none"
	if r := reviewOf(together, 6, "x", nil); r.Seen != "the form, sent" {
		t.Fatalf("named together: %+v", r)
	}
	one := "Looks right.\nseen: the form and its thanks\nwrong: none\nmissing: the footer"
	if r := reviewOf(one, 9, "s", []string{"s"}); r != (PicReview{"the form and its thanks", "none", "the footer"}) {
		t.Fatalf("one review: %+v", r)
	}
	inTurn := "seen: wide page\nwrong: none\nmissing: none\n\nseen: narrow page\nwrong: cut button\nmissing: none"
	if r := reviewOf(inTurn, 8, "narrow", []string{"wide", "narrow"}); r.Seen != "narrow page" || r.Wrong != "cut button" {
		t.Fatalf("in turn: %+v", r)
	}
	mentioned := "#7: seen: same as #2 but dark\nwrong: none\nmissing: none"
	if r := reviewOf(mentioned, 7, "d", nil); r.Seen != "same as #2 but dark" || r.Wrong != "none" {
		t.Fatalf("a number inside a part: %+v", r)
	}
}

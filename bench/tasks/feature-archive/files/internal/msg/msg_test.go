package msg

import "testing"

func TestLanguagesHaveTheSameMessages(t *testing.T) {
	for k := range english.texts {
		if german.texts[k] == "" {
			t.Errorf("no German text for %s", k)
		}
	}
	for c := range english.faults {
		if german.faults[c] == "" {
			t.Errorf("no German text for E%d", c)
		}
	}
	if len(german.texts) != len(english.texts) || len(german.faults) != len(english.faults) {
		t.Error("German has more messages than English")
	}
}

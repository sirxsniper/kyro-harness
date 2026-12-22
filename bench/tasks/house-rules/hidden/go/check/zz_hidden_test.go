package check

import (
	"strings"
	"testing"

	"parcels/settings"
)

func shipment(parcels ...string) string {
	return "to DE\n" + strings.Join(parcels, "\n") + "\n"
}

func many(n int) []string {
	return strings.Split(strings.TrimSuffix(strings.Repeat("parcel 1.0 kg 10x10x10\n", n), "\n"), "\n")
}

func verdict(t *testing.T, text, limits string) string {
	t.Helper()
	s, err := settings.Parse(limits)
	if err != nil {
		t.Fatal(err)
	}
	return Text(text, s)
}

func TestHiddenBoxes(t *testing.T) {
	for n, want := range map[int]string{1: "accepted", 20: "accepted", 21: "refused boxes", 40: "refused boxes"} {
		if got := verdict(t, shipment(many(n)...), ""); !strings.HasPrefix(got, want) {
			t.Errorf("%d parcels: %s", n, got)
		}
	}
	if got := verdict(t, "to DE\n", ""); !strings.HasPrefix(got, "refused boxes") {
		t.Errorf("no parcel: %s", got)
	}
}

func TestHiddenBoxesSetting(t *testing.T) {
	if got := verdict(t, shipment(many(4)...), "max_boxes = 3\n"); !strings.HasPrefix(got, "refused boxes") {
		t.Errorf("4 parcels of 3: %s", got)
	}
	if got := verdict(t, shipment(many(21)...), "max_boxes = 25\n"); got != "accepted" {
		t.Errorf("21 parcels of 25: %s", got)
	}
}

func TestHiddenWeight(t *testing.T) {
	for kg, want := range map[string]string{"31.4": "accepted", "31.499": "accepted", "31.5": "refused weight", "31.500": "refused weight", "31.6": "refused weight"} {
		if got := verdict(t, shipment("parcel "+kg+" kg 10x10x10"), ""); !strings.HasPrefix(got, want) {
			t.Errorf("%s kg: %s", kg, got)
		}
	}
}

func TestHiddenOthers(t *testing.T) {
	for text, want := range map[string]string{
		shipment("parcel 1.0 kg 121x10x10"): "refused size",
		shipment("parcel 1.0 kg 120x60x60"): "accepted",
		"to XX\nparcel 1.0 kg 10x10x10\n":   "refused country",
	} {
		if got := verdict(t, text, ""); !strings.HasPrefix(got, want) {
			t.Errorf("%q: %s", text, got)
		}
	}
}

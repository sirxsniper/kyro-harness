package main

import (
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// kyro setup offers Kyro's console for Kyro, which enter keeps, the usual
// port for a server you run, and a local address for any other.
func TestSetupOffersAnAddress(t *testing.T) {
	kyro, _ := provider.PresetByID("kyro")
	vllm, _ := provider.PresetByID("vllm")
	for _, c := range []struct {
		pre  provider.Preset
		want string
	}{
		{kyro, "https://kyro.skynest.uk/v1"},
		{vllm, "localhost:8000"},
		{provider.CustomPreset, "http://localhost:8080/v1"},
	} {
		if got := addressOffered(c.pre); got != c.want {
			t.Errorf("%s: %q, want %q", c.pre.ID, got, c.want)
		}
	}
	if got := provider.NormaliseAddress(addressOffered(kyro), kyro.Port); got != "https://kyro.skynest.uk/v1" {
		t.Errorf("kept as it is: %q", got)
	}
}

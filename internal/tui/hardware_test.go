package tui

import (
	"runtime"
	"testing"
	"time"
)

func TestHardwareSample(t *testing.T) {
	s := &hwSampler{}
	s.sample(true)
	time.Sleep(300 * time.Millisecond)
	h := s.sample(true)
	t.Logf("%+v", h)
	if h.Threads != runtime.NumCPU() || h.CPU == "" || h.OS == "" {
		t.Fatalf("%+v", h)
	}
	if runtime.GOOS == "linux" && (h.MemTotal == 0 || h.CPUPct < 0) {
		t.Fatalf("memory and load are read on Linux: %+v", h)
	}
}

func TestShortNames(t *testing.T) {
	for in, want := range map[string]string{
		"AMD Ryzen 9 7950X 16-Core Processor":          "AMD Ryzen 9 7950X",
		"Intel(R) Core(TM) i7-12700H CPU @ 2.30GHz":    "Intel Core i7-12700H",
		"13th Gen Intel(R) Core(TM) i9-13900K":         "Intel Core i9-13900K",
		"AMD Ryzen 7 7840HS w/ Radeon 780M Graphics":   "AMD Ryzen 7 7840HS w/ Radeon 780M Graphics",
		"AMD Ryzen 9 8945HS with Radeon 780M Graphics": "AMD Ryzen 9 8945HS",
		"Apple M3 Pro": "Apple M3 Pro",
	} {
		if got := shortCPU(in); got != want {
			t.Errorf("shortCPU(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{"NVIDIA GeForce RTX 4090": "RTX 4090", "NVIDIA RTX A6000": "RTX A6000", "NVIDIA GB10": "GB10"} {
		if got := shortGPU(in); got != want {
			t.Errorf("shortGPU(%q) = %q, want %q", in, got, want)
		}
	}
}

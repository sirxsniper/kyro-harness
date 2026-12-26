package tui

import (
	"context"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// hwInfo is the machine Kyro runs on, as the header shows it.
type hwInfo struct {
	Host, OS, CPU           string
	Threads                 int
	CPUPct                  float64 // -1 while unknown
	MemUsed, MemTotal       uint64  // bytes; 0 when unknown
	GPU                     string
	GPUMemUsed, GPUMemTotal uint64  // bytes; 0 when unknown
	GPUPct                  float64 // -1 when unknown
	// GPUs is every GPU nvidia-smi lists, the first one the GPU above.
	GPUs []gpuInfo
}

// gpuInfo is one GPU: its name, memory and load as hwInfo's GPU fields.
type gpuInfo struct {
	Name              string
	MemUsed, MemTotal uint64
	Pct               float64
}

// hwSampler reads the machine: the names once, the load at each sample.
type hwSampler struct {
	mu        sync.Mutex
	static    bool
	info      hwInfo
	prevIdle  uint64
	prevTotal uint64
	gpuTool   string // nvidia-smi, if there is one
	gpuLooked bool
	gpuAt     time.Time
}

var hardware = &hwSampler{}

// gpuEvery is how often nvidia-smi is asked, while the GPU is shown: a
// query of the driver, 60 to 80 ms of another process each time.
const gpuEvery = 10 * time.Second

// sample returns the machine as it is now. It may take a few milliseconds
// (it reads system files and, with gpu and every gpuEvery, asks
// nvidia-smi), so it runs off the screen's own loop.
func (s *hwSampler) sample(gpu bool) hwInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.static {
		s.static = true
		s.info.Host, _ = os.Hostname()
		if i := strings.IndexByte(s.info.Host, '.'); i > 0 {
			s.info.Host = s.info.Host[:i]
		}
		osName, cpu := hwNames()
		s.info.OS, s.info.CPU = osName, shortCPU(cpu)
		s.info.Threads = runtime.NumCPU()
		s.info.CPUPct, s.info.GPUPct = -1, -1
	}
	if idle, total, ok := cpuTimes(); ok {
		if s.prevTotal > 0 && total > s.prevTotal {
			busy := float64((total-s.prevTotal)-(idle-s.prevIdle)) / float64(total-s.prevTotal)
			s.info.CPUPct = max(0, min(100, busy*100))
		}
		s.prevIdle, s.prevTotal = idle, total
	} else if p, ok := cpuPercent(); ok {
		s.info.CPUPct = p
	}
	if used, total, ok := memory(); ok {
		s.info.MemUsed, s.info.MemTotal = used, total
	}
	if gpu && time.Since(s.gpuAt) >= gpuEvery {
		s.gpuAt = time.Now()
		s.readGPU()
	}
	return s.info
}

// readGPU asks nvidia-smi for every GPU's name, memory and load.
func (s *hwSampler) readGPU() {
	if !s.gpuLooked {
		s.gpuLooked = true
		if p, err := exec.LookPath("nvidia-smi"); err == nil {
			s.gpuTool = p
		} else if runtime.GOOS == "windows" {
			p := os.Getenv("SystemRoot") + `\System32\nvidia-smi.exe`
			if _, err := os.Stat(p); err == nil {
				s.gpuTool = p
			}
		}
	}
	if s.gpuTool == "" {
		return // an Apple chip's GPU reports neither load nor memory of its own: the header shows the machine instead
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, s.gpuTool, "--query-gpu=name,memory.used,memory.total,utilization.gpu", "--format=csv,noheader,nounits")
	hideWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return
	}
	gpus := parseGPUs(string(out))
	if len(gpus) == 0 {
		return
	}
	s.info.GPUs = gpus
	g := gpus[0]
	s.info.GPU, s.info.GPUMemUsed, s.info.GPUMemTotal, s.info.GPUPct = g.Name, g.MemUsed, g.MemTotal, g.Pct
}

// parseGPUs reads nvidia-smi's lines (name, memory used and total in MiB,
// load in percent), one GPU a line.
func parseGPUs(out string) []gpuInfo {
	mib := func(v string) uint64 {
		n, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return 0
		}
		return uint64(n * 1024 * 1024)
	}
	var gpus []gpuInfo
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		f := strings.Split(line, ",")
		if len(f) < 4 {
			continue
		}
		for i := range f {
			f[i] = strings.TrimSpace(f[i])
		}
		g := gpuInfo{Name: shortGPU(f[0]), MemUsed: mib(f[1]), MemTotal: mib(f[2]), Pct: -1}
		if p, err := strconv.ParseFloat(f[3], 64); err == nil {
			g.Pct = p
		}
		gpus = append(gpus, g)
	}
	return gpus
}

var (
	reCPUNoise = regexp.MustCompile(`(?i)\((r|tm|c)\)|\b(cpu|processor)\b|\s@\s.*$|\b\d+-core\b|\bwith radeon.*$|\b\d+(st|nd|rd|th) gen\b`)
	reSpaces   = regexp.MustCompile(`\s+`)
)

// shortCPU is a processor's name without its trademarks, clock and core
// count: "AMD Ryzen 9 7950X 16-Core Processor" is "AMD Ryzen 9 7950X".
func shortCPU(s string) string {
	s = reSpaces.ReplaceAllString(reCPUNoise.ReplaceAllString(s, " "), " ")
	return strings.TrimSpace(s)
}

// shortGPU drops the maker's names a GPU's model says without them.
func shortGPU(s string) string {
	for _, p := range []string{"NVIDIA GeForce ", "NVIDIA RTX ", "NVIDIA "} {
		if strings.HasPrefix(s, p) {
			s = strings.TrimPrefix(s, p)
			if p == "NVIDIA RTX " {
				s = "RTX " + s
			}
			break
		}
	}
	return strings.TrimSpace(s)
}

// gib writes bytes as gigabytes, the way a header has room for.
func gib(b uint64) string {
	g := float64(b) / (1 << 30)
	switch {
	case g >= 100:
		return strconv.FormatFloat(g, 'f', 0, 64)
	case g >= 10:
		return strconv.FormatFloat(g, 'f', 0, 64)
	default:
		return strconv.FormatFloat(g, 'f', 1, 64)
	}
}

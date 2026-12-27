package provider

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"time"
)

// Preset is a known kind of model server: where it is, what its key is
// usually called, and for a server you run yourself, the port it listens
// on. Every one speaks the OpenAI chat completions API but Anthropic, which
// is reached through its own Messages API (Kind).
type Preset struct {
	ID      string // the name the server gets unless you choose another
	Name    string // as shown in lists
	Group   string // GroupKyro, GroupCloud or GroupLocal
	Kind    string // KindAnthropic, or "" for an OpenAI-compatible server
	BaseURL string // "" when you give the address
	KeyEnv  string // the environment variable its key usually lives in
	Port    int    // a server you run: the port it listens on by default
	Detail  string // one line: what it is, and where a key comes from
}

// Preset groups.
const (
	GroupKyro  = "kyro"
	GroupCloud = "cloud"
	GroupLocal = "local"
)

// NeedsKey reports whether the server always needs an API key.
func (p Preset) NeedsKey() bool { return p.Group != GroupLocal && p.ID != "custom" }

// KyroAddress is the address the Kyro preset offers when it asks where the
// console is: Kyro's own, filled in to keep or change.
const KyroAddress = "https://kyro.skynest.uk/v1"

// KyroPreset is the preset of a Kyro console: its engine turns every
// model's own tool and reasoning formats into the OpenAI format, and takes
// max_completion_tokens -1 as the rest of the context.
const KyroPreset = "kyro"

// Presets are the servers Kyro knows how to reach. A cloud provider is
// reached at its address with your key; a Kyro console and a server you run
// yourself (on this computer or another) at the address you give.
var Presets = []Preset{
	{ID: KyroPreset, Name: "Kyro", Group: GroupKyro, KeyEnv: "KYRO_API_KEY", Detail: "your Kyro console: its address, then your Kyro account or an API key from its Connect page"},

	{ID: "openai", Name: "OpenAI", Group: GroupCloud, BaseURL: "https://api.openai.com/v1", KeyEnv: "OPENAI_API_KEY", Detail: "GPT models · key from platform.openai.com"},
	{ID: "anthropic", Name: "Anthropic", Group: GroupCloud, Kind: KindAnthropic, BaseURL: "https://api.anthropic.com/v1", KeyEnv: "ANTHROPIC_API_KEY", Detail: "Claude models · key from console.anthropic.com"},
	{ID: "gemini", Name: "Google Gemini", Group: GroupCloud, BaseURL: "https://generativelanguage.googleapis.com/v1beta/openai", KeyEnv: "GEMINI_API_KEY", Detail: "Gemini models · key from aistudio.google.com"},
	{ID: "xai", Name: "xAI", Group: GroupCloud, BaseURL: "https://api.x.ai/v1", KeyEnv: "XAI_API_KEY", Detail: "Grok models · key from console.x.ai"},
	{ID: "deepseek", Name: "DeepSeek", Group: GroupCloud, BaseURL: "https://api.deepseek.com/v1", KeyEnv: "DEEPSEEK_API_KEY", Detail: "DeepSeek models · key from platform.deepseek.com"},
	{ID: "mistral", Name: "Mistral", Group: GroupCloud, BaseURL: "https://api.mistral.ai/v1", KeyEnv: "MISTRAL_API_KEY", Detail: "Mistral and Codestral · key from console.mistral.ai"},
	{ID: "qwen", Name: "Qwen (Alibaba Cloud)", Group: GroupCloud, BaseURL: "https://dashscope-intl.aliyuncs.com/compatible-mode/v1", KeyEnv: "DASHSCOPE_API_KEY", Detail: "Qwen models · key from Alibaba Cloud Model Studio"},
	{ID: "moonshot", Name: "Moonshot (Kimi)", Group: GroupCloud, BaseURL: "https://api.moonshot.ai/v1", KeyEnv: "MOONSHOT_API_KEY", Detail: "Kimi models · key from platform.moonshot.ai"},
	{ID: "zai", Name: "Z.ai (GLM)", Group: GroupCloud, BaseURL: "https://api.z.ai/api/paas/v4", KeyEnv: "ZAI_API_KEY", Detail: "GLM models · key from z.ai"},
	{ID: "minimax", Name: "MiniMax", Group: GroupCloud, BaseURL: "https://api.minimax.io/v1", KeyEnv: "MINIMAX_API_KEY", Detail: "MiniMax models · key from minimax.io"},
	{ID: "openrouter", Name: "OpenRouter", Group: GroupCloud, BaseURL: "https://openrouter.ai/api/v1", KeyEnv: "OPENROUTER_API_KEY", Detail: "hundreds of models behind one key · openrouter.ai"},
	{ID: "groq", Name: "Groq", Group: GroupCloud, BaseURL: "https://api.groq.com/openai/v1", KeyEnv: "GROQ_API_KEY", Detail: "very fast open models · key from console.groq.com"},
	{ID: "cerebras", Name: "Cerebras", Group: GroupCloud, BaseURL: "https://api.cerebras.ai/v1", KeyEnv: "CEREBRAS_API_KEY", Detail: "very fast open models · key from cloud.cerebras.ai"},
	{ID: "together", Name: "Together AI", Group: GroupCloud, BaseURL: "https://api.together.xyz/v1", KeyEnv: "TOGETHER_API_KEY", Detail: "open models · key from api.together.ai"},
	{ID: "fireworks", Name: "Fireworks AI", Group: GroupCloud, BaseURL: "https://api.fireworks.ai/inference/v1", KeyEnv: "FIREWORKS_API_KEY", Detail: "open models · key from fireworks.ai"},
	{ID: "deepinfra", Name: "DeepInfra", Group: GroupCloud, BaseURL: "https://api.deepinfra.com/v1/openai", KeyEnv: "DEEPINFRA_API_KEY", Detail: "open models · key from deepinfra.com"},
	{ID: "huggingface", Name: "Hugging Face", Group: GroupCloud, BaseURL: "https://router.huggingface.co/v1", KeyEnv: "HF_TOKEN", Detail: "open models through its inference providers · token from huggingface.co"},
	{ID: "nvidia", Name: "NVIDIA NIM", Group: GroupCloud, BaseURL: "https://integrate.api.nvidia.com/v1", KeyEnv: "NVIDIA_API_KEY", Detail: "open models · key from build.nvidia.com"},
	{ID: "sambanova", Name: "SambaNova", Group: GroupCloud, BaseURL: "https://api.sambanova.ai/v1", KeyEnv: "SAMBANOVA_API_KEY", Detail: "fast open models · key from cloud.sambanova.ai"},
	{ID: "nebius", Name: "Nebius AI Studio", Group: GroupCloud, BaseURL: "https://api.studio.nebius.com/v1", KeyEnv: "NEBIUS_API_KEY", Detail: "open models · key from studio.nebius.com"},

	{ID: "llamacpp", Name: "llama.cpp", Group: GroupLocal, Port: 8080, Detail: "llama-server, on port 8080"},
	{ID: "ollama", Name: "Ollama", Group: GroupLocal, Port: 11434, Detail: "on port 11434"},
	{ID: "lmstudio", Name: "LM Studio", Group: GroupLocal, Port: 1234, Detail: "its local server, on port 1234"},
	{ID: "vllm", Name: "vLLM", Group: GroupLocal, Port: 8000, Detail: "vllm serve, on port 8000"},
	{ID: "sglang", Name: "SGLang", Group: GroupLocal, Port: 30000, Detail: "on port 30000"},
	{ID: "localai", Name: "LocalAI", Group: GroupLocal, Port: 8080, Detail: "on port 8080"},
	{ID: "jan", Name: "Jan", Group: GroupLocal, Port: 1337, Detail: "its local API server, on port 1337"},
	{ID: "koboldcpp", Name: "KoboldCpp", Group: GroupLocal, Port: 5001, Detail: "on port 5001"},
	{ID: "textgen", Name: "text-generation-webui", Group: GroupLocal, Port: 5000, Detail: "with --api, on port 5000"},
	{ID: "tabbyapi", Name: "TabbyAPI", Group: GroupLocal, Port: 5000, Detail: "ExLlama models, on port 5000"},
	{ID: "tgi", Name: "Text Generation Inference", Group: GroupLocal, Port: 8080, Detail: "Hugging Face TGI, on port 8080"},
	{ID: "llamafile", Name: "llamafile", Group: GroupLocal, Port: 8080, Detail: "on port 8080"},
	{ID: "mlx", Name: "MLX LM", Group: GroupLocal, Port: 8080, Detail: "mlx_lm.server on a Mac, on port 8080"},
}

// anthropicHost is the host of Anthropic's API.
const anthropicHost = "api.anthropic.com"

// SecureAddress is base with Anthropic's API always reached over https: an
// address typed as http://api.anthropic.com would send the key in plain
// text. Any other address is left as it is.
func SecureAddress(base string) string {
	u, err := url.Parse(strings.TrimSpace(base))
	if err != nil || !strings.EqualFold(u.Hostname(), anthropicHost) || !strings.EqualFold(u.Scheme, "http") {
		return base
	}
	u.Scheme = "https"
	if u.Port() == "80" {
		u.Host = u.Hostname()
	}
	return u.String()
}

// EnvKeyAllowed reports whether a key read from the environment may be sent
// to base without asking: over https, or over http to a machine on the local
// network (a Kyro console on the LAN), never in plain text to any other
// host. An IP address counts as local only when it is loopback, private or
// link-local: a public one is another host however it is written. An
// address that may not gets the key it is given, after asking.
func EnvKeyAllowed(base string) bool {
	u, err := url.Parse(strings.TrimSpace(base))
	if err != nil || u.Host == "" {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
		return true
	case "http":
		h := u.Hostname()
		if ip, err := netip.ParseAddr(h); err == nil {
			return localIP(ip)
		}
		return isLocalHost(h)
	}
	return false
}

// localIP reports whether ip is on this machine or the local network:
// loopback, private or link-local.
func localIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()
}

// numericIPv4 reads h as the C library's inet_aton does, which is how
// getaddrinfo reads a host on Linux with glibc or musl, on macOS and on
// Windows: one to four parts split by dots, each decimal, octal (a leading
// 0) or hex (0x), the last one filling the bytes left, so 134744072,
// 0x08080808 and 0x8.0x8.0x8.0x8 are all 8.8.8.8. numeric says h is written
// as a number at all (it starts with a digit and holds only digits, hex
// letters, x and dots); ok that it reads as an address.
func numericIPv4(h string) (ip netip.Addr, numeric, ok bool) {
	h = strings.ToLower(h)
	if h == "" || h[0] < '0' || h[0] > '9' || strings.Trim(h, "0123456789abcdefx.") != "" {
		return netip.Addr{}, false, false
	}
	parts := strings.Split(h, ".")
	if len(parts) > 4 {
		return netip.Addr{}, true, false
	}
	vals := make([]uint64, len(parts))
	for i, p := range parts {
		base, digits := uint64(10), p
		switch {
		case strings.HasPrefix(p, "0x"):
			base, digits = 16, p[2:]
		case len(p) > 1 && p[0] == '0':
			base, digits = 8, p[1:]
		}
		if p == "" || strings.Contains(digits, "x") {
			return netip.Addr{}, true, false
		}
		var v uint64
		for _, c := range digits {
			d := uint64(16)
			switch {
			case c >= '0' && c <= '9':
				d = uint64(c - '0')
			case c >= 'a' && c <= 'f':
				d = uint64(c-'a') + 10
			}
			if d >= base {
				return netip.Addr{}, true, false
			}
			if v = v*base + d; v > 0xffffffff {
				return netip.Addr{}, true, false
			}
		}
		vals[i] = v
	}
	// Every part but the last is one byte; the last fills the rest.
	n := len(vals)
	var addr uint64
	for _, v := range vals[:n-1] {
		if v > 0xff {
			return netip.Addr{}, true, false
		}
		addr = addr<<8 | v
	}
	rest := uint(8 * (5 - n))
	if vals[n-1] >= 1<<rest {
		return netip.Addr{}, true, false
	}
	addr = addr<<rest | vals[n-1]
	return netip.AddrFrom4([4]byte{byte(addr >> 24), byte(addr >> 16), byte(addr >> 8), byte(addr)}), true, true
}

// KindFor is the kind of server a preset and an address are: Anthropic for
// its preset or any address on api.anthropic.com, else OpenAI-compatible.
func KindFor(preset, base string) string {
	if p, ok := PresetByID(preset); ok && p.Kind != "" {
		return p.Kind
	}
	if u, err := url.Parse(strings.TrimSpace(base)); err == nil && strings.EqualFold(u.Hostname(), anthropicHost) {
		return KindAnthropic
	}
	return KindOpenAI
}

// PresetFor is the preset a server at base is connected as: Anthropic's for
// an address on api.anthropic.com, however it was given (any server by
// address, a Kyro console), so its name and key rules apply (a key is
// needed, and ANTHROPIC_API_KEY is read); else p.
func PresetFor(p Preset, base string) Preset {
	if p.Kind == KindAnthropic || KindFor(p.ID, base) != KindAnthropic {
		return p
	}
	for _, a := range Presets {
		if a.Kind == KindAnthropic {
			return a
		}
	}
	return p
}

// ServerAt is the preset and kind of a server saved with preset whose
// address is now base, as a server added at base would have them:
// Anthropic's preset holds only on api.anthropic.com (anywhere else the
// server is one by address), an address there is Anthropic's however it was
// given (PresetFor), and the kind follows from the two (KindFor). A preset
// this version does not know is kept.
func ServerAt(preset, base string) (string, string) {
	p, ok := PresetByID(preset)
	if !ok {
		p = Preset{ID: preset}
	}
	if p.Kind == KindAnthropic && KindFor(CustomPreset.ID, base) != KindAnthropic {
		p = CustomPreset
	}
	p = PresetFor(p, base)
	return p.ID, KindFor(p.ID, base)
}

// CustomPreset is any OpenAI-compatible server, by its address.
var CustomPreset = Preset{ID: "custom", Name: "Any server by address", Group: GroupLocal, Detail: "an IP and port or a URL, with a key if it needs one"}

// PresetByID finds a preset by its id ("custom" included).
func PresetByID(id string) (Preset, bool) {
	if id == CustomPreset.ID {
		return CustomPreset, true
	}
	for _, p := range Presets {
		if p.ID == id {
			return p, true
		}
	}
	return Preset{}, false
}

// InGroup lists the presets of a group, in order.
func InGroup(group string) []Preset {
	var out []Preset
	for _, p := range Presets {
		if p.Group == group {
			out = append(out, p)
		}
	}
	return out
}

// NormaliseAddress turns what was typed into a server's base URL: an IP or
// host alone, host:port or a full URL. A machine on the local network
// (an IP address, localhost, a name without dots or ending .local or .lan)
// is reached over http, with the preset's port when none is given; any other
// host over https. An address without a path gets /v1. Anthropic's API is
// always reached over https (SecureAddress).
func NormaliseAddress(typed string, port int) string {
	s := strings.TrimSpace(typed)
	s = strings.TrimRight(s, "/")
	if s == "" {
		return ""
	}
	if !strings.Contains(s, "://") {
		host := s
		if i := strings.IndexAny(host, "/"); i >= 0 {
			host = host[:i]
		}
		h, _, err := net.SplitHostPort(host)
		if err != nil {
			h = strings.Trim(host, "[]")
		}
		scheme := "https://"
		if isLocalHost(h) {
			scheme = "http://"
		}
		s = scheme + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return s
	}
	if u.Port() == "" && port > 0 && u.Scheme == "http" && isLocalHost(u.Hostname()) {
		u.Host = net.JoinHostPort(u.Hostname(), itoa(port))
	}
	if u.Path == "" || u.Path == "/" {
		u.Path = "/v1"
	}
	return strings.TrimRight(SecureAddress(u.String()), "/")
}

func isLocalHost(h string) bool {
	h = strings.ToLower(h)
	if net.ParseIP(h) != nil {
		return true
	}
	// A host written as a number is an IPv4 address to the system's
	// resolver, not a name on the local network (one without dots): it is
	// local only when that address is, and never when it does not read as
	// one.
	if ip, numeric, ok := numericIPv4(h); numeric {
		return ok && localIP(ip)
	}
	return h == "localhost" || !strings.Contains(h, ".") ||
		strings.HasSuffix(h, ".local") || strings.HasSuffix(h, ".lan") || strings.HasSuffix(h, ".home") || strings.HasSuffix(h, ".internal")
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

// Discover lists a server's models at base, and when nothing answers there
// and base has no /v1, at base + "/v1": people type http://host:8080 for a
// server whose API is at /v1. It returns the address that answered.
func Discover(ctx context.Context, base, key string) ([]ModelInfo, string, error) {
	return DiscoverKind(ctx, KindOpenAI, base, key)
}

// DiscoverKind is Discover for the given kind of server.
func DiscoverKind(ctx context.Context, kind, base, key string) ([]ModelInfo, string, error) {
	models, err := NewKind(kind, base, key).Models(ctx)
	if err == nil {
		return models, base, nil
	}
	var ae *APIError
	notFound := errors.As(err, &ae) && (ae.Status == http.StatusNotFound || ae.Status == http.StatusMethodNotAllowed)
	if notFound && kind != KindAnthropic && !strings.HasSuffix(strings.TrimRight(base, "/"), "/v1") {
		alt := strings.TrimRight(base, "/") + "/v1"
		if m, err2 := New(alt, key).Models(ctx); err2 == nil {
			return m, alt, nil
		}
	}
	return nil, base, err
}

// LocalCandidates are the addresses where a server you run usually listens
// on this computer, for finding them at the first start. Servers that share
// a port are tried once, under the most common name.
func LocalCandidates() []Preset {
	seen := map[int]bool{}
	var out []Preset
	for _, p := range InGroup(GroupLocal) {
		if p.Port == 0 || seen[p.Port] {
			continue
		}
		seen[p.Port] = true
		p.BaseURL = "http://localhost:" + itoa(p.Port) + "/v1"
		out = append(out, p)
	}
	return out
}

// DetectLocal asks every local candidate at once for its models, within the
// timeout, and returns the ones that answered, with their models.
func DetectLocal(timeout time.Duration) []Detected {
	if os.Getenv("KYRO_NO_LOCAL_SCAN") == "1" {
		// Tests that must not touch this computer's model ports (another
		// program's server on 8080) find nothing here.
		return nil
	}
	cands := LocalCandidates()
	found := make([]Detected, len(cands))
	done := make(chan struct{}, len(cands))
	for i, p := range cands {
		go func(i int, p Preset) {
			defer func() { done <- struct{}{} }()
			ctx, cancel := context.WithTimeout(context.Background(), timeout)
			defer cancel()
			if ms, err := New(p.BaseURL, "").Models(ctx); err == nil && len(ms) > 0 {
				found[i] = Detected{Preset: p, Models: ms}
			}
		}(i, p)
	}
	for range cands {
		<-done
	}
	var out []Detected
	for _, d := range found {
		if d.Preset.ID != "" {
			out = append(out, d)
		}
	}
	return out
}

// Detected is a server found running on this computer.
type Detected struct {
	Preset Preset
	Models []ModelInfo
}

package provider

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Preset is a known kind of model server: where it is, what its key is
// usually called, and for a server you run yourself, the port it listens
// on. Every one speaks the OpenAI chat completions API.
type Preset struct {
	ID      string // the name the server gets unless you choose another
	Name    string // as shown in lists
	Group   string // GroupKyro, GroupCloud or GroupLocal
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

// Presets are the servers Kyro knows how to reach. A cloud provider is
// reached at its address with your key; a Kyro console and a server you run
// yourself (on this computer or another) at the address you give.
var Presets = []Preset{
	{ID: "kyro", Name: "Kyro", Group: GroupKyro, KeyEnv: "KYRO_API_KEY", Detail: "your Kyro console: its address and an API key from its Connect page"},

	{ID: "openai", Name: "OpenAI", Group: GroupCloud, BaseURL: "https://api.openai.com/v1", KeyEnv: "OPENAI_API_KEY", Detail: "GPT models · key from platform.openai.com"},
	{ID: "anthropic", Name: "Anthropic", Group: GroupCloud, BaseURL: "https://api.anthropic.com/v1", KeyEnv: "ANTHROPIC_API_KEY", Detail: "Claude models · key from console.anthropic.com"},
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
// host over https. An address without a path gets /v1.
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
	return strings.TrimRight(u.String(), "/")
}

func isLocalHost(h string) bool {
	h = strings.ToLower(h)
	return net.ParseIP(h) != nil || h == "localhost" || !strings.Contains(h, ".") ||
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
	models, err := New(base, key).Models(ctx)
	if err == nil {
		return models, base, nil
	}
	var ae *APIError
	notFound := errors.As(err, &ae) && (ae.Status == http.StatusNotFound || ae.Status == http.StatusMethodNotAllowed)
	if notFound && !strings.HasSuffix(strings.TrimRight(base, "/"), "/v1") {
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

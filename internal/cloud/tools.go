package cloud

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// Names are Kyro Cloud's tools, in the order they are listed.
var Names = []string{"make_picture", "retouch_picture", "make_song"}

// IsTool reports one of Kyro Cloud's tools.
func IsTool(name string) bool {
	for _, n := range Names {
		if n == name {
			return true
		}
	}
	return false
}

// Tools are Kyro Cloud's tools for the caps given (the ones the state cache
// holds, so their definitions are the same bytes at every start until the
// console's answer really changes): make_picture always, retouch_picture
// when the account has picture tools, make_song when it has songs. Each
// reads live when it is called: off, it answers why in one line and sends
// nothing.
func Tools(live *Live, caps Caps) []tools.Tool {
	out := []tools.Tool{pictureTool{live: live}}
	if acts := retouchActions(caps); len(acts) > 0 {
		out = append(out, retouchTool{live: live, actions: acts})
	}
	if caps.Songs != nil {
		out = append(out, songTool{live: live, max: cmpInt(caps.Songs.Duration.Max, 600), wavMax: caps.Songs.WavMax})
	}
	return out
}

// retouchActions are retouch_picture's actions, of the picture tools the
// caps offer.
func retouchActions(caps Caps) []any {
	var out []any
	for _, t := range caps.PictureTools() {
		out = append(out, strings.ReplaceAll(t, "-", "_"))
	}
	return out
}

// ready is the service to call, or the line that says why there is none.
func ready(live *Live, env *tools.Env) (*Service, string) {
	if env != nil && env.Sub != "" {
		return nil, "Kyro Cloud's tools are for the main conversation only: say in your report what to make, and the main agent makes it."
	}
	svc, st, _ := live.Get()
	if st.On && svc != nil {
		return svc, ""
	}
	if st.Line != "" {
		return nil, st.Line
	}
	return nil, "Kyro Cloud is not available in this session."
}

func failed(line string) tools.Result {
	return tools.Result{Content: line, Display: line, IsError: true}
}

func progressOf(env *tools.Env) func(string) {
	if env == nil || env.Progress == nil {
		return func(string) {}
	}
	return env.Progress
}

// ---- make_picture ----

type pictureTool struct{ live *Live }

func (pictureTool) Name() string { return "make_picture" }

func (pictureTool) Description() string {
	return "Make a picture with Kyro Cloud, or change 1 to 3 pictures the user gave (images: the first, second, third picture). Write prompt in English (under 2000 bytes): subject, action, setting, lighting, style; a photo unless asked otherwise. For a change say exactly what changes and what stays. Takes 20-60 s, a change up to 3 min. Saved and shown to the user; you get its path and can read it."
}

func (pictureTool) Schema() map[string]any {
	return map[string]any{"type": "object", "required": []any{"prompt"}, "properties": map[string]any{
		"prompt":  map[string]any{"type": "string"},
		"size":    map[string]any{"type": "string", "enum": []any{"square", "landscape", "portrait"}},
		"images":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "maxItems": 3},
		"mask":    map[string]any{"type": "string", "description": "PNG, clear where it may change"},
		"fine":    map[string]any{"type": "boolean", "description": "finer, slower change"},
		"save_as": map[string]any{"type": "string", "description": "a project path, if it uses it"},
	}}
}

func (t pictureTool) Run(ctx context.Context, env *tools.Env, args map[string]any) tools.Result {
	svc, why := ready(t.live, env)
	if svc == nil {
		return failed(why)
	}
	r := PictureRequest{Prompt: argStr(args, "prompt"), Size: argStr(args, "size"), Images: argList(args, "images"), Mask: argStr(args, "mask"),
		Fine: argBool(args, "fine"), SaveAs: argStr(args, "save_as"), Root: env.Root}
	made, err := svc.Picture(ctx, r, progressOf(env))
	if err != nil {
		return failed(err.Error())
	}
	verb := "Made the picture"
	if len(r.Images) > 0 {
		verb = "Changed the picture"
	}
	res := madeResult(verb, made, "picture")
	if len(r.Images) > 0 && strings.TrimSpace(r.Size) != "" {
		res.Content += " (size is for new pictures: a change keeps the first picture's shape.)"
	}
	return res
}

// madeResult is the result of pictures saved: what was made and where, for
// the model; a short line and the file for the screen; the files as Media,
// never as Images (the model reads the file when it wants to look).
func madeResult(verb string, made []Made, kind string) tools.Result {
	if len(made) == 0 {
		return failed("Kyro Cloud sent no picture.")
	}
	m := made[0]
	var b strings.Builder
	fmt.Fprintf(&b, "%s with Kyro Cloud (%s) and saved it to %s", verb, pictureFacts(m), m.Path)
	for _, x := range made[1:] {
		if len(m.Also) > 0 {
			break
		}
		fmt.Fprintf(&b, "; another came back (%s), saved to %s", pictureFacts(x), x.Path)
	}
	if m.Note != "" {
		b.WriteString("; " + m.Note)
	}
	b.WriteString(". The user sees it in the conversation. To look at it yourself, read that file.")
	disp := kind + " · " + filepath.Base(m.Path)
	if m.Width > 0 {
		disp += fmt.Sprintf(" · %d×%d", m.Width, m.Height)
	}
	res := tools.Result{Content: b.String(), Display: disp, Link: m.Path}
	for i, x := range made {
		if i > 0 && len(m.Also) > 0 {
			break // an animation's WebP is the GIF's Also
		}
		res.Media = append(res.Media, tools.Media{Kind: "image", MIME: x.MIME, Path: x.Path, SHA: x.SHA, Data: x.Data, Poster: x.Poster,
			Also: x.Also, Width: x.Width, Height: x.Height, Bytes: x.Bytes})
	}
	return res
}

// pictureFacts is "Sparky Image, 1024×1024 PNG, 2.1 MB".
func pictureFacts(m Made) string {
	var parts []string
	if m.Model != "" {
		parts = append(parts, strings.ReplaceAll(m.Model, "-", " "))
	}
	kind := strings.ToUpper(strings.TrimPrefix(extFor[m.MIME], "."))
	if kind == "JPG" {
		kind = "JPEG"
	}
	if m.Width > 0 {
		kind = fmt.Sprintf("%d×%d %s", m.Width, m.Height, kind)
	}
	return strings.Join(append(parts, kind, Size(m.Bytes)), ", ")
}

// Size is a file's size in a few characters: "2.1 MB", "640 KB".
func Size(n int64) string {
	switch {
	case n >= 1<<20:
		return strconv.FormatFloat(float64(n)/(1<<20), 'f', 1, 64) + " MB"
	case n >= 1<<10:
		return strconv.FormatInt(int64(math.Round(float64(n)/(1<<10))), 10) + " KB"
	}
	return strconv.FormatInt(n, 10) + " bytes"
}

// Length is a song's length: "2:00".
func Length(seconds float64) string {
	s := int(math.Round(seconds))
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// ---- retouch_picture ----

type retouchTool struct {
	live    *Live
	actions []any
}

func (retouchTool) Name() string { return "retouch_picture" }

func (retouchTool) Description() string {
	return "Retouch one picture file with Kyro Cloud: remove_background (transparent PNG), upscale (2× or 4×, at most 2048×2048), restore_face, or animate (a short GIF and WebP of the face). Takes 5-30 s. Saved and shown to the user."
}

func (t retouchTool) Schema() map[string]any {
	return map[string]any{"type": "object", "required": []any{"image", "action"}, "properties": map[string]any{
		"image":   map[string]any{"type": "string"},
		"action":  map[string]any{"type": "string", "enum": t.actions},
		"scale":   map[string]any{"type": "integer", "enum": []any{2, 4}},
		"motion":  map[string]any{"type": "string", "enum": []any{"wink", "laugh", "nod", "surprised", "kiss", "waving-head-tilt"}},
		"save_as": map[string]any{"type": "string"},
	}}
}

func (t retouchTool) Run(ctx context.Context, env *tools.Env, args map[string]any) tools.Result {
	svc, why := ready(t.live, env)
	if svc == nil {
		return failed(why)
	}
	r := RetouchRequest{Image: argStr(args, "image"), Action: strings.ToLower(argStr(args, "action")), Scale: argInt(args, "scale"),
		Motion: argStr(args, "motion"), SaveAs: argStr(args, "save_as"), Root: env.Root}
	if strings.TrimSpace(r.Image) == "" {
		return failed("Name the picture to retouch in image.")
	}
	made, err := svc.Retouch(ctx, r, progressOf(env))
	if err != nil {
		return failed(err.Error())
	}
	switch r.Action {
	case "animate":
		if len(made) == 0 {
			return failed("Kyro Cloud sent no animation.")
		}
		res := madeResult("Animated the face", made[:1], "animation")
		files := made[0].Path
		for _, p := range made[0].Also {
			files += " and " + p
		}
		res.Content = fmt.Sprintf("Animated the face with Kyro Cloud (%s) and saved the animation as %s. The user sees it in the conversation (a still that plays when opened).", pictureFacts(made[0]), files)
		return res
	case "upscale":
		return madeResult("Upscaled the picture", made, "upscaled")
	case "restore_face":
		return madeResult("Restored the faces", made, "restored")
	}
	return madeResult("Removed the background", made, "background removed")
}

// ---- make_song ----

type songTool struct {
	live        *Live
	max, wavMax int
}

func (songTool) Name() string { return "make_song" }

func (songTool) Description() string {
	return "Make a song with Kyro Cloud. prompt: subject, style, mood, voice. lyrics (optional, ≤3500 chars) in sections like [Verse 1 - Male Rap], [Chorus], [Bridge]; else Kyro Cloud writes them. Takes about the song's length, plus up to 2 min after a quiet spell. Saved for the user to play; you get its path, title and lyrics. Personal use only."
}

func (t songTool) Schema() map[string]any {
	format := map[string]any{"type": "string", "enum": []any{"mp3", "wav"}}
	if t.wavMax > 0 {
		format["description"] = fmt.Sprintf("wav up to %d s", t.wavMax)
	}
	return map[string]any{"type": "object", "required": []any{"prompt"}, "properties": map[string]any{
		"prompt":       map[string]any{"type": "string"},
		"lyrics":       map[string]any{"type": "string"},
		"style":        map[string]any{"type": "string", "description": "tags: voice, genre, mood, instruments"},
		"instrumental": map[string]any{"type": "boolean"},
		"duration_s":   map[string]any{"type": "integer", "minimum": 10, "maximum": t.max},
		"format":       format,
		"save_as":      map[string]any{"type": "string"},
		"song_id":      map[string]any{"type": "string", "description": "fetch a song still being made"},
	}}
}

func (t songTool) Run(ctx context.Context, env *tools.Env, args map[string]any) tools.Result {
	svc, why := ready(t.live, env)
	if svc == nil {
		return failed(why)
	}
	r := SongRequest{Prompt: argStr(args, "prompt"), Lyrics: argStr(args, "lyrics"), Style: argStr(args, "style"), Format: argStr(args, "format"),
		Instrumental: argBool(args, "instrumental"), Seconds: argInt(args, "duration_s"), SaveAs: argStr(args, "save_as"), Root: env.Root, ID: argStr(args, "song_id")}
	if _, ok := args["seed"]; ok { // not listed (the budget), but taken when given
		seed := int64(argInt(args, "seed"))
		r.Seed = &seed
	}
	song, err := svc.Song(ctx, r, progressOf(env))
	var stopped *Stopped
	if errors.As(err, &stopped) {
		disp := "song still being made · stopped waiting"
		if stopped.Waited {
			disp = "song still being made · Kyro stopped waiting"
		}
		return tools.Result{Content: stoppedLine(stopped.SongID), Display: disp}
	}
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return failed("Stopped before Kyro Cloud started the song.")
		}
		return failed(err.Error())
	}
	kind := strings.ToUpper(strings.TrimPrefix(extFor[song.MIME], "."))
	var b strings.Builder
	title := song.Title
	if title == "" {
		title = "Untitled"
	}
	fmt.Fprintf(&b, "Made the song %q with Kyro Cloud (%s, %s %s, %s) and saved it to %s", title, song.Model, Length(song.Seconds), kind, Size(song.Bytes), song.Path)
	if song.TextPath != "" {
		b.WriteString(", with its title, style and lyrics in " + song.TextPath)
	}
	b.WriteString(". The user can play it in Kyro Desktop; in a terminal they see the path.")
	if song.Style != "" {
		b.WriteString(" Style: " + song.Style + ".")
	}
	if song.Lyrics != "" {
		lyrics := song.Lyrics
		if r := []rune(lyrics); len(r) > 1500 {
			lyrics = string(r[:1500]) + "…"
		}
		b.WriteString(" Lyrics as sung: " + lyrics)
		if !strings.HasSuffix(lyrics, ".") {
			b.WriteString(".")
		}
	}
	b.WriteString(" Personal use only.")
	return tools.Result{Content: b.String(), Display: "song · " + filepath.Base(song.Path) + " · " + Length(song.Seconds), Link: song.Path,
		Media: []tools.Media{{Kind: "audio", MIME: song.MIME, Path: song.Path, SHA: song.SHA, Seconds: song.Seconds, Bytes: song.Bytes,
			Title: song.Title, Style: song.Style, Lyrics: song.Lyrics, Also: nonEmpty(song.TextPath)}}}
}

func nonEmpty(s string) []string {
	if s == "" {
		return nil
	}
	return []string{s}
}

// ---- arguments ----

func argStr(args map[string]any, k string) string {
	switch v := args[k].(type) {
	case string:
		return strings.TrimSpace(v)
	case nil:
		return ""
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	default:
		return strings.TrimSpace(fmt.Sprint(v))
	}
}

// argList is a list of strings, also given as one string or a JSON list in
// a string, as models sometimes write it.
func argList(args map[string]any, k string) []string {
	var out []string
	switch v := args[k].(type) {
	case []any:
		for _, x := range v {
			if s, ok := x.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
	case []string:
		for _, s := range v {
			if strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
	case string:
		s := strings.TrimSpace(v)
		var list []string
		if strings.HasPrefix(s, "[") && json.Unmarshal([]byte(s), &list) == nil {
			return argList(map[string]any{k: toAny(list)}, k)
		}
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

func toAny(l []string) []any {
	out := make([]any, len(l))
	for i, s := range l {
		out[i] = s
	}
	return out
}

func argBool(args map[string]any, k string) bool {
	switch v := args[k].(type) {
	case bool:
		return v
	case string:
		return strings.EqualFold(strings.TrimSpace(v), "true")
	}
	return false
}

func argInt(args map[string]any, k string) int {
	switch v := args[k].(type) {
	case float64:
		return int(v)
	case int:
		return v
	case int64:
		return int(v)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(v))
		return n
	}
	return 0
}

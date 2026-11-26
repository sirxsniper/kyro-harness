package tools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Memory is what Kyro keeps about a project and its user between sessions:
// one note per file in the project's memory folder, named by when it was
// first saved, which is also its id. The model saves, changes and forgets
// notes with save_memory; the user sees and edits them with /memory.

// MemoryNote is one saved note.
type MemoryNote struct {
	ID    string // e.g. 20261126-141530
	Text  string
	Saved time.Time
}

var reMemoryID = regexp.MustCompile(`^\d{8}-\d{6}(-\d+)?$`)

// MemoryNotes lists the notes in dir, oldest first.
func MemoryNotes(dir string) []MemoryNote {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []MemoryNote
	for _, e := range entries {
		id := strings.TrimSuffix(e.Name(), ".md")
		if e.IsDir() || id == e.Name() || !reMemoryID.MatchString(id) {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		t, _ := time.ParseInLocation("20060102-150405", id[:15], time.Local)
		out = append(out, MemoryNote{ID: id, Text: strings.TrimSpace(string(b)), Saved: t})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// LoadMemory returns the newest notes that fit in maxChars, oldest first,
// each as "[id] text" so the model can change or forget one by its id.
func LoadMemory(dir string, maxChars int) []string {
	notes := MemoryNotes(dir)
	var out []string
	total := 0
	for i := len(notes) - 1; i >= 0; i-- {
		if total+len(notes[i].Text) > maxChars {
			break
		}
		total += len(notes[i].Text)
		out = append([]string{"[" + notes[i].ID + "] " + notes[i].Text}, out...)
	}
	return out
}

// SaveMemoryNote saves a new note and returns its id.
func SaveMemoryNote(dir, text string) (string, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "", fmt.Errorf("a memory needs some text")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	id := time.Now().Format("20060102-150405")
	for n := 2; ; n++ { // two saved in the same second get ids of their own
		if _, err := os.Stat(filepath.Join(dir, id+".md")); os.IsNotExist(err) {
			break
		}
		id = time.Now().Format("20060102-150405") + fmt.Sprintf("-%d", n)
	}
	return id, os.WriteFile(filepath.Join(dir, id+".md"), []byte(text+"\n"), 0o600)
}

// memoryPath is the file of an existing note, or an error naming the id.
func memoryPath(dir, id string) (string, error) {
	id = strings.Trim(strings.TrimSpace(id), "[]")
	p := filepath.Join(dir, id+".md")
	if !reMemoryID.MatchString(id) {
		return "", fmt.Errorf("no memory %q: give the id shown in brackets under Memory", id)
	}
	if _, err := os.Stat(p); err != nil {
		return "", fmt.Errorf("no memory %q", id)
	}
	return p, nil
}

// UpdateMemoryNote replaces a note's text and returns what it said before.
func UpdateMemoryNote(dir, id, text string) (string, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "", fmt.Errorf("a memory needs some text; to forget it, delete it")
	}
	p, err := memoryPath(dir, id)
	if err != nil {
		return "", err
	}
	old, _ := os.ReadFile(p)
	return strings.TrimSpace(string(old)), os.WriteFile(p, []byte(text+"\n"), 0o600)
}

// DeleteMemoryNote forgets a note and returns what it said.
func DeleteMemoryNote(dir, id string) (string, error) {
	p, err := memoryPath(dir, id)
	if err != nil {
		return "", err
	}
	old, _ := os.ReadFile(p)
	return strings.TrimSpace(string(old)), os.Remove(p)
}

// ---- save_memory --------------------------------------------------------------

type SaveMemory struct{}

func (SaveMemory) Name() string { return "save_memory" }
func (SaveMemory) Description() string {
	return "Remember one fact about this project or the user for later sessions (a preference, a decision, a command that works). To change a memory listed under Memory, give its id and the new fact; to forget one that is wrong or out of date, give its id and delete: true. The user sees every save, change and deletion."
}
func (SaveMemory) Schema() map[string]any {
	return schema(nil, map[string]any{
		"fact":   prop("string", "The fact, in one or two sentences (new, or the new text of the memory with this id)."),
		"id":     prop("string", "To change or forget a memory: its id, as shown in brackets under Memory."),
		"delete": prop("boolean", "With id: forget that memory."),
	})
}

func (SaveMemory) Run(ctx context.Context, env *Env, args map[string]any) Result {
	if env.MemDir == "" {
		return errResult("memory is not available")
	}
	fact, id := strings.TrimSpace(str(args, "fact")), strings.TrimSpace(str(args, "id"))
	switch {
	case id != "" && boolean(args, "delete"):
		old, err := DeleteMemoryNote(env.MemDir, id)
		if err != nil {
			return errResult("%v", err)
		}
		return Result{Content: "Forgot memory " + id + ".", Display: "deleted · " + firstLine(old, 70)}
	case id != "":
		if _, err := UpdateMemoryNote(env.MemDir, id, fact); err != nil {
			return errResult("%v", err)
		}
		return Result{Content: "Memory " + id + " changed.", Display: "updated · " + firstLine(fact, 70)}
	case fact == "":
		return errResult("give the fact to remember (or an id, to change or forget a memory)")
	}
	newID, err := SaveMemoryNote(env.MemDir, fact)
	if err != nil {
		return errResult("cannot save: %v", err)
	}
	return Result{Content: "Saved to memory as " + newID + ".", Display: "saved · " + firstLine(fact, 70)}
}

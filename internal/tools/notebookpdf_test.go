package tools

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

const notebook = `{
 "cells": [
  {
   "cell_type": "code",
   "execution_count": 1,
   "metadata": {},
   "outputs": [
    {
     "data": {
      "image/png": "%IMAGE%",
      "text/plain": [
       "<Figure size 640x480 with 1 Axes>"
      ]
     },
     "metadata": {},
     "output_type": "display_data"
    }
   ],
   "source": [
    "import matplotlib.pyplot as plt\n",
    "plt.plot([1, 2, 3])"
   ]
  },
  {
   "cell_type": "markdown",
   "metadata": {},
   "source": [
    "%LONGSOURCE%"
   ]
  }
 ],
 "metadata": {},
 "nbformat": 4,
 "nbformat_minor": 5
}
`

// A notebook is read with its long outputs named, not shown, line for
// line as in the file, so a source line can be edited from the read.
func TestReadNotebookLeavesOutLongOutputs(t *testing.T) {
	env := newEnv(t)
	image := strings.Repeat("iVBORw0KGgo", 1000)
	longSource := strings.Repeat("s", 2500) // sources are kept, however long
	text := strings.ReplaceAll(strings.ReplaceAll(notebook, "%IMAGE%", image), "%LONGSOURCE%", longSource)
	p := filepath.Join(env.Root, "plot.ipynb")
	os.WriteFile(p, []byte(text), 0o644)
	r := run(t, env, ReadFile{}, map[string]any{"file_path": "plot.ipynb"})
	if r.IsError || !strings.HasPrefix(r.Content, notebookNote+"\n\n1\t{\n") {
		t.Fatalf("%.300s", r.Content)
	}
	if !strings.Contains(r.Content, "\n10\t      \"image/png\": \"<omitted: 11000 characters of output>\",\n") || strings.Contains(r.Content, "iVBORw0KGgo") {
		t.Fatalf("the picture is named:\n%.1500s", r.Content)
	}
	if !strings.Contains(r.Content, "\n12\t       \"<Figure size 640x480 with 1 Axes>\"\n") || !strings.Contains(r.Content, "\n21\t    \"plt.plot([1, 2, 3])\"\n") {
		t.Fatalf("short outputs and sources are as in the file:\n%.1500s", r.Content)
	}
	if !strings.Contains(r.Content, "\n28\t    \""+longSource[:100]) {
		t.Fatal("a long source line is not an output")
	}
	if r.Display != "plot.ipynb · 35 lines" {
		t.Fatalf("display %q", r.Display)
	}
	if r := run(t, env, Edit{}, map[string]any{"file_path": "plot.ipynb", "old_string": `"plt.plot([1, 2, 3])"`, "new_string": `"plt.plot([3, 2, 1])"`}); r.IsError {
		t.Fatalf("edit after the read: %s", r.Content)
	}
	if b, _ := os.ReadFile(p); !strings.Contains(string(b), image) || !strings.Contains(string(b), "plt.plot([3, 2, 1])") {
		t.Fatal("the edit kept the outputs")
	}
	// A notebook with nothing long is read as it is.
	os.WriteFile(p, []byte(strings.ReplaceAll(strings.ReplaceAll(notebook, "%IMAGE%", "abc"), "%LONGSOURCE%", "x")), 0o644)
	if r := run(t, env, ReadFile{}, map[string]any{"file_path": "plot.ipynb"}); strings.Contains(r.Content, "omitted") {
		t.Fatalf("nothing to leave out: %.200s", r.Content)
	}
}

// What read_file shows of a notebook cannot be written back with
// write_file: the markers would take the place of the outputs they name.
// A notebook that holds such text itself is written as usual.
func TestWriteNotebookRefusesOmittedMarkers(t *testing.T) {
	env := newEnv(t)
	image := strings.Repeat("iVBORw0KGgo", 1000)
	text := strings.ReplaceAll(strings.ReplaceAll(notebook, "%IMAGE%", image), "%LONGSOURCE%", "x")
	p := filepath.Join(env.Root, "plot.ipynb")
	os.WriteFile(p, []byte(text), 0o644)
	r := run(t, env, ReadFile{}, map[string]any{"file_path": "plot.ipynb"})
	if !strings.HasPrefix(r.Content, notebookNote) || !strings.Contains(notebookNote, "change cells with edit") {
		t.Fatalf("the note says how to change cells: %.300s", r.Content)
	}
	body := regexp.MustCompile(`(?m)^\d+\t`).ReplaceAllString(strings.TrimPrefix(r.Content, notebookNote+"\n\n"), "")
	body = strings.Replace(body, "plt.plot([1, 2, 3])", "plt.plot([1, 2, 4])", 1)
	r = run(t, env, WriteFile{}, map[string]any{"file_path": "plot.ipynb", "content": body})
	if !r.IsError || r.Content != "plot.ipynb: the content holds the markers read_file shows in place of long outputs, so writing it would delete those outputs; change cells with edit instead" {
		t.Fatalf("write back: %+v", r)
	}
	if b, _ := os.ReadFile(p); string(b) != text {
		t.Fatal("the notebook changed")
	}
	// A notebook whose own text holds a marker, and nothing long.
	own := strings.ReplaceAll(strings.ReplaceAll(notebook, "%IMAGE%", "abc"), "%LONGSOURCE%", "read_file shows <omitted: 12 characters of output>")
	os.WriteFile(p, []byte(own), 0o644)
	run(t, env, ReadFile{}, map[string]any{"file_path": "plot.ipynb"})
	changed := strings.Replace(own, "plt.plot([1, 2, 3])", "plt.plot([1, 2, 4])", 1)
	if r := run(t, env, WriteFile{}, map[string]any{"file_path": "plot.ipynb", "content": changed}); r.IsError {
		t.Fatalf("a marker the file holds: %s", r.Content)
	}
	// A new notebook is not a read one written back.
	if r := run(t, env, WriteFile{}, map[string]any{"file_path": "new.ipynb", "content": body}); r.IsError {
		t.Fatalf("a new notebook: %s", r.Content)
	}
}

// An output of any length is left out, however long its line: the rest
// of the notebook is read, and its sources shown.
func TestReadNotebookWithAnOutputOver8MB(t *testing.T) {
	env := newEnv(t)
	image := strings.Repeat("iVBORw0KGgo", 900000)
	text := strings.ReplaceAll(strings.ReplaceAll(notebook, "%IMAGE%", image), "%LONGSOURCE%", "x")
	os.WriteFile(filepath.Join(env.Root, "plot.ipynb"), []byte(text), 0o644)
	r := run(t, env, ReadFile{}, map[string]any{"file_path": "plot.ipynb"})
	if r.IsError || !strings.HasPrefix(r.Content, notebookNote+"\n\n1\t{\n") || r.Display != "plot.ipynb · 35 lines" {
		t.Fatalf("%.300s\n%s", r.Content, r.Display)
	}
	if !strings.Contains(r.Content, "\n10\t      \"image/png\": \"<omitted: 9900000 characters of output>\",\n") || !strings.Contains(r.Content, "\n21\t    \"plt.plot([1, 2, 3])\"\n") || !strings.Contains(r.Content, "\n35\t}\n") {
		t.Fatalf("the whole notebook is read:\n%.1500s", r.Content)
	}
	if r := run(t, env, Edit{}, map[string]any{"file_path": "plot.ipynb", "old_string": `"plt.plot([1, 2, 3])"`, "new_string": `"plt.plot([3, 2, 1])"`}); r.IsError {
		t.Fatalf("edit after the read: %s", r.Content)
	}
}

// A PDF needs pdftotext: without it the model is told not to install it;
// with it the pages come back as text, offset and limit counting pages.
func TestReadPDF(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in pdftotext is a shell script")
	}
	env := newEnv(t)
	os.WriteFile(filepath.Join(env.Root, "spec.pdf"), []byte("%PDF-1.4 fake"), 0o644)
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	r := run(t, env, ReadFile{}, map[string]any{"file_path": "spec.pdf"})
	if !r.IsError || r.Content != "reading a PDF needs pdftotext (poppler-utils), which is not installed here; do not install it: ask the user for the text" {
		t.Fatalf("no pdftotext: %+v", r)
	}
	args := filepath.Join(bin, "args.txt")
	script := "#!/bin/sh\necho \"$@\" > '" + args + "'\nprintf 'Title page\\n\\fSecond page text\\n\\f'\n"
	os.WriteFile(filepath.Join(bin, "pdftotext"), []byte(script), 0o755)
	r = run(t, env, ReadFile{}, map[string]any{"file_path": "spec.pdf", "offset": 4, "limit": 2})
	if r.IsError || r.Content != "[page 5]\nTitle page\n\n[page 6]\nSecond page text" || r.Display != "spec.pdf · PDF pages 5-6" {
		t.Fatalf("with pdftotext: %+v", r)
	}
	if b, _ := os.ReadFile(args); !strings.HasPrefix(string(b), "-layout -f 5 -l 6 ") || !strings.HasSuffix(strings.TrimSpace(string(b)), "spec.pdf -") {
		t.Fatalf("pdftotext was given %q", b)
	}
	run(t, env, ReadFile{}, map[string]any{"file_path": "spec.pdf"})
	if b, _ := os.ReadFile(args); !strings.HasPrefix(string(b), "-layout -f 1 -l 20 ") {
		t.Fatalf("the first 20 pages by default: %q", b)
	}
	if read, _ := env.State.ReadUnchanged(filepath.Join(env.Root, "spec.pdf")); read {
		t.Fatal("a PDF cannot be edited, so it is never marked read")
	}
	os.WriteFile(filepath.Join(bin, "pdftotext"), []byte("#!/bin/sh\necho 'Wrong page range given' >&2\nexit 99\n"), 0o755)
	if r := run(t, env, ReadFile{}, map[string]any{"file_path": "spec.pdf", "offset": 90}); !r.IsError || r.Content != "spec.pdf: pdftotext could not read it: Wrong page range given" {
		t.Fatalf("a page past the end: %+v", r)
	}
}

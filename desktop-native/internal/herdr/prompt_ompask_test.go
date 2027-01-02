package herdr

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ompAskWant is what testdata/omp-ask-screens/ask.json says a screen of the
// real omp's ask form reads as; null: nothing to answer on it. The phones'
// OmpAskTests read the same.
type ompAskWant struct {
	Header     string             `json:"header,omitempty"`
	Question   string             `json:"question,omitempty"`
	Detail     []string           `json:"detail,omitempty"`
	Raw        string             `json:"raw,omitempty"`
	Cursor     int                `json:"cursor"`
	Options    []ompAskWantOption `json:"options"`
	Submit     string             `json:"submit,omitempty"`
	SubmitKeys [][]string         `json:"submitKeys,omitempty"`
	CancelKeys [][]string         `json:"cancelKeys"`
}

type ompAskWantOption struct {
	Label    string     `json:"label"`
	Detail   string     `json:"detail,omitempty"`
	Keys     [][]string `json:"keys,omitempty"`
	Selected bool       `json:"selected,omitempty"`
	Checked  *bool      `json:"checked,omitempty"`
	// Erase and Done: the row takes the user's words.
	Erase *int       `json:"erase,omitempty"`
	Done  [][]string `json:"done,omitempty"`
}

func ompAskReads(p *PendingPrompt) *ompAskWant {
	if p == nil {
		return nil
	}
	w := &ompAskWant{Cursor: p.Cursor, SubmitKeys: p.SubmitKeys, CancelKeys: p.CancelKeys}
	if p.Header != nil {
		w.Header = *p.Header
	}
	if p.Question != nil {
		w.Question = *p.Question
	}
	if p.Context != nil {
		w.Detail = p.Context.Detail
		if p.Context.Raw != nil {
			w.Raw = *p.Context.Raw
		}
	}
	if p.Submit != nil {
		w.Submit = p.Submit.Label
	}
	for _, o := range p.Options {
		row := ompAskWantOption{Label: o.Label, Detail: o.Detail, Keys: o.Keys, Selected: o.Selected, Checked: o.Checked}
		if o.Write != nil {
			row.Erase, row.Done = &o.Write.Erase, o.Write.Done
		}
		w.Options = append(w.Options, row)
	}
	return w
}

func ompAskJSON(t *testing.T, v any) string {
	t.Helper()
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	if err := e.Encode(v); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func ompAskScreen(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata/omp-ask-screens", name+".txt"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// omp's own ask tool shows a form above its composer; the chat showed no
// question at all (GitHub: #1635).
func TestOmpAskReads(t *testing.T) {
	b, err := os.ReadFile("testdata/omp-ask-screens/ask.json")
	if err != nil {
		t.Fatal(err)
	}
	var want map[string]*ompAskWant
	if err := json.Unmarshal(b, &want); err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob("testdata/omp-ask-screens/*.txt")
	if len(files) != len(want) {
		t.Errorf("%d screens, ask.json tells of %d", len(files), len(want))
	}
	for name, w := range want {
		screen := ompAskScreen(t, name)
		ompAskIs(t, name, screen, w)
		if name == "radio" || name == "radio-folded" {
			// omp's plain look: only the frame is its own.
			plain := strings.NewReplacer("╭", "+", "╮", "+", "╰", "+", "╯", "+", "─", "-", "│", "|").Replace(screen)
			ompAskIs(t, name+" in plain letters", plain, w)
			ompAskIs(t, name+" with a time limit", strings.NewReplacer("─ Ask ──────", "─ Ask (29s) ", "Ask hidden:", "Ask (29s) hidden:").Replace(screen), w)
		}
	}
}

func ompAskIs(t *testing.T, name, screen string, w *ompAskWant) {
	t.Helper()
	p := ParsePrompt(screen)
	if got, want := ompAskJSON(t, ompAskReads(p)), ompAskJSON(t, w); got != want {
		t.Errorf("%s reads as\n%s\nwant\n%s", name, got, want)
	}
	if ScreenDialog(screen) != (w != nil) || w != nil && InputBoxShows(screen) {
		t.Errorf("%s: dialog %v, input box %v", name, ScreenDialog(screen), InputBoxShows(screen))
	}
	if p == nil {
		return
	}
	if !p.Bare || !p.Cancel || p.SubmitEmpty != (p.Submit != nil) {
		t.Errorf("%s: bare %v, cancel %v, submit empty %v", name, p.Bare, p.Cancel, p.SubmitEmpty)
	}
	for i, o := range p.Options {
		if p.IsFreeText(i) != (o.Write != nil) {
			t.Errorf("%s: %q takes words: %v", name, o.Label, p.IsFreeText(i))
		}
	}
}

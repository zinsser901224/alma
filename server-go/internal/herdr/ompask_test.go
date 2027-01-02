package herdr

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const ompAskScreens = "../../../desktop-native/internal/herdr/testdata/omp-ask-screens/"

// ompAskSays is what ask.json tells of a screen; the desktop app and the
// phones read the same list.
type ompAskSays struct {
	Header, Question string
	Detail           []string
	Raw              string
	Cursor           int
	Options          []struct {
		Label, Detail string
		Keys          [][]string
		Checked       *bool
		Erase         *int
		Done          [][]string
	}
	Submit     string
	SubmitKeys [][]string
}

// A form of omp's ask tool waits on the person, and is no yes or no
// (GitHub: #1635).
func TestOmpAskScreens(t *testing.T) {
	b, err := os.ReadFile(ompAskScreens + "ask.json")
	if err != nil {
		t.Skip("no desktop-native beside this copy")
	}
	var want map[string]*ompAskSays
	if err := json.Unmarshal(b, &want); err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(ompAskScreens + "*.txt")
	if len(files) != len(want) || len(files) == 0 {
		t.Errorf("%d screens, ask.json tells of %d", len(files), len(want))
	}
	// The reminder a blocked agent sends; the row that scrolls is no answer.
	for name, says := range map[string]string{
		"radio":        "Where should the cart be kept? SQLite file - one file, no se… / Redis - shared between servers / Memory only - lost on restart",
		"radio-folded": "Where should the cart be kept?",
		"form-list":    "Region United States",
	} {
		b, err := os.ReadFile(ompAskScreens + name + ".txt")
		if err != nil {
			t.Fatal(err)
		}
		if got := AlertAsk(string(b)); got != says {
			t.Errorf("%s: reminds of %q, want %q", name, got, says)
		}
	}
	for name, w := range want {
		b, err := os.ReadFile(ompAskScreens + name + ".txt")
		if err != nil {
			t.Fatal(err)
		}
		screen := string(b)
		asks := w != nil
		if WaitsOnPerson(screen) != asks || ShowsChoice(screen) != asks || DialogShows(screen) != asks || asks && InputBoxShows(screen) {
			t.Errorf("%s: waits %v, choice %v, dialog %v, input box %v", name, WaitsOnPerson(screen), ShowsChoice(screen), DialogShows(screen), InputBoxShows(screen))
		}
		if p := ParsePermissionPrompt(screen); p != nil {
			t.Errorf("%s: %q can be answered with yes or no", name, p.Question)
		}
		p := parsePrompt(screen)
		if !asks || p == nil {
			if asks || p != nil {
				t.Errorf("%s: prompt %v", name, p)
			}
			continue
		}
		raw, question, cursor := "", "", -1
		if p.context.raw != nil {
			raw = *p.context.raw
		}
		if p.question != nil {
			question = *p.question
		}
		if p.cursor != nil {
			cursor = *p.cursor
		}
		if p.context.title != w.Header || question != w.Question || raw != w.Raw || cursor != w.Cursor || strings.Join(p.context.detail, "\n") != strings.Join(w.Detail, "\n") || len(p.options) != len(w.Options) {
			t.Errorf("%s: %q, %q, %q, raw %q, cursor %d, %d options", name, p.context.title, question, p.context.detail, raw, cursor, len(p.options))
			continue
		}
		for i, o := range p.options {
			x := w.Options[i]
			if o.label != x.Label || o.detail != x.Detail || !reflect.DeepEqual(o.keys, x.Keys) || !reflect.DeepEqual(o.checked, x.Checked) || (o.write != nil) != (x.Erase != nil) || isFreeText(p, i) != (x.Erase != nil) {
				t.Errorf("%s: option %d is %+v, want %+v", name, i+1, o, x)
			} else if o.write != nil && (o.write.erase != *x.Erase || !reflect.DeepEqual(o.write.done, x.Done)) {
				t.Errorf("%s: option %d takes words as %+v", name, i+1, *o.write)
			}
		}
		if (p.submit != nil) != (w.Submit != "") || p.submit != nil && (p.submit.label != w.Submit || !reflect.DeepEqual(p.submit.keys, w.SubmitKeys)) {
			t.Errorf("%s: submit %+v, want %s %v", name, p.submit, w.Submit, w.SubmitKeys)
		}
	}
	b, _ = os.ReadFile(ompAskScreens + "radio.txt")
	if got := AlertAsk(string(b)); !strings.HasPrefix(got, "Where should the cart be kept? ") || !strings.Contains(got, "Redis") || strings.Contains(got, "Type something") {
		t.Errorf("the notification says %q", got)
	}
	b, _ = os.ReadFile(ompAskScreens + "boxes.txt")
	words := "a smoke test"
	steps, why := answerSteps(parsePrompt(string(b)), 4, &words, false)
	if len(steps) != 2 || why != "" || !steps[1].isText {
		t.Errorf("own words go as %+v %s", steps, why)
	}
}

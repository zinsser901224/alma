package herdr

import (
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// The card for hooks to review says what Codex 0.180 shows on its real
// screens, and presses what moves it there. hooks-review.json says what each
// reads as; the phones' tests read the same one (GitHub: #1353).
func TestCodexHooksReads(t *testing.T) {
	b, err := os.ReadFile("testdata/codex-screens/hooks-review.json")
	if err != nil {
		t.Fatal(err)
	}
	var screens map[string]struct {
		Header, Question, Command string
		Detail                    []string
		Options                   []struct {
			Label string
			Keys  [][]string
		}
	}
	if err := json.Unmarshal(b, &screens); err != nil {
		t.Fatal(err)
	}
	if len(screens) < 8 {
		t.Fatalf("%d screens", len(screens))
	}
	for name, want := range screens {
		t.Run(name, func(t *testing.T) {
			screen := codexApprovalScreen(t, name)
			p := ParsePrompt(screen)
			if p == nil {
				t.Fatal("no prompt read")
			}
			if !ScreenDialog(screen) || !CodexPanelOpen(screen) || !CodexPanelAsks(screen, p) {
				t.Error("the card does not come up")
			}
			if strOf(p.Header) != want.Header || strOf(p.Question) != want.Question {
				t.Errorf("header %q, question %q", strOf(p.Header), strOf(p.Question))
			}
			ctx := p.Context
			if ctx == nil {
				ctx = &PromptContext{}
			}
			if !slices.Equal(ctx.Detail, want.Detail) {
				t.Errorf("detail %q", ctx.Detail)
			}
			if got := strOf(ctx.Command); got != want.Command {
				t.Errorf("command %q", got)
			}
			if len(p.Options) != len(want.Options) {
				t.Fatalf("choices %+v", p.Options)
			}
			for i, o := range p.Options {
				if o.Label != want.Options[i].Label || !reflect.DeepEqual(o.Keys, want.Options[i].Keys) || o.Number != chatItoa(i+1) {
					t.Errorf("choice %d: %+v", i, o)
				}
			}
			if !p.Bare || !p.Cancel || p.Cursor != -1 {
				t.Errorf("bare %v, cancel %v, cursor %d", p.Bare, p.Cancel, p.Cursor)
			}
		})
	}
}

// With nothing left to trust the panel waits for nobody.
func TestCodexHooksNothingToReview(t *testing.T) {
	for _, name := range []string{"hooks", "hooks-trusted", "hooks-none"} {
		screen := codexApprovalScreen(t, name)
		if p := codexHooks(strings.Split(screen, "\n")); p != nil {
			t.Errorf("%s: %+v", name, p)
		}
		if p := ParsePrompt(screen); CodexPanelAsks(screen, p) {
			t.Errorf("%s asks: %+v", name, p)
		}
	}
	// The same words higher up are only talk.
	if p := codexHooks(strings.Split(codexApprovalScreen(t, "hooks-two")+"\n› Write tests\n", "\n")); p != nil {
		t.Errorf("read under the input box: %+v", p)
	}
}

// What these pages look like when a hook stands over the cursor, or out of
// sight, with the events in the middle of the list.
func TestCodexHooksMoves(t *testing.T) {
	at := func(name string) string { return codexApprovalScreen(t, name) }
	keys := func(screen string, i int) [][]string {
		p := ParsePrompt(screen)
		if p == nil || len(p.Options) <= i {
			t.Fatalf("read %+v", p)
		}
		return p.Options[i].Keys
	}
	last := strings.NewReplacer("› [!]  1", "  [!]  1", "  [!]  2", "› [!]  2").Replace(at("hooks-two"))
	if got := keys(last, 0); !reflect.DeepEqual(got, [][]string{{"t"}, {"up"}}) {
		t.Errorf("trusted, one over it: %v", got)
	}
	if got := keys(last, 1); !reflect.DeepEqual(got, [][]string{{"esc"}}) {
		t.Errorf("passed over the last: %v", got)
	}
	hidden := strings.Replace(strings.Replace(at("hooks-two"), "2 hooks", "9 hooks", 1), "  [!]  2  Unnamed hook · new\n", "  [x]  2  Unnamed hook\n↓\n", 1)
	if got := keys(hidden, 1); !reflect.DeepEqual(got, [][]string{{"down", "down"}}) {
		t.Errorf("more under the last row: %v", got)
	}
	// Interrupt is the twelfth event: eleven rows up, and round to the end.
	middle := strings.Replace(at("hooks-list-middle"), "2 hooks need", "3 hooks need", 1)
	if got := keys(middle, 2); !reflect.DeepEqual(got, [][]string{MoveKeys(-12)}) {
		t.Errorf("more from the middle: %v", got)
	}
	long := strings.Replace(at("hooks-two"), "  Command   python3 .codex/hooks/guard.py\n", "  Command   "+strings.Repeat("x", 49)+"\n            "+strings.Repeat("x", 9)+"\n", 1)
	if p := ParsePrompt(long); p == nil || strOf(p.Context.Command) != strings.Repeat("x", 58) {
		t.Errorf("a word longer than a row: %+v", p)
	}
	named := strings.Replace(at("hooks-two"), "1  Unnamed hook · new", "1  Format on save · modified", 1)
	if p := ParsePrompt(named); p == nil || p.Context.Detail[0] != "Format on save" {
		t.Errorf("a hook with a name: %+v", p)
	}
}

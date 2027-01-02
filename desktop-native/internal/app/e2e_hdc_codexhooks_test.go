//go:build e2e

package app

// Codex's /hooks panel with hooks to review: the chat had no button that
// trusts one (GitHub: #1353). A card walks through them, and is gone when
// nothing is left.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestE2EHdcCodexHooks(t *testing.T) {
	for _, name := range []string{"light", "dark"} {
		t.Run(name, func(t *testing.T) { testE2EHdcCodexHooks(t, name == "dark", name) })
	}
}

func testE2EHdcCodexHooks(t *testing.T, dark bool, name string) {
	var screen atomic.Value
	show := func(name string) {
		b, err := os.ReadFile(filepath.Join("..", "herdr", "testdata", "codex-screens", name+".txt"))
		if err != nil {
			t.Fatal(err)
		}
		screen.Store(string(b))
	}
	show("hooks-list")
	hdcE2EScreen = func(id, text string) string {
		if id == "p2" {
			return screen.Load().(string)
		}
		return text
	}
	hdcE2EFixture = func(fx *hdcFixture) {
		for i := range fx.Snapshot.Panes {
			if fx.Snapshot.Panes[i].PaneID == "p2" {
				fx.Snapshot.Panes[i].Agent = "codex"
				fx.Snapshot.Panes[i].Session.Agent = "codex"
				fx.Snapshot.Panes[i].Status = "idle"
			}
		}
		fx.Chats["p2"] = json.RawMessage(`{"page":{"start":0,"end":2,"items":[{"id":"u1","kind":"user","text":"Add a check that runs before every command.","time":"2027-01-02T06:00:00Z"},{"id":"a1","kind":"assistant","text":"The hooks are in .codex/hooks.json. Codex runs them once you trust them.","time":"2027-01-02T06:00:05Z"}]},"queued":[],"settings":{"cwd":"/Users/me/alma"},"home":"/Users/me"}`)
	}
	keys := make(chan string, 16)
	hdcE2ERPC = func(method string, params map[string]any) {
		if method == "pane.send_keys" {
			keys <- fmt.Sprint(params["keys"])
		}
	}
	t.Cleanup(func() { hdcE2EFixture, hdcE2ERPC, hdcE2EScreen = nil, nil, nil })
	e := hdcE2ESetup(t, dark)
	e.cur = "p2"
	tt := e.tt
	t.Cleanup(func() {
		if t.Failed() {
			t.Log("texts:", strings.Join(tt.Texts(), " | "))
		}
	})
	sent := func(want ...string) {
		t.Helper()
		for _, w := range want {
			e.until(t, "the keys "+w, func() bool { return len(keys) > 0 })
			if got := <-keys; got != w {
				t.Fatalf("sent %s, not %s", got, w)
			}
		}
	}
	tt.Frame()
	e.until(t, "the events to review", func() bool {
		return tt.HasText("5 hooks need review before they can run.") && tt.HasText("PreToolUse (2)") && tt.HasText("Trust all")
	})
	tt.Move(640, 5)
	e.idle(900 * time.Millisecond)
	shot(t, tt, "hdc-codex-hooks-"+name)
	tt.Click("SessionStart")
	sent("[down down down down down enter]")

	show("hooks-two")
	e.until(t, "the first hook", func() bool {
		return tt.HasText("PreToolUse hooks") && tt.HasText("python3 .codex/hooks/guard.py") && tt.HasText("Trust this hook")
	})
	e.idle(600 * time.Millisecond)
	shot(t, tt, "hdc-codex-hooks-two-"+name)
	tt.Click("Trust this hook")
	sent("[t]", "[down]")

	show("hooks-long")
	e.until(t, "a long command", func() bool { return tt.HasText("UserPromptSubmit hooks") && tt.HasText("--timeout 20") })
	e.idle(600 * time.Millisecond)
	shot(t, tt, "hdc-codex-hooks-long-"+name)
	tt.Click("Don't trust")
	sent("[esc]")

	show("hooks-trusted")
	e.until(t, "the card gone", func() bool { return !tt.HasText("Trust this hook") && !tt.HasText("Don't trust") })
}

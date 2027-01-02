//go:build e2e

package app

// The form omp's own ask tool shows: the chat had no question to answer
// (GitHub: #1635).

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

func TestE2EHdcOmpAsk(t *testing.T) {
	for _, name := range []string{"light", "dark"} {
		t.Run(name, func(t *testing.T) { testE2EHdcOmpAsk(t, name == "dark", name) })
	}
}

func testE2EHdcOmpAsk(t *testing.T, dark bool, name string) {
	var screen atomic.Value
	show := func(name string) {
		b, err := os.ReadFile(filepath.Join("..", "herdr", "testdata", "omp-ask-screens", name+".txt"))
		if err != nil {
			t.Fatal(err)
		}
		screen.Store(string(b))
	}
	show("radio")
	hdcE2EScreen = func(id, text string) string {
		if id == "p2" {
			return screen.Load().(string)
		}
		return text
	}
	hdcE2EFixture = func(fx *hdcFixture) {
		for i := range fx.Snapshot.Panes {
			if fx.Snapshot.Panes[i].PaneID == "p2" {
				fx.Snapshot.Panes[i].Agent = "omp"
				fx.Snapshot.Panes[i].Session.Agent = "pi" // herdr files omp's sessions under pi
				fx.Snapshot.Panes[i].Status = "idle"
			}
		}
		fx.Chats["p2"] = json.RawMessage(`{"page":{"start":0,"end":2,"items":[{"id":"u1","kind":"user","text":"Plan the cart for the shop.","time":"2027-01-02T06:00:00Z"},{"id":"a1","kind":"assistant","text":"I need a few answers before I write the plan.","time":"2027-01-02T06:00:05Z"}]},"queued":[],"settings":{"cwd":"/Users/me/alma"},"home":"/Users/me"}`)
	}
	keys := make(chan string, 16)
	hdcE2ERPC = func(method string, params map[string]any) {
		if method == "pane.send_keys" {
			keys <- fmt.Sprint(params["keys"])
		}
		if method == "pane.send_text" {
			keys <- fmt.Sprint(params["text"])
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
	e.until(t, "the question", func() bool {
		return tt.HasText("Where should the cart be kept?") && tt.HasText("Redis - shared between servers") && !tt.HasText("Submit")
	})
	tt.Move(640, 5)
	e.idle(900 * time.Millisecond)
	shot(t, tt, "hdc-omp-ask-"+name)
	tt.Click("Redis - shared between servers")
	sent("[down enter]")

	show("boxes")
	e.until(t, "boxes to tick", func() bool { return tt.HasText("Type check") && tt.HasText("Submit") })
	e.idle(600 * time.Millisecond)
	shot(t, tt, "hdc-omp-ask-boxes-"+name)
	tt.Click("Submit")
	sent("[tab]", "[enter]")

	show("form-radio")
	e.until(t, "one of several", func() bool { return tt.HasText("Memory only") && tt.HasText("Next") })
	e.idle(600 * time.Millisecond)
	shot(t, tt, "hdc-omp-ask-form-"+name)
	// Words typed on the card go with its button as well.
	tt.Click("Type something")
	e.idle(300 * time.Millisecond)
	tt.Type("Postgres")
	e.idle(300 * time.Millisecond)
	shot(t, tt, "hdc-omp-ask-words-"+name)
	tt.Click("Next")
	sent("[down down]", "Postgres", "[enter]")

	show("form-review")
	e.until(t, "the answers", func() bool { return tt.HasText("Send these answers?") && tt.HasText("Submit") })
	e.idle(600 * time.Millisecond)
	shot(t, tt, "hdc-omp-ask-review-"+name)
	tt.Click("Submit")
	sent("[enter]")

	show("radio-folded")
	e.until(t, "the folded form", func() bool { return tt.HasText("Show more choices") })
	e.idle(600 * time.Millisecond)
	shot(t, tt, "hdc-omp-ask-folded-"+name)
	tt.Click("Show more choices")
	sent("[shift+tab]", "[enter]")

	show("text-sent")
	e.until(t, "the card gone", func() bool { return !tt.HasText("Show more choices") })
}

package app

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

type hdsTwoRemote struct{}

func (hdsTwoRemote) Info() (string, bool, []herdr.RemoteHost, error) {
	return "tok", true, []herdr.RemoteHost{{ID: "studio", Label: "Studio"}}, nil
}
func (hdsTwoRemote) Status(string) (herdr.TunnelStatus, error) {
	return herdr.TunnelStatus{State: herdr.TunnelReady}, nil
}
func (hdsTwoRemote) Connect(string) error   { return nil }
func (hdsTwoRemote) Reconnect(string) error { return nil }

// hdsTwoComputers is the whole window with this Mac and the Studio, each
// with the workspaces alma and docs, and All computers listed.
func hdsTwoComputers(t *testing.T) (*App, *ui.Tester, func(int)) {
	t.Helper()
	prev := i18n.Language()
	i18n.SetLanguage("en")
	t.Cleanup(func() { i18n.SetLanguage(prev) })
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	f := &hdsAgentsFake{second: true}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.URL.Path = strings.TrimPrefix(r.URL.Path, "/api/herdr-remote/tok/studio")
		if !f.serve(w, r) {
			w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(srv.Close)
	a, _ := liveApp()
	ch := make(chan func(), 1024)
	a.post = func(fn func()) { ch <- fn }
	a.hds.reg = herdr.NewRegistry(srv.URL, hdsTwoRemote{}, hdsPrefs{})
	a.hds.watched = map[string]bool{}
	t.Cleanup(a.hds.reg.Close)
	a.hds.reg.Subscribe(func() { a.update(func() {}) })
	a.hds.reg.Refresh()
	tt := ui.NewTester(a.View, 1200, 760)
	tt.SetScale(2)
	frames := func(n int) {
		for range n {
			for drained := false; !drained; {
				select {
				case fn := <-ch:
					fn()
				default:
					drained = true
				}
			}
			tt.Advance(8 * time.Millisecond)
			tt.Frame()
		}
	}
	frames(1)
	a.navigate(a.hdsSidePath(true))
	a.hdsSetAllHosts(true)
	ready := func() bool {
		if a.hds.reg == nil {
			return false
		}
		for _, id := range []string{herdr.LocalHostID, "studio"} {
			hs := a.hdsOnHost(a.hdsSelected(), id)
			if hs.Host == nil || hs.Host.ID != id || !hs.State.HerdrOnline || len(hs.State.Snapshot.Workspaces) != 2 {
				return false
			}
			if hs.State.Installed == nil {
				return false
			}
		}
		return true
	}
	for end := time.Now().Add(15 * time.Second); !ready(); {
		if time.Now().After(end) {
			t.Fatal("the two computers never came online")
		}
		frames(5)
		time.Sleep(10 * time.Millisecond)
	}
	frames(80)
	return a, tt, frames
}

// Every new chat in All computers says which computer it is for, and can
// be turned to another one (GitHub: #1360).
func TestHdsNewChatNamesItsComputer(t *testing.T) {
	a, tt, frames := hdsTwoComputers(t)
	here := hdsHostName(nil)
	shot := func(name string) {
		for _, dark := range []bool{false, true} {
			tt.SetDark(dark)
			frames(60)
			hdsAgentsShot(t, tt, fmt.Sprintf("%s-%s", name, map[bool]string{false: "light", true: "dark"}[dark]))
		}
		tt.SetDark(false)
		frames(40)
	}
	if got, want := a.hdsNewIn(a.hdsSelected(), &a.hdsSelected().State.Snapshot.Workspaces[1]), "docs · "+here; got != want {
		t.Fatalf("a workspace of two computers reads %q, want %q", got, want)
	}
	plus := func(host string) ui.Rect {
		t.Helper()
		for _, r := range tt.FindAll("New in alma · " + host) {
			if r.H > 0 && r.Y > 90 {
				return r
			}
		}
		for _, r := range tt.FindAll("New in docs · " + host) {
			if r.H > 0 && r.Y > 90 {
				return r
			}
		}
		t.Fatalf("no + on %s: %q", host, tt.Texts())
		return ui.Rect{}
	}
	shot("newchat-list")

	// The pen's menu: on the picked computer, then turned to the other.
	sel := a.hdsSelected()
	picked, other := hdsHostName(sel.Host), "Studio"
	if sel.Host.ID == "studio" {
		other = here
	}
	a.hdsToggleNewTab()
	frames(60)
	if !tt.HasText("On another computer") {
		t.Fatalf("the menu offers no other computer: %q", tt.Texts())
	}
	shot("newchat-menu")
	menuRow := func(name string) (ui.Rect, bool) { // the menu's row, under its heading
		at, ok := tt.Find("On another computer")
		if !ok {
			return ui.Rect{}, false
		}
		for _, r := range tt.FindAll(name) {
			if r.H > 0 && r.Y > at.Y && r.X >= at.X-20 && r.Y < at.Y+100 {
				return r, true
			}
		}
		return ui.Rect{}, false
	}
	r, ok := menuRow(other)
	if !ok {
		t.Fatalf("no row for %s: %q", other, tt.Texts())
	}
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	frames(60)
	if !a.hds.newTabMenu {
		t.Fatal("picking a computer closed the menu")
	}
	if _, ok := menuRow(picked); !ok {
		t.Fatalf("turned to %s, the menu does not offer %s: %q", other, picked, tt.Texts())
	}
	otherID := a.hds.newTabHost
	if otherID == "" || otherID == sel.Host.ID {
		t.Fatalf("the menu is still on %q", otherID)
	}
	tt.Click("Claude Code")
	frames(20)
	if cr := a.hds.creating; cr == nil || cr.host != otherID {
		t.Fatalf("the agent started on %+v, want %s", cr, otherID)
	}
	a.hds.creating, a.hds.starting = nil, false
	a.navigate(a.hdsSidePath(true))
	frames(60)
	a.hdsToggleNewTab()
	if a.hds.newTabHost != "" {
		t.Error("opened again, the menu kept the other computer")
	}
	a.hds.newTabMenu = false
	frames(60)

	// The + on the Studio's heading: ⌘N's panel, on the Studio.
	p := plus("Studio")
	tt.ClickAt(p.X+p.W/2, p.Y+p.H/2)
	frames(60)
	if !a.hds.nc.open || a.hds.nc.host != "studio" {
		t.Fatalf("the + opened %+v", a.hds.nc)
	}
	shot("newchat-picker")
	seen := map[string]bool{}
	for range 4 {
		seen[a.hds.nc.host+"/"+a.hds.nc.ws] = true
		tt.Key(0, ui.KeyRight)
		frames(10)
	}
	if len(seen) != 4 || a.hds.nc.host != "studio" {
		t.Errorf("→ went round %v and ended on %s", seen, a.hds.nc.host)
	}
	for a.hds.nc.host != herdr.LocalHostID {
		tt.Key(0, ui.KeyLeft)
		frames(10)
	}
	tt.Key(0, ui.KeyEnter)
	frames(20)
	if cr := a.hds.creating; cr == nil || cr.host != herdr.LocalHostID {
		t.Fatalf("Enter started on %+v, want this computer", cr)
	}
	frames(40)
	hdsAgentsShot(t, tt, "newchat-draft-light")
}

// With one computer listed nothing is new: no names, no +.
func TestHdsNewChatOneComputerAsBefore(t *testing.T) {
	a, tt, frames := hdsTwoComputers(t)
	a.hdsSetAllHosts(false)
	frames(60)
	ws := &a.hdsSelected().State.Snapshot.Workspaces[0]
	if got := a.hdsNewIn(a.hdsSelected(), ws); got != "alma" {
		t.Errorf("the workspace reads %q", got)
	}
	a.hdsToggleNewTab()
	frames(60)
	if tt.HasText("On another computer") || tt.HasText("New in alma · ") {
		t.Errorf("one computer's menu names others: %q", tt.Texts())
	}
	if n := len(a.hdncStops(a.hdsSelected())); n != 2 {
		t.Errorf("%d workspaces to go round, want its own two", n)
	}
}

// Alma's own All computers has the + too.
func TestRcAllNewChatOnAComputer(t *testing.T) {
	r, k, tt, frames := rcAllWindow(t, 280)
	this := hdsHostName(nil)
	rcAllPick(t, tt, frames, this, "")
	tt.Click("All computers")
	frames(60)
	if tt.HasText("New in studio") {
		t.Error("a computer out of reach has a +")
	}
	hdsAgentsShot(t, tt, "newchat-alma-light")
	if _, tip := k.a1SbTip("New Chat"); tip != "New Chat · "+this && tip != "New Chat · hq" {
		t.Errorf("the pen says %q", tip)
	}
	p, ok := tt.Find("New in hq")
	if !ok {
		t.Fatalf("no + on hq: %q", tt.Texts())
	}
	tt.ClickAt(p.X+p.W/2, p.Y+p.H/2)
	frames(40)
	if r.rc.sel != "pc" || k.current != "" {
		t.Errorf("the + on hq opened %q of %q", k.current, r.rc.sel)
	}
}

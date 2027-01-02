package app

import (
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// Which computer a new chat goes to. The pen, its menu and ⌘N start on the
// computer picked; with All computers listed none looks picked, and two of
// them can have a workspace of the same name (GitHub: #1360). There, all
// three name the computer, the menu and ⌘N can turn to another one, and
// each computer's own heading has a +.

// hdsNewOn is sel, or the first computer a chat can start on when All
// computers is listed and the picked one is away.
func (a *App) hdsNewOn(sel hdsSel) hdsSel {
	if !a.hdsAllHostsOn(sel) || sel.Store != nil && sel.State.HerdrOnline {
		return sel
	}
	if on := a.hdsNewHosts(sel, ""); len(on) > 0 {
		return on[0]
	}
	return sel
}

// hdsNewHosts are the computers of All computers a chat can start on, but
// for skip; none with one computer listed.
func (a *App) hdsNewHosts(sel hdsSel, skip string) []hdsSel {
	if !a.hdsAllHostsOn(sel) {
		return nil
	}
	var out []hdsSel
	for i := range sel.Hosts.Hosts {
		id := sel.Hosts.Hosts[i].ID
		if id == skip {
			continue
		}
		if hs := a.hdsOnHost(sel, id); hs.Host != nil && hs.Host.ID == id && hs.Store != nil && hs.State.HerdrOnline {
			out = append(out, hs)
		}
	}
	return out
}

// hdsNewIn names where a new chat starts: the workspace, and its computer
// where every one's are listed.
func (a *App) hdsNewIn(sel hdsSel, ws *herdr.Workspace) string {
	name := ""
	if ws != nil {
		name = hdsWsTitle(sel.State.Snapshot, sel.Host, ws)
	}
	if !a.hdsAllHostsOn(sel) {
		return name
	}
	if name == "" {
		return hdsHostName(sel.Host)
	}
	return name + " · " + hdsHostName(sel.Host)
}

// hdsToggleNewTab opens the New Tab menu on the pen's own computer, or
// closes it.
func (a *App) hdsToggleNewTab() {
	s := &a.hds
	s.newTabMenu = !s.newTabMenu
	s.newTabAsked = ""
	if s.newTabMenu {
		s.newTabHost = ""
	}
}

// hdsNewTabHosts ends the New Tab menu with the other computers: one
// clicked is where the menu starts chats from then on.
func (a *App) hdsNewTabHosts(c *ui.Context, p *theme.Palette, sel hdsSel) {
	s := &a.hds
	if sel.Host == nil {
		return
	}
	others := a.hdsNewHosts(sel, sel.Host.ID)
	if len(others) == 0 {
		return
	}
	hdsPopSep(c, p)
	hdsSection(c, p, i18n.T("herdr.newTab.otherComputer", "On another computer"), 3.25)
	ui.Scroll(c.Key("computers")).FillWidth().MaxHeight(130).Children(func() {
		for _, hs := range others {
			if hdsPopItem(c, p, "on:"+hs.Host.ID, hdsIMonitor, hdsHostName(hs.Host), p.Foreground, false).Clicked() && s.newTabMenu {
				s.newTabHost, s.newTabAsked = hs.Host.ID, ""
				c.Invalidate()
			}
		}
	})
}

// hdsAllHostNew is the + on a computer's heading in All computers: a new
// chat there, or its first workspace.
func (a *App) hdsAllHostNew(c *ui.Context, p *theme.Palette, hs hdsSel) {
	if hs.Store == nil || !hs.State.HerdrOnline {
		return
	}
	ws := a.hdsNewTabWs(hs)
	label := i18n.T("herdr.newTab.in", "New in {{name}}", "name", a.hdsNewIn(hs, ws))
	b := sbHeadButton(c, p, "new", sbIPlus, label).Tooltip(label)
	b.Margin(-2, -sbHeadBtnOut, -2, 0) // as tall as the heading without it
	if !b.Clicked() || a.hds.starting {
		return
	}
	if ws == nil {
		a.hdsOpenNewWorkspace(hs)
		return
	}
	a.hdncNewChatIn(hs, *ws, nil)
}

// hdncStop is a workspace ⌘N's chevrons come to, on its computer.
type hdncStop struct{ host, ws string }

// hdncStops are the workspaces ⌘N goes round: the computer's own, and
// with All computers listed every computer's, in the list's order.
func (a *App) hdncStops(sel hdsSel) []hdncStop {
	if sel.Host == nil {
		return nil
	}
	on := a.hdsNewHosts(sel, "")
	if len(on) == 0 {
		on = []hdsSel{sel}
	}
	var out []hdncStop
	for _, hs := range on {
		for _, w := range a.hdsSortedSpaces(hs) {
			out = append(out, hdncStop{hs.Host.ID, w.ID})
		}
	}
	return out
}

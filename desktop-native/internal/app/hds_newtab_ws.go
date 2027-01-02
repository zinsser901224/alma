package app

import (
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// hdsNewTabWs is the workspace a new chat starts in, for the pen, its menu
// and ⌘N alike: the one the sidebar shows; with every workspace shown, the
// open conversation's, one not sent yet included; with none open, the one
// last open; else the list's first. Nil when there is none.
func (a *App) hdsNewTabWs(sel hdsSel) *herdr.Workspace {
	if w := a.hdsProjectOf(sel); w != nil {
		return w
	}
	snap := sel.State.Snapshot
	if id := hdsActivePane(sel, a.cvRoute()); id != "" {
		in := ""
		if pane := snap.FindPane(id); pane != nil {
			in = pane.WorkspaceID
		} else if cr := a.hds.creating; cr != nil && cr.id == id {
			in = cr.ws.ID
		} else if pane := a.hdsFresh(sel.Host.ID, id); pane != nil {
			in = pane.WorkspaceID
		}
		if w := snap.FindWorkspace(in); w != nil {
			return w
		}
	}
	if sel.Host != nil {
		if w := snap.FindWorkspace(a.hds.lastWs[sel.Host.ID]); w != nil {
			return w
		}
	}
	if spaces := a.hdsSortedSpaces(sel); len(spaces) > 0 {
		return snap.FindWorkspace(spaces[0].ID)
	}
	return nil
}

// hdsNewTabHead heads the New Tab menu with where its agents start. A bare
// name read as a caption of nothing: which workspace, and why that one,
// was a guess while the list shows them all. on is its computer, "" when
// that is no question; a computer with no workspace yet is the name itself.
func hdsNewTabHead(c *ui.Context, p *theme.Palette, l hdsWsLook, name, on string) {
	ui.Row(c).FillWidth().Padding(4.875, 6.5, 3.25, 6.5).Gap(6.5).AlignItems(ui.Center).Children(func() {
		if l.img == nil && l.letter == "" {
			ui.Icon(c, hdsIMonitor).Size(hdsRowMarkW, hdsRowMarkW).Shrink(0).TextColor(p.MutedForeground)
		} else {
			hdsWsMark(c, p, l, hdsRowMarkW, 1)
		}
		ui.Text(c, i18n.T("herdr.newTab.in", "New in {{name}}", "name", name)).Grow(1).Shrink(1).MinWidth(0).
			FontSize(11.5).LineHeight(1.5).TextColor(p.MutedForeground).TextAlign(ui.Start).MaxLines(1).Ellipsis("…")
		if on != "" {
			hdsNewOnName(c, p, on, 11.5, 104)
		}
	})
}

// hdsNewOnName is the computer a new chat goes to, beside its workspace.
func hdsNewOnName(c *ui.Context, p *theme.Palette, name string, fs, maxW float32) {
	ui.Row(c.Key("on")).Shrink(0).MaxWidth(maxW).Gap(4).AlignItems(ui.Center).Children(func() {
		ui.Icon(c, hdsIMonitor).Size(fs, fs).Shrink(0).TextColor(p.MutedForeground)
		ui.Text(c, name).Shrink(1).MinWidth(0).FontSize(fs).LineHeight(1.5).TextColor(p.MutedForeground).MaxLines(1).Ellipsis("…")
	})
}

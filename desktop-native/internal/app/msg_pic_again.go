package app

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// A picture of a chat on another computer comes over a line that drops: a
// laptop that just woke, a relay that connects again. One try that failed
// used to stay failed for as long as the window was open, under the other
// computer's path in red (#1738). Now the line gets a few seconds, a new
// connection tries again, and the row that is left offers Retry.

// msgPicWaits are the pauses before a picture is asked for again, while its
// place still says that it loads. A var for the tests.
var msgPicWaits = []time.Duration{time.Second, 3 * time.Second}

// msgPicPatience is how long one picture from another computer may take: a
// few screenshots over a slow relay are more than the minute a request has.
const msgPicPatience = 4 * time.Minute

// msgFetchImageAgain is msgFetchImage, asked again when the line and not the
// picture was at fault.
func msgFetchImageAgain(ctx context.Context, client *api.Client, u, ws string) ([]byte, error) {
	for i := 0; ; i++ {
		b, err := msgFetchImage(ctx, client, u, ws)
		if err == nil || i >= len(msgPicWaits) || !msgPicLineFault(err) {
			return b, err
		}
		select {
		case <-ctx.Done():
			return nil, err
		case <-time.After(msgPicWaits[i]):
		}
	}
}

// msgPicLineFault reports an error another try may not meet: no answer, half
// an answer, or a server (or the relay before it) that says "not now". One
// that took all the time it had is not asked again by itself.
func msgPicLineFault(err error) bool {
	var ae *api.Error
	if errors.As(err, &ae) {
		return ae.Status >= 500 || ae.Status == http.StatusRequestTimeout || ae.Status == http.StatusTooManyRequests
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		return !ue.Timeout() && !errors.Is(err, context.Canceled)
	}
	return errors.Is(err, io.ErrUnexpectedEOF)
}

// msgPicMissing reports that no file has that path.
func msgPicMissing(err error) bool {
	var ae *api.Error
	return errors.Is(err, os.ErrNotExist) || errors.As(err, &ae) && ae.Status == http.StatusNotFound
}

// msgPathPlain is a Markdown path without its percent signs ("My%20Files"),
// "" when it has none. A file may really be called that, so the path is
// tried as it is written first.
func msgPathPlain(path string) string {
	if !strings.Contains(path, "%") {
		return ""
	}
	p, err := url.PathUnescape(path)
	if err != nil || p == path {
		return ""
	}
	return p
}

// msgPicRetry forgets that u failed: the next frame asks for it again.
func (a *App) msgPicRetry(u string) {
	m := &a.msgState().media
	key, _ := a.msgPicKey(u)
	if pic := m.pics[key]; pic != nil && pic.failed {
		delete(m.pics, key)
	}
}

// msgPicKey is what a picture is kept under: its address, and for a path
// relative to the chat's folder the whole path, as two projects each have
// their own ./chart.png. waits is true while the folder is still asked for.
func (a *App) msgPicKey(u string) (key string, waits bool) {
	if !msgPicRelative(u) {
		return u, false
	}
	if p, _, ok := a.w5ImgRef(u); ok {
		return p, false
	}
	return u, a.cvThreadWorkspaceWaits()
}

// msgPicRelative reports a picture's path that starts at the chat's folder.
func msgPicRelative(u string) bool {
	return !strings.HasPrefix(u, "data:") && msgLocalImage(u) && !strings.HasPrefix(u, "file://") &&
		!strings.HasPrefix(u, "/") && !filepath.IsAbs(u) && !(len(u) > 2 && u[1] == ':' && (u[2] == '/' || u[2] == '\\'))
}

// cvThreadWorkspaceWaits reports that the open chat has a folder whose path
// has not arrived yet.
func (a *App) cvThreadWorkspaceWaits() bool {
	if a.client == nil || a.cvThreadWorkspace() != nil {
		return false
	}
	id := cvThreadWorkspaceID(a.threadByID(a.current))
	w := a.cv.ws[id]
	return id != "" && w != nil && !w.loaded
}

// msgPicsReconnected tries the failed pictures again: the chat's computer
// is back.
func (a *App) msgPicsReconnected() {
	for id, w := range a.cv.ws {
		if w.loaded && w.w == nil { // the folder could not be asked for
			delete(a.cv.ws, id)
		}
	}
	m := &a.msgState().media
	for u, pic := range m.pics {
		if pic.failed {
			delete(m.pics, u)
		}
	}
}

// msgPicFailed is what stands where a picture could not be loaded: its file
// name (the whole address is the tooltip, and is often a path on another
// computer) and Retry, which a path that leads nowhere goes without.
func (a *App) msgPicFailed(c *ui.Context, p *theme.Palette, u, name string) {
	if name == "" {
		name = u
		if i := strings.IndexByte(u, ','); i >= 0 && strings.HasPrefix(u, "data:") {
			name = u[:i]
		}
	}
	tip := u
	if strings.HasPrefix(u, "data:") {
		tip = name
	}
	ui.Row(c).AlignItems(ui.Center).Gap(6).Padding(2, 4, 2, 8).MinHeight(30).MaxWidthPercent(100).Radius(radiusMd).Background(p.Muted).Children(func() {
		ui.Text(c, i18n.T("errors.mediaFailed", "Failed to load: {{url}}", "url", name)).FontSize(textSm).LineHeight(lhSm).
			TextColor(p.MutedForeground).MaxLines(1).MinWidth(0).Shrink(1).Tooltip(tip)
		if _, _, ok := a.w5ImgRef(u); !ok {
			return
		}
		if mgBtn(c.Key("pic-retry"), p, btnOpt{V: btnGhost, Sm: true, Label: i18n.T("common.retry", "Retry")}).Clicked() {
			a.msgPicRetry(u)
		}
	})
}

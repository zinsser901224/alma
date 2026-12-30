package app

// Runs view & Autopilot inspection for Boards (docs/board-autopilot.md):
// calm monochrome-first attempt matrix, monotonic progress curve, 3-column
// Next / Trying / Kept flow, unified Diff & Log inspector (including undone
// attempts via refs/alma/attempts/<cardId>/<seq>), 10-second Replay, and
// cross-project active overview (#1141).

import (
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

var (
	bdIRuns    = lucide(`<path d="M22 12h-2.48a2 2 0 0 0-1.93 1.46l-2.35 8.36a.25.25 0 0 1-.48 0L9.24 2.18a.25.25 0 0 0-.48 0l-2.35 8.36A2 2 0 0 1 4.49 12H2"/>`)
	bdIPause   = lucide(`<rect x="14" y="4" width="4" height="16" rx="1"/><rect x="6" y="4" width="4" height="16" rx="1"/>`)
	bdIStop    = lucide(`<rect x="5" y="5" width="14" height="14" rx="2"/>`)
	bdIGitPr   = lucide(`<circle cx="18" cy="18" r="3"/><circle cx="6" cy="6" r="3"/><path d="M13 6h3a2 2 0 0 1 2 2v7"/><line x1="6" x2="6" y1="9" y2="21"/>`)
	bdIMerge   = lucide(`<circle cx="18" cy="18" r="3"/><circle cx="6" cy="6" r="3"/><path d="M6 21V9a9 9 0 0 0 9 9"/>`)
	bdILayers  = lucide(`<polygon points="12 2 2 7 12 12 22 7 12 2"/><polyline points="2 17 12 22 22 17"/><polyline points="2 12 12 17 22 12"/>`)
	bdIDiff    = lucide(`<path d="M14.5 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7.5L14.5 2z"/><polyline points="14 2 14 8 20 8"/><path d="M12 11v6"/><path d="M9 14h6"/>`)
	bdIXClose  = lucide(`<path d="M18 6 6 18"/><path d="m6 6 12 12"/>`)
	bdKeptCol  = ui.Hex("#16a34a")
	bdKeptDark = ui.Hex("#22c55e")
)

func bdKeptColor(p *theme.Palette) ui.Color {
	if p.Dark {
		return bdKeptDark
	}
	return bdKeptCol
}

// ── REST API helpers for Autopilot Runs & Overview ──────────────────

func (a *App) bdFetchBoardRunsOf(st *bdState) {
	id := st.boardID
	if id == "" || a.bdBackend(st) == nil {
		return
	}
	go func() {
		var ov bdBoardRunsOverview
		err := a.bdCall(st, http.MethodGet, bdPath(id, "runs"), nil, &ov)
		a.update(func() {
			if st.boardID != id || err != nil {
				return
			}
			st.runsOv = &ov
			if st.runCardID == "" && len(ov.Runs) > 0 {
				st.runCardID = ov.Runs[0].CardID
			}
			if st.view == "runs" && st.runCardID != "" {
				a.bdFetchRunDetailOf(st, st.runCardID)
			}
			a.ux22AwakeSync()
		})
	}()
}

func (a *App) bdFetchRunDetailOf(st *bdState, cardID string) {
	if cardID == "" || a.bdBackend(st) == nil {
		return
	}
	etag := ""
	if st.runDetail != nil && st.runDetail.Run != nil && st.runDetail.Run.CardID == cardID {
		etag = st.runDetail.Run.ETag
	} else {
		st.runLoading = true
	}
	path := bdPath("cards", cardID, "run") + "?limit=200"
	if etag != "" {
		path += "&etag=" + url.QueryEscape(etag)
	}
	go func() {
		var out bdRunDetail
		err := a.bdCall(st, http.MethodGet, path, nil, &out)
		a.update(func() {
			if st.runCardID != cardID {
				return
			}
			st.runLoading = false
			if err != nil || out.Unchanged {
				return
			}
			st.runDetail = &out
			if st.runSelAttempt == "" && len(out.Attempts) > 0 {
				st.runSelAttempt = out.Attempts[len(out.Attempts)-1].ID
			}
			a.ux22AwakeSync()
		})
	}()
}

func (a *App) bdFetchOverviewOf(st *bdState) {
	if st.overviewLoading || a.bdBackend(st) == nil {
		return
	}
	st.overviewLoading = true
	go func() {
		var ov bdOverview
		err := a.bdCall(st, http.MethodGet, "/api/boards/overview", nil, &ov)
		a.update(func() {
			st.overviewLoading = false
			if err == nil {
				st.overview = &ov
			}
		})
	}()
}

func (a *App) bdFetchVerifyPresets(st *bdState, f *bdForm, dir, boardID string) {
	key := dir + "|" + boardID
	if key == "|" || f.verifyLoadedFor == key || a.bdBackend(st) == nil {
		return
	}
	f.verifyLoadedFor = key
	q := url.Values{}
	if dir != "" {
		q.Set("dir", dir)
	}
	if boardID != "" {
		q.Set("boardId", boardID)
	}
	go func() {
		var out struct {
			Presets []bdVerifyPreset `json:"presets"`
		}
		err := a.bdCall(st, http.MethodGet, "/api/boards/detect-verify?"+q.Encode(), nil, &out)
		a.update(func() {
			if err == nil {
				f.verifyPresets = out.Presets
			}
		})
	}()
}

func (a *App) bdOpenCardRuns(st *bdState, cardID string) {
	st.view = "runs"
	st.runCardID = cardID
	st.runSelAttempt = ""
	st.runReplay = false
	a.bdFetchBoardRunsOf(st)
	a.bdFetchRunDetailOf(st, cardID)
}

func (a *App) bdStartCardRun(st *bdState, cardID string) {
	if st.runActing != "" || a.bdBackend(st) == nil {
		return
	}
	st.runActing = "start"
	go func() {
		err := a.bdCall(st, http.MethodPost, bdPath("cards", cardID, "run", "start"), map[string]any{}, nil)
		a.update(func() {
			st.runActing = ""
			if err != nil {
				a.pushToast(toastError, i18n.T("board.runs.startFailed", "Couldn't start Autopilot: {{error}}", "error", err.Error()), "")
				return
			}
			st.detail = ""
			a.bdOpenCardRuns(st, cardID)
			a.bdFetchBoardOf(st)
		})
	}()
}

func (a *App) bdPauseCardRun(st *bdState, cardID string, resume bool) {
	if st.runActing != "" || a.bdBackend(st) == nil {
		return
	}
	st.runActing = "pause"
	go func() {
		err := a.bdCall(st, http.MethodPost, bdPath("cards", cardID, "run", "pause"), map[string]any{"resume": resume}, nil)
		a.update(func() {
			st.runActing = ""
			if err != nil {
				a.pushToast(toastError, err.Error(), "")
				return
			}
			a.bdFetchRunDetailOf(st, cardID)
			a.bdFetchBoardRunsOf(st)
		})
	}()
}

func (a *App) bdStopCardRun(st *bdState, cardID string) {
	if st.runActing != "" || a.bdBackend(st) == nil {
		return
	}
	st.runActing = "stop"
	go func() {
		err := a.bdCall(st, http.MethodPost, bdPath("cards", cardID, "run", "stop"), map[string]any{}, nil)
		a.update(func() {
			st.runActing = ""
			if err != nil {
				a.pushToast(toastError, err.Error(), "")
				return
			}
			a.bdFetchRunDetailOf(st, cardID)
			a.bdFetchBoardRunsOf(st)
		})
	}()
}

func (a *App) bdCheckCardRun(st *bdState, cardID, trackID string) {
	if st.runActing != "" || a.bdBackend(st) == nil {
		return
	}
	st.runActing = "check"
	go func() {
		err := a.bdCall(st, http.MethodPost, bdPath("cards", cardID, "run", "check"), map[string]any{"trackId": trackID}, nil)
		a.update(func() {
			st.runActing = ""
			if err != nil {
				a.pushToast(toastError, err.Error(), "")
				return
			}
			a.bdFetchRunDetailOf(st, cardID)
			a.bdFetchBoardRunsOf(st)
		})
	}()
}

func (a *App) bdQueueIdea(st *bdState, cardID, text string) {
	text = strings.TrimSpace(text)
	if text == "" || st.runIdeaBusy || a.bdBackend(st) == nil {
		return
	}
	st.runIdeaBusy = true
	go func() {
		err := a.bdCall(st, http.MethodPost, bdPath("cards", cardID, "run", "queue"), map[string]any{"text": text, "source": "user"}, nil)
		a.update(func() {
			st.runIdeaBusy = false
			if err != nil {
				a.pushToast(toastError, err.Error(), "")
				return
			}
			st.runNewIdea = ""
			a.bdFetchRunDetailOf(st, cardID)
		})
	}()
}

func (a *App) bdRemoveQueueIdea(st *bdState, cardID, ideaID string) {
	if a.bdBackend(st) == nil {
		return
	}
	go func() {
		_ = a.bdCall(st, http.MethodPost, bdPath("cards", cardID, "run", "queue"), map[string]any{"removeId": ideaID}, nil)
		a.update(func() { a.bdFetchRunDetailOf(st, cardID) })
	}()
}

func (a *App) bdFetchAttemptDiff(st *bdState, cardID, attemptID string) {
	if cardID == "" || attemptID == "" || a.bdBackend(st) == nil {
		return
	}
	st.runSelAttempt = attemptID
	st.runDiffOpen = true
	st.runAttemptDiff = nil
	go func() {
		var det bdAttemptDetail
		err := a.bdCall(st, http.MethodGet, bdPath("cards", cardID, "run", "attempts", attemptID), nil, &det)
		a.update(func() {
			if err != nil {
				a.pushToast(toastError, err.Error(), "")
				st.runDiffOpen = false
				return
			}
			st.runAttemptDiff = &det
		})
	}()
}

func (a *App) bdLandCardRun(st *bdState, cardID, trackID, strategy string) {
	if st.runActing != "" || a.bdBackend(st) == nil {
		return
	}
	st.runActing = "land"
	go func() {
		var out struct {
			Branch string `json:"branch"`
			Result string `json:"result"`
		}
		err := a.bdCall(st, http.MethodPost, bdPath("cards", cardID, "run", "land"), map[string]any{
			"trackId":     trackID,
			"strategy":    strategy,
			"markDone":    strategy != "pr",
			"cleanOthers": true,
		}, &out)
		a.update(func() {
			st.runActing = ""
			if err != nil {
				a.pushToast(toastError, err.Error(), "")
				return
			}
			a.pushToast(toastSuccess, i18n.T("board.runs.landed", "Landed {{branch}} ({{result}})", "branch", out.Branch, "result", out.Result), "")
			a.bdFetchRunDetailOf(st, cardID)
			a.bdFetchBoardOf(st)
		})
	}()
}

// ── Runs View UI ────────────────────────────────────────────────────

func bdFormatMetricVal(v float64, unit string) string {
	s := strconv.FormatFloat(v, 'f', -1, 64)
	if math.Abs(v) < 100 && math.Abs(v-math.Round(v)) > 1e-6 {
		s = strconv.FormatFloat(v, 'f', 3, 64)
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	if unit != "" {
		return s + unit
	}
	return s
}

func bdAttemptVisible(attempts []bdAttemptRecord, replay bool, replayIdx int) []bdAttemptRecord {
	if !replay || replayIdx >= len(attempts) {
		return attempts
	}
	if replayIdx < 1 {
		return attempts[:min(1, len(attempts))]
	}
	return attempts[:replayIdx]
}

// bdRunsView renders the native Runs / 脉络 view for the active board.
func (a *App) bdRunsView(c *ui.Context, p *theme.Palette, pageW float32) {
	st := a.bdSt()
	root := ui.Column(c.Key("bd-runs-root")).Grow(1).MinHeight(0).FillWidth().Gap(10).Padding(4, 16, 16, 16)
	if g3Mounted(root) {
		a.bdFetchBoardRunsOf(st)
	}
	root.Children(func() {
		ov := st.runsOv
		if ov != nil && len(ov.Runs) > 0 {
			a.bdRunsStripSelector(c, p, st, ov)
		}
		if st.runCardID == "" && ov != nil && len(ov.Runs) > 0 {
			st.runCardID = ov.Runs[0].CardID
			a.bdFetchRunDetailOf(st, st.runCardID)
		}
		if st.runDetail == nil || st.runDetail.Run == nil {
			a.bdRunsEmpty(c, p, st)
			return
		}
		run := st.runDetail.Run
		allAttempts := st.runDetail.Attempts

		// Drive Replay step timer ONLY while actively replaying (zero rebuilds on idle).
		if st.runReplay {
			if len(allAttempts) <= 1 || st.runReplayIdx >= len(allAttempts) {
				st.runReplay = false
			} else {
				stepDur := max(120*time.Millisecond, min(600*time.Millisecond, 10*time.Second/time.Duration(len(allAttempts))))
				if time.Since(st.runReplayAt) >= stepDur {
					st.runReplayIdx++
					st.runReplayAt = time.Now()
					if st.runReplayIdx <= len(allAttempts) {
						st.runSelAttempt = allAttempts[st.runReplayIdx-1].ID
					}
				}
				if st.runReplay {
					c.After(stepDur)
				}
			}
		}
		attempts := bdAttemptVisible(allAttempts, st.runReplay, st.runReplayIdx)

		// 1. Morning Summary KPI Bar.
		a.bdRunsKPIBar(c, p, st, run, len(allAttempts))

		// 2. Main Split: Left (Attempt Strip + Progress Curve + Selected Attempt) | Right (Next / Trying / Kept).
		wide := pageW >= 960
		body := ui.Scroll(c.Key("bd-runs-scroll")).Grow(1).MinHeight(0).FillWidth()
		body.Children(func() {
			if wide {
				ui.Row(c.Key("bd-runs-split")).FillWidth().Gap(14).AlignItems(ui.Start).Children(func() {
					ui.Column(c.Key("bd-runs-left")).Width(min(440, pageW*0.4)).Shrink(0).Gap(12).Children(func() {
						a.bdAttemptStripCard(c, p, st, run, attempts)
						if run.Verify.Metric != nil {
							a.bdProgressCurveCard(c, p, run, attempts)
						}
						a.bdSelectedAttemptCard(c, p, st, run, attempts)
					})
					ui.Column(c.Key("bd-runs-right")).Grow(1).MinWidth(0).Gap(12).Children(func() {
						a.bdRunsThreeColumns(c, p, st, run, attempts)
					})
				})
			} else {
				ui.Column(c.Key("bd-runs-stack")).FillWidth().Gap(12).Children(func() {
					a.bdAttemptStripCard(c, p, st, run, attempts)
					if run.Verify.Metric != nil {
						a.bdProgressCurveCard(c, p, run, attempts)
					}
					a.bdSelectedAttemptCard(c, p, st, run, attempts)
					a.bdRunsThreeColumns(c, p, st, run, attempts)
				})
			}
		})
	})
}

func (a *App) bdRunsStripSelector(c *ui.Context, p *theme.Palette, st *bdState, ov *bdBoardRunsOverview) {
	ui.Row(c.Key("bd-runs-picker")).FillWidth().Shrink(0).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
		for _, rs := range ov.Runs {
			rs := rs
			sel := rs.CardID == st.runCardID
			b := ui.ButtonBase(c.Key("run-tab:"+rs.CardID)).Height(24).Padding(0, 9).Radius(12).Gap(5).AlignItems(ui.Center).Label(rs.CardTitle)
			fg := p.MutedForeground
			if sel {
				b.Background(p.Foreground.Alpha(.09)).Border(1, p.Foreground.Alpha(.18))
				fg = p.Foreground
			} else {
				b.Border(1, p.Border)
				if b.Hovered() {
					fg = p.Foreground
				}
			}
			b.Children(func() {
				switch rs.Status {
				case "running":
					hdsWorking(c, p.MutedForeground, 9)
				case "needs_you":
					ui.Box(c).Size(6, 6).Radius(3).Background(hdsOrange500).Shrink(0)
				case "completed":
					ui.Box(c).Size(6, 6).Radius(3).Background(bdKeptColor(p)).Shrink(0)
				default:
					ui.Box(c).Size(6, 6).Radius(3).Background(p.MutedForeground.Alpha(.4)).Shrink(0)
				}
				ui.Text(c, rs.CardTitle).FontSize(textXs).LineHeight(lhXs).FontWeight(500).TextColor(fg).MaxLines(1).Ellipsis("…")
				meta := fmt.Sprintf("%d/%d", rs.KeptCount, rs.TotalAttempts)
				ui.Text(c, meta).FontSize(10).LineHeight(1).TextColor(p.MutedForeground).FontFeatures("tnum").NoWrap()
			})
			if b.Clicked() {
				st.runCardID = rs.CardID
				st.runSelAttempt = ""
				st.runReplay = false
				a.bdFetchRunDetailOf(st, rs.CardID)
			}
		}
	})
}

func (a *App) bdRunsEmpty(c *ui.Context, p *theme.Palette, st *bdState) {
	ui.Column(c.Key("bd-runs-empty")).Grow(1).AlignItems(ui.Center).Justify(ui.Center).Gap(10).Padding(32).Children(func() {
		ui.Icon(c, bdIRuns).Size(22, 22).TextColor(p.MutedForeground.Alpha(0.65))
		ui.Text(c, i18n.T("board.runs.emptyTitle", "No Autopilot runs yet")).FontSize(14).FontWeight(500).TextColor(p.Foreground)
		ui.Text(c, i18n.T("board.runs.emptyDesc", "Attach a verification command to the board or a card to run unattended keep-or-revert iterations.")).
			FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground).MaxWidth(400).TextAlign(ui.Center)
		ui.Row(c).Gap(8).Margin(6, 0, 0, 0).Children(func() {
			if g4Btn(c.Key("bd-runs-cfg"), p, g4B{v: g4Outline, sm: true, icon: bdISettings, iconSize: 12, label: i18n.T("board.runs.configure", "Configure verification")}).Clicked() {
				a.bdOpenSettings()
				st.form.adv = true
			}
			if g4Btn(c.Key("bd-runs-back"), p, g4B{v: g4Ghost, sm: true, label: i18n.T("board.view.board", "Board")}).Clicked() {
				st.view = "board"
			}
		})
	})
}

func (a *App) bdRunsKPIBar(c *ui.Context, p *theme.Palette, st *bdState, run *bdRunState, totalAttempts int) {
	bg := p.Foreground.Alpha(.03)
	if p.Dark {
		bg = p.Foreground.Alpha(.045)
	}
	ui.Row(c.Key("bd-runs-kpi")).FillWidth().Shrink(0).Padding(10, 14).Radius(10).Background(bg).Border(1, p.Border.Alpha(.7)).
		Gap(14).AlignItems(ui.Center).Wrap().Children(func() {
		// Status pill
		stLabel, stCol := i18n.T("board.runs.status."+run.Status, run.Status), p.MutedForeground
		switch run.Status {
		case "running":
			stLabel = i18n.T("board.runs.status.running", "Running")
			stCol = p.Foreground
		case "needs_you":
			stLabel = i18n.T("board.needsYou", "Needs you")
			stCol = hdsOrange500
		case "completed":
			stLabel = i18n.T("board.runs.status.completed", "Completed")
			stCol = bdKeptColor(p)
		case "paused":
			stLabel = i18n.T("board.runs.status.paused", "Paused")
		case "stopped":
			stLabel = i18n.T("board.runs.status.stopped", "Stopped")
		}
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			if run.Status == "running" {
				hdsWorking(c, p.Foreground, 10)
			} else {
				ui.Box(c).Size(7, 7).Radius(3.5).Background(stCol).Shrink(0)
			}
			ui.Text(c, stLabel).FontSize(textSm).FontWeight(600).TextColor(stCol).NoWrap()
		})

		// Metric headline or kept headline
		if run.Verify.Metric != nil && run.BestMetric != nil {
			u := run.Verify.Metric.Unit
			valText := bdFormatMetricVal(*run.BestMetric, u)
			if run.BaselineMetric != nil {
				valText = fmt.Sprintf("%s: %s → %s", run.Verify.Metric.Name, bdFormatMetricVal(*run.BaselineMetric, u), bdFormatMetricVal(*run.BestMetric, u))
			}
			ui.Text(c, valText).FontSize(textSm).FontWeight(600).TextColor(p.Foreground).FontFeatures("tnum").NoWrap()
		}

		// Attempts KPI
		kpi := fmt.Sprintf("%d %s · %d %s · %d %s",
			run.TotalAttempts, i18n.T("board.runs.attempts", "attempts"),
			run.KeptCount, i18n.T("board.runs.kept", "kept"),
			run.UndoneCount, i18n.T("board.runs.undone", "undone"),
		)
		ui.Text(c, kpi).FontSize(textXs).TextColor(p.MutedForeground).FontFeatures("tnum").NoWrap()

		if run.CostUSD > 0 {
			ui.Text(c, fmt.Sprintf("$%.2f", run.CostUSD)).FontSize(textXs).TextColor(p.MutedForeground).FontFeatures("tnum").NoWrap()
		}
		if run.StatusReason != "" {
			ui.Text(c, run.StatusReason).FontSize(textXs).TextColor(p.MutedForeground).MaxLines(1).Ellipsis("…").MinWidth(0).Shrink(1)
		}

		ui.Spacer(c).Grow(1)

		// Action controls: Replay, Pause/Resume, Stop
		if totalAttempts > 1 {
			rpLabel := i18n.T("board.runs.replay", "Replay")
			if st.runReplay {
				rpLabel = i18n.T("board.runs.stopReplay", "Stop replay")
			}
			if g4Btn(c.Key("bd-run-replay"), p, g4B{v: g4Ghost, sm: true, icon: bdIPlay, iconSize: 10, label: rpLabel}).Clicked() {
				if st.runReplay {
					st.runReplay = false
				} else {
					st.runReplay = true
					st.runReplayIdx = 1
					st.runReplayAt = time.Now()
				}
			}
		}
		if run.Status == "running" {
			if g4Btn(c.Key("bd-run-pause"), p, g4B{v: g4Outline, sm: true, icon: bdIPause, iconSize: 11, label: i18n.T("board.runs.pause", "Pause"), spin: st.runActing == "pause"}).Clicked() {
				a.bdPauseCardRun(st, run.CardID, false)
			}
		} else if run.Status == "paused" || run.Status == "needs_you" {
			if g4Btn(c.Key("bd-run-resume"), p, g4B{v: g4Primary, sm: true, icon: bdIPlay, iconSize: 10, label: i18n.T("board.runs.resume", "Resume"), spin: st.runActing == "pause"}).Clicked() {
				a.bdPauseCardRun(st, run.CardID, true)
			}
		}
		if run.Status == "running" || run.Status == "paused" || run.Status == "needs_you" {
			if g4Btn(c.Key("bd-run-stop"), p, g4B{v: g4Ghost, sm: true, icon: bdIStop, iconSize: 11, fg: p.Destructive, label: i18n.T("board.runs.stop", "Stop"), spin: st.runActing == "stop"}).Clicked() {
				a.bdStopCardRun(st, run.CardID)
			}
		}
	})
}

// bdAttemptStripCard draws the clickable Attempt Strip heat matrix with zero-rebuild PaintAlpha breathing on live tracks.
func (a *App) bdAttemptStripCard(c *ui.Context, p *theme.Palette, st *bdState, run *bdRunState, attempts []bdAttemptRecord) {
	liveTracks := 0
	for _, tr := range run.Tracks {
		if tr.State == "editing" || tr.State == "verifying" || tr.State == "reviewing" || tr.State == "provisioning" {
			liveTracks++
		}
	}
	still := c.Preferences().ReduceMotion
	fps := float32(hdsWorkingFPS)
	if !d1Active(c) {
		fps = hdsWorkingFPSBackground
	}

	ui.Column(c.Key("bd-strip-card")).FillWidth().Padding(10, 12).Radius(10).Border(1, p.Border.Alpha(.75)).Gap(8).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Text(c, i18n.T("board.runs.attemptStrip", "Attempt timeline")).FontSize(textXs).FontWeight(600).TextColor(p.Foreground.Alpha(.85))
			ui.Spacer(c).Grow(1)
			ui.Text(c, run.Verify.Command).FontSize(10).TextColor(p.MutedForeground).MaxLines(1).Ellipsis("…").MaxWidth(220)
		})

		totalCells := len(attempts) + liveTracks
		const tileW, tileH, gap = float32(14), float32(18), float32(4)
		canvas := ui.Box(c.Key("bd-strip-canvas")).FillWidth().Height(28).Shrink(0)
		if canvas.Clicked() && len(attempts) > 0 {
			if px, _, ok := canvas.PointerPosition(); ok {
				idx := int(px / (tileW + gap))
				if idx >= 0 && idx < len(attempts) {
					st.runSelAttempt = attempts[idx].ID
				}
			}
		}
		keptCol := bdKeptColor(p)
		selID := st.runSelAttempt
		canvas.Draw(func(pt *ui.Painter, r ui.Rect) {
			if totalCells == 0 {
				pt.Text(r.X, r.Y+16, i18n.T("board.runs.waitingFirst", "Waiting for first checkpoint…"), 11, p.MutedForeground)
				return
			}
			// Fit tiles horizontally; show latest window if > width.
			maxVisible := max(1, int((r.W+gap)/(tileW+gap)))
			start := 0
			if totalCells > maxVisible {
				start = totalCells - maxVisible
			}
			x := r.X
			y := r.Y + 4
			for i := start; i < totalCells; i++ {
				if i < len(attempts) {
					att := attempts[i]
					col := p.Foreground.Alpha(.13)
					switch att.Status {
					case "kept":
						col = keptCol.Alpha(.88)
					case "baseline":
						col = p.Foreground.Alpha(.38)
					case "crash", "rejected":
						col = p.Destructive.Alpha(.48)
					}
					pt.Fill(ui.Rect{X: x, Y: y, W: tileW, H: tileH}, col, 3)
					if att.ID == selID {
						var border ui.Path
						border.MoveTo(x-1, y-1).LineTo(x+tileW+1, y-1).LineTo(x+tileW+1, y+tileH+1).LineTo(x-1, y+tileH+1).Close()
						pt.StrokePath(&border, 1.5, p.Foreground)
					}
				} else {
					// Live trying track: gentle breathing alpha on 30fps grid without rebuilding views.
					alpha := float32(.45)
					if !still {
						ns := p3ClockSince(pt.Now())
						ph := float64(ns%int64(1800*time.Millisecond)) / float64(1800*time.Millisecond)
						alpha = float32(0.25 + 0.45*(0.5+0.5*math.Sin(ph*2*math.Pi)))
						pt.AnimationFrameRate(fps)
					}
					pt.Fill(ui.Rect{X: x, Y: y, W: tileW, H: tileH}, p.Foreground.Alpha(alpha), 3)
				}
				x += tileW + gap
			}
		})
	})
}

// bdProgressCurveCard draws the monotonic best-so-far step-line + discarded scatter dots.
func (a *App) bdProgressCurveCard(c *ui.Context, p *theme.Palette, run *bdRunState, attempts []bdAttemptRecord) {
	metric := run.Verify.Metric
	if metric == nil {
		return
	}
	var pts []struct {
		idx  int
		val  float64
		kept bool
	}
	for i, att := range attempts {
		if att.Metric == nil {
			continue
		}
		pts = append(pts, struct {
			idx  int
			val  float64
			kept bool
		}{i, *att.Metric, att.Status == "kept" || att.Status == "baseline"})
	}
	keptCol := bdKeptColor(p)
	ui.Column(c.Key("bd-curve-card")).FillWidth().Padding(10, 12).Radius(10).Border(1, p.Border.Alpha(.75)).Gap(6).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			dirArrow := "↓"
			if metric.Direction == "higher" {
				dirArrow = "↑"
			}
			ui.Text(c, fmt.Sprintf("%s %s", metric.Name, dirArrow)).FontSize(textXs).FontWeight(600).TextColor(p.Foreground.Alpha(.85))
			ui.Spacer(c).Grow(1)
			if metric.Target != nil {
				ui.Text(c, i18n.T("board.runs.target", "Target {{v}}", "v", bdFormatMetricVal(*metric.Target, metric.Unit))).FontSize(10).TextColor(p.MutedForeground).FontFeatures("tnum")
			}
		})
		ui.Box(c.Key("bd-curve-canvas")).FillWidth().Height(110).Shrink(0).Draw(func(pt *ui.Painter, r ui.Rect) {
			if len(pts) == 0 {
				pt.Text(r.X, r.Y+54, i18n.T("board.runs.noMetricYet", "Waiting for baseline measurement…"), 11, p.MutedForeground)
				return
			}
			minV, maxV := pts[0].val, pts[0].val
			for _, q := range pts {
				minV = min(minV, q.val)
				maxV = max(maxV, q.val)
			}
			if metric.Target != nil {
				minV = min(minV, *metric.Target)
				maxV = max(maxV, *metric.Target)
			}
			span := maxV - minV
			if span < 1e-9 {
				span = 1
			}
			padL, padR, padT, padB := float32(4), float32(4), float32(10), float32(14)
			cw := max(1, r.W-padL-padR)
			ch := max(1, r.H-padT-padB)
			toX := func(i int) float32 {
				if len(attempts) <= 1 {
					return r.X + padL + cw/2
				}
				return r.X + padL + cw*float32(i)/float32(len(attempts)-1)
			}
			toY := func(v float64) float32 {
				norm := (v - minV) / span
				return r.Y + padT + ch*float32(1-norm)
			}

			// Subtle grid lines
			pt.Line(r.X+padL, r.Y+padT, r.X+r.W-padR, r.Y+padT, .7, p.Foreground.Alpha(.08))
			pt.Line(r.X+padL, r.Y+padT+ch, r.X+r.W-padR, r.Y+padT+ch, .7, p.Foreground.Alpha(.08))

			// Optional target dashed line
			if metric.Target != nil {
				ty := toY(*metric.Target)
				var tp ui.Path
				tp.MoveTo(r.X+padL, ty).LineTo(r.X+r.W-padR, ty)
				tp.Dash(0, 4, 3)
				pt.StrokePath(&tp, 1, keptCol.Alpha(.5))
			}

			// Monotonic best-so-far step-line
			var line ui.Path
			started := false
			bestSoFar := 0.0
			lastX, lastY := float32(0), float32(0)
			for _, q := range pts {
				x := toX(q.idx)
				if q.kept {
					if !started {
						bestSoFar = q.val
						y := toY(bestSoFar)
						line.MoveTo(x, y)
						started = true
						lastX, lastY = x, y
					} else {
						better := (metric.Direction == "higher" && q.val > bestSoFar) || (metric.Direction != "higher" && q.val < bestSoFar)
						if better {
							bestSoFar = q.val
						}
						y := toY(bestSoFar)
						line.LineTo(x, lastY)
						line.LineTo(x, y)
						lastX, lastY = x, y
					}
				}
			}
			if started {
				endX := toX(len(attempts) - 1)
				if endX > lastX {
					line.LineTo(endX, lastY)
				}
				pt.StrokePath(&line, 1.8, p.Foreground.Alpha(.82))
			}

			// Scatter dots (kept = crisp accent, undone = quiet muted)
			for _, q := range pts {
				x, y := toX(q.idx), toY(q.val)
				if q.kept {
					pt.Fill(ui.Rect{X: x - 3, Y: y - 3, W: 6, H: 6}, keptCol, 3)
				} else {
					pt.Fill(ui.Rect{X: x - 2, Y: y - 2, W: 4, H: 4}, p.Foreground.Alpha(.28), 2)
				}
			}

			// Min/Max labels
			pt.Text(r.X+padL, r.Y+r.H-2, bdFormatMetricVal(minV, metric.Unit), 9.5, p.MutedForeground)
			pt.Text(r.X+padL, r.Y+9, bdFormatMetricVal(maxV, metric.Unit), 9.5, p.MutedForeground)
		})
	})
}

func (a *App) bdSelectedAttemptCard(c *ui.Context, p *theme.Palette, st *bdState, run *bdRunState, attempts []bdAttemptRecord) {
	var sel *bdAttemptRecord
	for i := range attempts {
		if attempts[i].ID == st.runSelAttempt {
			sel = &attempts[i]
			break
		}
	}
	if sel == nil && len(attempts) > 0 {
		sel = &attempts[len(attempts)-1]
	}
	if sel == nil {
		return
	}
	ui.Column(c.Key("bd-sel-att")).FillWidth().Padding(10, 12).Radius(10).Border(1, p.Border.Alpha(.75)).Gap(6).Children(func() {
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, fmt.Sprintf("#%d · %s", sel.Seq, strings.ToUpper(sel.Status))).FontSize(textXs).FontWeight(600).TextColor(p.Foreground)
			if sel.TrackID != "" {
				ui.Text(c, sel.TrackID).FontSize(10).TextColor(p.MutedForeground)
			}
			if sel.Metric != nil && run.Verify.Metric != nil {
				ui.Text(c, bdFormatMetricVal(*sel.Metric, run.Verify.Metric.Unit)).FontSize(textXs).FontWeight(600).TextColor(bdKeptColor(p)).FontFeatures("tnum")
			}
			ui.Spacer(c).Grow(1)
			if sel.DiffStat.Files > 0 {
				ui.Text(c, fmt.Sprintf("+%d -%d", sel.DiffStat.Insertions, sel.DiffStat.Deletions)).FontSize(10).TextColor(p.MutedForeground).FontFeatures("tnum")
			}
			if g4Btn(c.Key("bd-att-diff"), p, g4B{v: g4Outline, sm: true, icon: bdIDiff, iconSize: 11, label: i18n.T("board.runs.diff", "Diff")}).Clicked() {
				a.bdFetchAttemptDiff(st, run.CardID, sel.ID)
			}
		})
		if sel.Hypothesis != "" {
			ui.Text(c, sel.Hypothesis).FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground).MaxLines(3).Ellipsis("…")
		}
		if sel.Reason != "" {
			ui.Text(c, sel.Reason).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).MaxLines(3).Ellipsis("…")
		}
		if sel.Review != nil {
			rvCol := bdKeptColor(p)
			if !sel.Review.Pass {
				rvCol = p.Destructive
			}
			ui.Text(c, i18n.T("board.runs.reviewGate", "Review Gate")+": "+sel.Review.Summary).FontSize(textXs).TextColor(rvCol).MaxLines(2).Ellipsis("…")
		}
	})
}

func (a *App) bdRunsThreeColumns(c *ui.Context, p *theme.Palette, st *bdState, run *bdRunState, attempts []bdAttemptRecord) {
	colBg := p.Foreground.Alpha(.025)
	if p.Dark {
		colBg = p.Foreground.Alpha(.035)
	}
	var kept, undone []bdAttemptRecord
	for i := len(attempts) - 1; i >= 0; i-- {
		switch attempts[i].Status {
		case "kept":
			kept = append(kept, attempts[i])
		case "undone", "rework", "crash", "rejected":
			undone = append(undone, attempts[i])
		}
	}

	ui.Row(c.Key("bd-runs-3col")).FillWidth().Gap(10).AlignItems(ui.Start).Children(func() {
		// Column 1: Next (Queued ideas + inline Add)
		ui.Column(c.Key("bd-runs-next")).Grow(1).MinWidth(180).Padding(10).Radius(10).Background(colBg).Gap(8).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
				ui.Text(c, i18n.T("board.runs.colNext", "Next")).FontSize(textSm).FontWeight(600).TextColor(p.Foreground.Alpha(.85))
				if len(run.NextQueue) > 0 {
					ui.Text(c, strconv.Itoa(len(run.NextQueue))).FontSize(textXs).TextColor(p.MutedForeground)
				}
			})
			for _, q := range run.NextQueue {
				q := q
				ui.Row(c.Key("q:"+q.ID)).FillWidth().Padding(8, 9).Radius(8).Background(p.Background).Border(1, p.Border.Alpha(.7)).Gap(6).AlignItems(ui.Start).Children(func() {
					ui.Text(c, q.Text).Grow(1).MinWidth(0).FontSize(textXs).LineHeight(lhXs).TextColor(p.Foreground).MaxLines(3).Ellipsis("…")
					g := ghostIcon{w: 18, radius: 5, icon: 10, fg: p.MutedForeground, hoverFg: p.Foreground}
					if g.build(c.Key("qrm:"+q.ID), p, bdIXClose, i18n.T("common.remove", "Remove")).Clicked() {
						a.bdRemoveQueueIdea(st, run.CardID, q.ID)
					}
				})
			}
			in := g3Input(c.Key("bd-next-in"), p, &st.runNewIdea, i18n.T("board.runs.addIdeaPh", "Queue next idea…"))
			if in.Submitted() {
				a.bdQueueIdea(st, run.CardID, st.runNewIdea)
			}
			if strings.TrimSpace(st.runNewIdea) != "" {
				if g4Btn(c.Key("bd-next-add"), p, g4B{v: g4Primary, sm: true, label: i18n.T("board.runs.addIdea", "Add to queue"), spin: st.runIdeaBusy}).Clicked() {
					a.bdQueueIdea(st, run.CardID, st.runNewIdea)
				}
			}
		})

		// Column 2: Trying (Active Tracks + collapsible N undone)
		ui.Column(c.Key("bd-runs-trying")).Grow(1).MinWidth(200).Padding(10).Radius(10).Background(colBg).Gap(8).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
				ui.Text(c, i18n.T("board.runs.colTrying", "Trying")).FontSize(textSm).FontWeight(600).TextColor(p.Foreground.Alpha(.85))
				ui.Text(c, strconv.Itoa(len(run.Tracks))).FontSize(textXs).TextColor(p.MutedForeground)
			})
			for _, tr := range run.Tracks {
				tr := tr
				ui.Column(c.Key("tr:"+tr.ID)).FillWidth().Padding(9, 10).Radius(8).Background(p.Background).Border(1, p.Border.Alpha(.75)).Gap(5).Children(func() {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						if tr.State == "editing" || tr.State == "verifying" || tr.State == "reviewing" {
							hdsWorking(c, p.Foreground, 9)
						}
						lbl := tr.Label
						if lbl == "" {
							lbl = tr.ID
						}
						ui.Text(c, lbl).Grow(1).MinWidth(0).FontSize(textXs).FontWeight(600).TextColor(p.Foreground).MaxLines(1).Ellipsis("…")
						ui.Text(c, tr.State).FontSize(10).TextColor(p.MutedForeground).NoWrap()
					})
					if tr.Progress != nil && tr.Progress.Tool != "" {
						line := tr.Progress.Tool
						if tr.Progress.Target != "" {
							line += " · " + tr.Progress.Target
						}
						ui.Text(c, line).FontSize(10).TextColor(p.MutedForeground).MaxLines(1).Ellipsis("…")
					}
					if tr.Branch != "" {
						ui.Text(c, tr.Branch).FontSize(10).TextColor(p.MutedForeground.Alpha(.8)).MaxLines(1).Ellipsis("…")
					}
					if tr.Error != "" {
						ui.Text(c, tr.Error).FontSize(10).TextColor(p.Destructive).MaxLines(2).Ellipsis("…")
					}
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						if tr.PaneID != "" {
							if g4Btn(c.Key("tr-open:"+tr.ID), p, g4B{v: g4Ghost, sm: true, icon: bdIChat, iconSize: 11, label: i18n.T("board.openChat", "Open chat")}).Clicked() {
								a.hdsOpenPane(st.host, tr.PaneID)
							}
						}
						if run.Status == "running" && tr.State == "editing" {
							if g4Btn(c.Key("tr-check:"+tr.ID), p, g4B{v: g4Outline, sm: true, label: i18n.T("board.runs.checkNow", "Verify now"), spin: st.runActing == "check"}).Clicked() {
								a.bdCheckCardRun(st, run.CardID, tr.ID)
							}
						}
					})
				})
			}
			// Collapsible N undone drawer
			if len(undone) > 0 {
				lbl := i18n.T("board.runs.undoneCount", "{{n}} undone", "n", strconv.Itoa(len(undone)))
				ub := ui.ButtonBase(c.Key("bd-undone-toggle")).AlignSelf(ui.Start).Height(22).Padding(0, 4).Radius(5).Gap(4).AlignItems(ui.Center).Label(lbl)
				ub.Children(func() {
					ui.Text(c, lbl).FontSize(textXs).TextColor(p.MutedForeground)
					ui.Icon(c, bdIChevron).Size(10, 10).TextColor(p.MutedForeground)
				})
				if ub.Clicked() {
					st.runShowUndone = !st.runShowUndone
				}
				if st.runShowUndone {
					for i, u := range undone {
						if i >= 12 {
							break
						}
						u := u
						row := ui.ButtonBase(c.Key("un:"+u.ID)).FillWidth().Padding(6, 8).Radius(7).Border(1, p.Border.Alpha(.5)).Column().Gap(2).AlignItems(ui.Stretch).Label(u.ID)
						row.Children(func() {
							ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
								ui.Text(c, fmt.Sprintf("#%d · %s", u.Seq, u.Status)).FontSize(10).FontWeight(500).TextColor(p.MutedForeground)
								ui.Spacer(c).Grow(1)
								if u.Metric != nil && run.Verify.Metric != nil {
									ui.Text(c, bdFormatMetricVal(*u.Metric, run.Verify.Metric.Unit)).FontSize(10).TextColor(p.MutedForeground).FontFeatures("tnum")
								}
							})
							txt := u.Hypothesis
							if txt == "" {
								txt = u.Reason
							}
							if txt != "" {
								ui.Text(c, txt).FontSize(10).TextColor(p.MutedForeground.Alpha(.85)).MaxLines(1).Ellipsis("…")
							}
						})
						if row.Clicked() {
							a.bdFetchAttemptDiff(st, run.CardID, u.ID)
						}
					}
				}
			}
		})

		// Column 3: Kept (Breakthroughs + One-tap Land actions)
		ui.Column(c.Key("bd-runs-kept")).Grow(1).MinWidth(200).Padding(10).Radius(10).Background(colBg).Gap(8).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
				ui.Text(c, i18n.T("board.runs.colKept", "Kept")).FontSize(textSm).FontWeight(600).TextColor(p.Foreground.Alpha(.85))
				if len(kept) > 0 {
					ui.Text(c, strconv.Itoa(len(kept))).FontSize(textXs).TextColor(bdKeptColor(p)).FontWeight(600)
				}
			})
			if len(kept) > 0 {
				ui.Row(c).FillWidth().Gap(6).Wrap().Children(func() {
					if g4Btn(c.Key("bd-land-merge"), p, g4B{v: g4Primary, sm: true, icon: bdIMerge, iconSize: 11, label: i18n.T("board.runs.merge", "Merge"), spin: st.runActing == "land"}).Clicked() {
						a.bdLandCardRun(st, run.CardID, run.BestTrackID, "merge")
					}
					if g4Btn(c.Key("bd-land-pr"), p, g4B{v: g4Outline, sm: true, icon: bdIGitPr, iconSize: 11, label: i18n.T("board.runs.openPr", "Open PR"), spin: st.runActing == "land"}).Clicked() {
						a.bdLandCardRun(st, run.CardID, run.BestTrackID, "pr")
					}
				})
			}
			for _, k := range kept {
				k := k
				card := ui.ButtonBase(c.Key("kp:"+k.ID)).FillWidth().Padding(8, 10).Radius(8).Background(p.Background).Border(1, bdKeptColor(p).Alpha(.35)).Column().Gap(4).AlignItems(ui.Stretch).Label(k.ID)
				card.Children(func() {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Text(c, fmt.Sprintf("#%d", k.Seq)).FontSize(textXs).FontWeight(600).TextColor(bdKeptColor(p)).FontFeatures("tnum")
						if k.Metric != nil && run.Verify.Metric != nil {
							ui.Text(c, bdFormatMetricVal(*k.Metric, run.Verify.Metric.Unit)).FontSize(textXs).FontWeight(600).TextColor(p.Foreground).FontFeatures("tnum")
						}
						ui.Spacer(c).Grow(1)
						if k.DiffStat.Files > 0 {
							ui.Text(c, fmt.Sprintf("+%d -%d", k.DiffStat.Insertions, k.DiffStat.Deletions)).FontSize(10).TextColor(p.MutedForeground).FontFeatures("tnum")
						}
					})
					txt := k.Hypothesis
					if txt == "" {
						txt = k.Reason
					}
					if txt != "" {
						ui.Text(c, txt).FontSize(textXs).LineHeight(lhXs).TextColor(p.Foreground).MaxLines(2).Ellipsis("…")
					}
				})
				if card.Clicked() {
					a.bdFetchAttemptDiff(st, run.CardID, k.ID)
				}
			}
			if len(kept) == 0 {
				ui.Text(c, i18n.T("board.runs.noKeptYet", "No improvements kept yet.")).FontSize(textXs).TextColor(p.MutedForeground)
			}
		})
	})
}

// bdRunDiffDialog displays the full Git diff & verification log for any attempt (kept OR undone).
func (a *App) bdRunDiffDialog(c *ui.Context, p *theme.Palette) {
	st := a.bdSt()
	close := func() { st.runDiffOpen = false }
	bdDialog(c, p, "bd-run-diff-dlg", &st.runDiffPres, st.runDiffOpen, close, 720, func() {
		det := st.runAttemptDiff
		title := i18n.T("board.runs.diffTitle", "Attempt Diff")
		sub := ""
		if det != nil {
			title = fmt.Sprintf("#%d · %s", det.Attempt.Seq, strings.ToUpper(det.Attempt.Status))
			sub = det.Attempt.Hypothesis
			if sub == "" {
				sub = det.Attempt.Reason
			}
		}
		g4DlgHeader(c, p, title, sub)
		ui.Column(c).Gap(10).Padding(sgStep6, sgStep16).Children(func() {
			if det == nil {
				ui.Text(c, i18n.T("common.loading", "Loading…")).FontSize(textSm).TextColor(p.MutedForeground)
				return
			}
			if det.Diff != "" {
				ui.Column(c).Gap(4).Children(func() {
					bdFieldLabel(c, p, i18n.T("board.runs.gitDiff", "Git Diff"))
					ui.Scroll(c.Key("bd-diff-scroll")).MaxHeight(340).Radius(8).Background(p.Foreground.Alpha(.04)).Padding(10).Children(func() {
						ui.Column(c).FillWidth().Gap(1).Children(func() {
							for i, line := range strings.Split(det.Diff, "\n") {
								if i > 400 {
									ui.Text(c, "… (truncated)").FontSize(11).TextColor(p.MutedForeground)
									break
								}
								col := p.Foreground.Alpha(.85)
								if strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++") {
									col = bdKeptColor(p)
								} else if strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "---") {
									col = p.Destructive
								} else if strings.HasPrefix(line, "@@") {
									col = p.MutedForeground
								}
								ui.Text(c.Key("dl-"+strconv.Itoa(i)), line).FontSize(11).LineHeight(1.35).TextColor(col).Selectable()
							}
						})
					})
				})
			}
			if det.Log != "" {
				ui.Column(c).Gap(4).Children(func() {
					bdFieldLabel(c, p, i18n.T("board.runs.verifyLog", "Verification Output"))
					ui.Scroll(c.Key("bd-log-scroll")).MaxHeight(180).Radius(8).Background(p.Foreground.Alpha(.04)).Padding(10).Children(func() {
						ui.Text(c, det.Log).FontSize(11).LineHeight(1.35).TextColor(p.MutedForeground).Selectable()
					})
				})
			}
		})
		g4DlgFooter(c, func() {
			ui.Spacer(c).Grow(1)
			if g4Btn(c.Key("bd-diff-close"), p, g4B{v: g4Outline, label: i18n.T("common.close", "Close")}).Clicked() {
				close()
			}
		})
	})
}

// bdOverviewView renders cross-project active work & runs across all boards (#1141).
func (a *App) bdOverviewView(c *ui.Context, p *theme.Palette) {
	st := a.bdSt()
	root := ui.Scroll(c.Key("bd-overview")).Grow(1).MinHeight(0).FillWidth()
	if g3Mounted(root) {
		a.bdFetchOverviewOf(st)
	}
	root.Children(func() {
		ui.Column(c.Key("bd-ov-in")).FillWidth().MaxWidth(960).AlignSelf(ui.Center).Gap(16).Padding(8, 20, 28, 20).Children(func() {
			ov := st.overview
			if ov == nil {
				ui.Text(c, i18n.T("common.loading", "Loading…")).FontSize(textSm).TextColor(p.MutedForeground)
				return
			}
			ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
				ui.Text(c, i18n.T("board.overview.title", "All boards overview")).FontSize(14).FontWeight(600).TextColor(p.Foreground)
				ui.Text(c, fmt.Sprintf("%d %s · %d %s · %d %s",
					ov.Counts.Doing, i18n.T("board.column.doing", "In progress"),
					ov.Counts.NeedsYou, i18n.T("board.needsYou", "Needs you"),
					ov.Counts.ActiveRuns, i18n.T("board.view.runs", "Runs"),
				)).FontSize(textXs).TextColor(p.MutedForeground)
			})
			if len(ov.NeedsYouCards) > 0 {
				ui.Column(c).FillWidth().Gap(6).Children(func() {
					ui.Text(c, i18n.T("board.needsYou", "Needs you")).FontSize(textXs).FontWeight(600).TextColor(hdsOrange500)
					for _, cd := range ov.NeedsYouCards {
						cd := cd
						row := ui.ButtonBase(c.Key("ov-ny:"+cd.ID)).FillWidth().Padding(10, 12).Radius(9).Border(1, hdsOrange500.Alpha(.45)).Row().Gap(8).AlignItems(ui.Center).Label(cd.Title)
						row.Children(func() {
							ui.Text(c, cd.BoardName).FontSize(textXs).TextColor(p.MutedForeground).NoWrap()
							ui.Text(c, cd.Title).Grow(1).MinWidth(0).FontSize(textSm).FontWeight(500).TextColor(p.Foreground).MaxLines(1).Ellipsis("…")
						})
						if row.Clicked() {
							st.view = "board"
							a.bdSelect(cd.BoardID)
						}
					}
				})
			}
			if len(ov.ActiveCards) > 0 {
				ui.Column(c).FillWidth().Gap(6).Children(func() {
					ui.Text(c, i18n.T("board.column.doing", "In progress")).FontSize(textXs).FontWeight(600).TextColor(p.Foreground.Alpha(.8))
					for _, cd := range ov.ActiveCards {
						cd := cd
						row := ui.ButtonBase(c.Key("ov-act:"+cd.ID)).FillWidth().Padding(9, 12).Radius(9).Border(1, p.Border).Row().Gap(8).AlignItems(ui.Center).Label(cd.Title)
						row.Children(func() {
							hdsWorking(c, p.MutedForeground, 9)
							ui.Text(c, cd.BoardName).FontSize(textXs).TextColor(p.MutedForeground).NoWrap()
							ui.Text(c, cd.Title).Grow(1).MinWidth(0).FontSize(textSm).TextColor(p.Foreground).MaxLines(1).Ellipsis("…")
							if cd.Chat != nil && cd.Chat.Progress != nil && cd.Chat.Progress.Tool != "" {
								ui.Text(c, cd.Chat.Progress.Tool).FontSize(textXs).TextColor(p.MutedForeground).NoWrap()
							}
						})
						if row.Clicked() {
							st.view = "board"
							a.bdSelect(cd.BoardID)
						}
					}
				})
			} else if len(ov.Runs) == 0 {
				ui.Text(c, i18n.T("board.overview.empty", "No cards in progress across your boards.")).FontSize(textSm).TextColor(p.MutedForeground)
			}
		})
	})
}

// ── Verify & Autopilot Form Helpers (for bd_dialogs.go) ─────────────

func bdFillVerifyForm(f *bdForm, v *bdVerifySpec, pol *bdAutopilotPolicy, wtBase, wtMode string) {
	f.worktreeBase = wtBase
	f.worktreeMode = wtMode
	if v != nil {
		f.verifyCmd = v.Command
		f.frozenPaths = strings.Join(v.FrozenPaths, ", ")
		f.simplicityBias = v.SimplicityBias
		f.reviewGate = v.ReviewGate != nil && v.ReviewGate.Enabled
		if v.Metric != nil {
			f.metricName = v.Metric.Name
			f.metricUnit = v.Metric.Unit
			f.metricParser = v.Metric.Parser
			f.metricPattern = v.Metric.Pattern
			f.metricDir = v.Metric.Direction
			if v.Metric.Target != nil {
				f.metricTarget = strconv.FormatFloat(*v.Metric.Target, 'f', -1, 64)
			}
		}
	}
	if pol != nil {
		f.autopilotOn = pol.Enabled
		f.keepOrRevert = pol.KeepOrRevert != nil && *pol.KeepOrRevert
		f.tracksCount = len(pol.Tracks)
		if f.tracksCount <= 0 {
			f.tracksCount = 1
		}
		f.syncMode = pol.SyncMode
		if pol.MaxAttempts > 0 {
			f.maxAttempts = strconv.Itoa(pol.MaxAttempts)
		}
		if pol.MaxWallMinutes > 0 {
			f.maxWallMin = strconv.Itoa(pol.MaxWallMinutes)
		}
		if pol.MaxCostUSD > 0 {
			f.maxCostUSD = strconv.FormatFloat(pol.MaxCostUSD, 'f', -1, 64)
		}
	}
}

func bdFormVerifySpec(f *bdForm) *bdVerifySpec {
	cmd := strings.TrimSpace(f.verifyCmd)
	if cmd == "" {
		return nil
	}
	v := &bdVerifySpec{
		Command:        cmd,
		SimplicityBias: f.simplicityBias,
	}
	if fp := strings.TrimSpace(f.frozenPaths); fp != "" {
		for _, part := range strings.Split(fp, ",") {
			if t := strings.TrimSpace(part); t != "" {
				v.FrozenPaths = append(v.FrozenPaths, t)
			}
		}
	}
	if f.reviewGate {
		v.ReviewGate = &bdReviewSpec{Enabled: true}
	}
	if mn := strings.TrimSpace(f.metricName); mn != "" {
		dir := f.metricDir
		if dir != "higher" {
			dir = "lower"
		}
		parser := f.metricParser
		if parser == "" {
			parser = "regex"
		}
		m := &bdMetricSpec{
			Name:      mn,
			Unit:      strings.TrimSpace(f.metricUnit),
			Parser:    parser,
			Pattern:   strings.TrimSpace(f.metricPattern),
			Direction: dir,
		}
		if tgt, err := strconv.ParseFloat(strings.TrimSpace(f.metricTarget), 64); err == nil {
			m.Target = &tgt
		}
		v.Metric = m
	}
	return v
}

func bdFormAutopilotPolicy(f *bdForm) *bdAutopilotPolicy {
	if !f.autopilotOn && strings.TrimSpace(f.verifyCmd) == "" {
		return nil
	}
	if !f.autopilotOn {
		return &bdAutopilotPolicy{Enabled: false}
	}
	pol := &bdAutopilotPolicy{
		Enabled:  true,
		SyncMode: f.syncMode,
	}
	if f.keepOrRevert {
		k := true
		pol.KeepOrRevert = &k
	}
	if f.tracksCount > 1 {
		for i := 0; i < min(8, f.tracksCount); i++ {
			pol.Tracks = append(pol.Tracks, bdTrackSpec{ID: fmt.Sprintf("t%d", i+1)})
		}
	}
	if n, err := strconv.Atoi(strings.TrimSpace(f.maxAttempts)); err == nil && n > 0 {
		pol.MaxAttempts = n
	}
	if n, err := strconv.Atoi(strings.TrimSpace(f.maxWallMin)); err == nil && n > 0 {
		pol.MaxWallMinutes = n
	}
	if v, err := strconv.ParseFloat(strings.TrimSpace(f.maxCostUSD), 64); err == nil && v > 0 {
		pol.MaxCostUSD = v
	}
	return pol
}

// bdVerifyAutopilotFields renders the compact Verify + Autopilot settings inside Board/Card dialogs.
func (a *App) bdVerifyAutopilotFields(c *ui.Context, p *theme.Palette, st *bdState, f *bdForm, keyPrefix string, dir, boardID string) {
	a.bdFetchVerifyPresets(st, f, dir, boardID)
	ui.Column(c.Key(keyPrefix+"-verify-sec")).FillWidth().Gap(8).Children(func() {
		ui.Column(c).Gap(4.875).Children(func() {
			bdFieldLabel(c, p, i18n.T("board.verify.command", "Verification command"))
			g3Input(c.Key(keyPrefix+"-verify-cmd"), p, &f.verifyCmd, i18n.T("board.verify.commandPh", "e.g. go test ./... or pnpm test"))
			if len(f.verifyPresets) > 0 && strings.TrimSpace(f.verifyCmd) == "" {
				ui.Row(c).Gap(4.875).Wrap().Children(func() {
					for _, pr := range f.verifyPresets {
						pr := pr
						pb := ui.ButtonBase(c.Key(keyPrefix+"-pr:"+pr.ID)).Height(20).Padding(0, 7).Radius(radiusMd).Border(1, p.Border).AlignItems(ui.Center).Label(pr.Label)
						pb.Children(func() {
							ui.Text(c, pr.Label).FontSize(10).TextColor(p.MutedForeground).NoWrap()
						})
						if pb.Clicked() {
							f.verifyCmd = pr.Verify.Command
							f.simplicityBias = pr.Verify.SimplicityBias
							f.frozenPaths = strings.Join(pr.Verify.FrozenPaths, ", ")
							if pr.Verify.Metric != nil {
								f.metricName = pr.Verify.Metric.Name
								f.metricUnit = pr.Verify.Metric.Unit
								f.metricParser = pr.Verify.Metric.Parser
								f.metricPattern = pr.Verify.Metric.Pattern
								f.metricDir = pr.Verify.Metric.Direction
							}
						}
					}
				})
			}
		})
		if strings.TrimSpace(f.verifyCmd) != "" {
			ui.Row(c.Key(keyPrefix+"-ap-on")).FillWidth().Gap(9.75).AlignItems(ui.Center).Children(func() {
				label := i18n.T("board.autopilot.enable", "Autopilot (iterate until verified)")
				ui.Text(c, label).Grow(1).MinWidth(0).FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground).TextAlign(ui.Start)
				if cmpSwitch(c, p, label, f.autopilotOn, false) {
					f.autopilotOn = !f.autopilotOn
					if f.tracksCount <= 0 {
						f.tracksCount = 1
					}
				}
			})
			if f.autopilotOn {
				ui.Row(c).FillWidth().Gap(8).Children(func() {
					ui.Column(c).Grow(1).Gap(4).Children(func() {
						bdFieldLabel(c, p, i18n.T("board.verify.metric", "Target metric (optional)"))
						g3Input(c.Key(keyPrefix+"-m-name"), p, &f.metricName, "val_bpb / ns/op")
					})
					ui.Column(c).Width(90).Gap(4).Children(func() {
						bdFieldLabel(c, p, i18n.T("board.verify.targetVal", "Target"))
						g3Input(c.Key(keyPrefix+"-m-tgt"), p, &f.metricTarget, "0.95")
					})
				})
				ui.Row(c.Key(keyPrefix+"-kor")).FillWidth().Gap(9.75).AlignItems(ui.Center).Children(func() {
					label := i18n.T("board.autopilot.keepOrRevert", "Keep improvements, undo regressions")
					ui.Text(c, label).Grow(1).MinWidth(0).FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground).TextAlign(ui.Start)
					if cmpSwitch(c, p, label, f.keepOrRevert, false) {
						f.keepOrRevert = !f.keepOrRevert
					}
				})
				ui.Row(c.Key(keyPrefix+"-rg")).FillWidth().Gap(9.75).AlignItems(ui.Center).Children(func() {
					label := i18n.T("board.autopilot.reviewGate", "Zero-context review gate")
					ui.Text(c, label).Grow(1).MinWidth(0).FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground).TextAlign(ui.Start)
					if cmpSwitch(c, p, label, f.reviewGate, false) {
						f.reviewGate = !f.reviewGate
					}
				})
				ui.Column(c).Gap(4).Children(func() {
					bdFieldLabel(c, p, i18n.T("board.verify.frozen", "Frozen paths (immutable)"))
					g3Input(c.Key(keyPrefix+"-frozen"), p, &f.frozenPaths, "*_test.go, eval/**")
				})
				ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, i18n.T("board.autopilot.tracks", "Parallel tracks")).Grow(1).FontSize(textSm).TextColor(p.Foreground)
					if f.tracksCount < 1 {
						f.tracksCount = 1
					}
					g := ghostIcon{w: 24, radius: radiusMd, icon: 12, fg: p.MutedForeground, hoverFg: p.Foreground}
					g.disabled = f.tracksCount <= 1
					if g.build(c.Key(keyPrefix+"-tr-dec"), p, bdIMinus, "Fewer").Clicked() && f.tracksCount > 1 {
						f.tracksCount--
					}
					ui.Text(c, strconv.Itoa(f.tracksCount)).Width(22).FontSize(textSm).TextColor(p.Foreground).TextAlign(ui.Center).FontFeatures("tnum")
					g.disabled = f.tracksCount >= 8
					if g.build(c.Key(keyPrefix+"-tr-inc"), p, bdIPlus, "More").Clicked() && f.tracksCount < 8 {
						f.tracksCount++
					}
				})
			}
		}
	})
}

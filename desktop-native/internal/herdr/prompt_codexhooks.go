package herdr

// Codex runs no hook before the user trusts it, and asks on its /hooks panel.
// First the events, with a count in a wide pane and a mark in a narrow one:
//
//	  ⚠ 5 hooks need review before they can run.
//
//	  Event               Active/Installed
//
//	› PreToolUse          0/2 !
//	  PermissionRequest   0/0
//	↓
//
//	  t trust all · enter review · esc close
//
// Then an event's hooks, with what the one under the cursor runs:
//
//	  PreToolUse hooks
//	  2 hooks need review before they can run.
//
//	› [!]  1  Unnamed hook · new
//	  [!]  2  Unnamed hook · new
//
//	  Event     PreToolUse
//	  Matcher   Bash
//	  Command   python3 .codex/hooks/format-check.py --all
//	            --verbose
//	  Trust     New hook - review required
//
//	  t trust · esc back
//
// The rows are a table, no choices to press, so the chat showed nothing, or
// its columns one letter to a row with no button that trusts (GitHub: #1353).

import (
	"strconv"
	"strings"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/lazyre"
)

var (
	reCodexHooksFoot  = lazyre.New(`^(?:(?:t trust all · enter review|t trust|space/enter toggle) · )?esc (?:close|back)$`)
	reCodexHooksCount = lazyre.New(`^(?:⚠ )?(\d+) hooks? needs? review before\b`)
	reCodexHooksTitle = lazyre.New(`^[A-Za-z]+ hooks$`)
	reCodexHooksEvent = lazyre.New(`^([› ]) ([A-Za-z]+) +(?:\d+ +\d+ +(\d+)(?: |$)|(\d+)/(\d+)( !)?$)`)
	reCodexHooksRow   = lazyre.New(`^([› ]) \[(.)\] +\d+ +(\S.*)$`)
	reCodexHooksField = lazyre.New(`^  ([A-Z][A-Za-z ]*?)(  +)(\S.*)$`)
	// Said after a hook's name in its row.
	reCodexHooksState = lazyre.New(` · [a-z ]+$`)
)

// codexHookEvents is the order the panel lists them in.
var codexHookEvents = []string{
	"PreToolUse", "PermissionRequest", "PostToolUse", "PreCompact", "PostCompact", "SessionStart", "SessionEnd",
	"UserPromptSubmit", "SubagentStart", "SubagentStop", "Stop", "Interrupt", "PreModelRequest", "PostModelRequest",
}

// codexHooks is the review a /hooks panel on lines waits for, nil when it
// waits for none: nothing there is left to trust.
func codexHooks(lines []string) *PendingPrompt {
	foot := len(lines) - 1
	for foot >= 0 && strings.TrimSpace(lines[foot]) == "" {
		foot--
	}
	if foot < 0 || !reCodexHooksFoot.MatchString(strings.TrimSpace(lines[foot])) {
		return nil
	}
	ask, count := -1, 0
	for i := foot - 1; i >= 0 && i > foot-80; i-- {
		if m := reCodexHooksCount.FindStringSubmatch(strings.TrimSpace(lines[i])); m != nil {
			ask = i
			count, _ = strconv.Atoi(m[1])
			break
		}
	}
	if ask < 0 {
		return nil
	}
	question := strings.TrimPrefix(strings.TrimSpace(lines[ask]), "⚠ ")
	at := ask + 1
	for ; at < foot && strings.TrimSpace(lines[at]) != ""; at++ {
		question = promptJoin(question, strings.TrimSpace(lines[at]))
	}
	p := &PendingPrompt{Question: &question, Cursor: -1, Bare: true, Cancel: true}
	add := func(label string, keys ...[]string) {
		p.Options = append(p.Options, PromptOption{Number: chatItoa(len(p.Options) + 1), Label: label, Keys: keys})
	}
	title := strings.TrimSpace(lines[max(ask-1, 0)])
	if reCodexHooksTitle.MatchString(title) {
		p.Header = &title
		p.Context = codexHookReview(lines[at:foot], count, add)
	} else {
		codexHookList(lines[at:foot], count, add)
	}
	if len(p.Options) == 0 {
		return nil
	}
	return p
}

// codexHookList adds a choice for every event with hooks to review.
func codexHookList(rows []string, count int, add func(string, ...[]string)) {
	type event struct {
		name   string
		review int
		told   bool // the pane is wide enough for a count
	}
	var events []event
	cursor, seen := -1, 0
	above, below := false, false
	for _, r := range rows {
		switch t := strings.TrimSpace(r); t {
		case "↑":
			above = true
		case "↓":
			below = true
		}
		m := reCodexHooksEvent.FindStringSubmatch(strings.TrimRight(r, " "))
		if m == nil {
			continue
		}
		e := event{name: m[2], told: m[3] != ""}
		if e.told {
			e.review, _ = strconv.Atoi(m[3])
		} else if m[6] != "" {
			active, _ := strconv.Atoi(m[4])
			installed, _ := strconv.Atoi(m[5])
			e.review = max(installed-active, 1)
		}
		if m[1] == "›" {
			cursor = len(events)
		}
		seen += e.review
		events = append(events, e)
	}
	if cursor < 0 {
		return
	}
	for i, e := range events {
		if e.review == 0 {
			continue
		}
		label := e.name
		if e.told && e.review > 1 {
			label += " (" + strconv.Itoa(e.review) + ")"
		}
		add(label, append(MoveKeys(i-cursor), "enter"))
	}
	if seen < count && (above || below) {
		// The cursor goes round: up from the first row is the last one.
		first := cursor
		if above {
			first = indexOf(codexHookEvents, events[cursor].name)
		}
		keys := MoveKeys(len(events) - cursor)
		if below && first >= 0 {
			keys = MoveKeys(-first - 1)
		}
		add(i18n.T("herdr.codexHooks.more", "Show more events"), keys)
	}
	add(i18n.T("herdr.codexHooks.trustAll", "Trust all"), []string{"t"})
}

// codexHookReview adds what can be done with the hook under the cursor, and
// says what it is.
func codexHookReview(rows []string, count int, add func(string, ...[]string)) *PromptContext {
	ctx := &PromptContext{Detail: []string{}, Notes: []string{}, Untitled: true}
	var review []bool
	cursor, seen := -1, 0
	below := false
	type field struct {
		name string
		rows []promptRow
	}
	var fields []field
	column := 0
	for _, r := range rows {
		r = strings.TrimRight(r, " ")
		if m := reCodexHooksRow.FindStringSubmatch(r); m != nil && len(fields) == 0 {
			if m[1] == "›" {
				cursor = len(review)
				if name := reCodexHooksState.ReplaceAllString(m[3], ""); name != "Unnamed hook" {
					ctx.Detail = append(ctx.Detail, name)
				}
			}
			review = append(review, m[2] == "!")
			if m[2] == "!" {
				seen++
			}
			continue
		}
		if strings.TrimSpace(r) == "↓" {
			below = true
			continue
		}
		if m := reCodexHooksField.FindStringSubmatch(r); m != nil && (column == 0 || 2+len(m[1])+len(m[2]) == column) {
			column = 2 + len(m[1]) + len(m[2])
			fields = append(fields, field{m[1], []promptRow{{m[3], cellsOf(r)}}})
			continue
		}
		if n := len(fields); n > 0 && len(r) > column && strings.TrimSpace(r[:column]) == "" {
			fields[n-1].rows = append(fields[n-1].rows, promptRow{r[column:], cellsOf(r)})
		}
	}
	if cursor < 0 {
		return nil
	}
	width := screenWidth(rows)
	for _, f := range fields {
		text := codexHookValue(f.rows, width, column)
		switch f.name {
		case "Command":
			ctx.Command = &text
		case "Event", "Mode", "Timeout", "Trust":
		default:
			ctx.Detail = append(ctx.Detail, f.name+": "+text)
		}
	}
	// The next one to review under the cursor, else over it; 0 for none.
	next, over := 0, 0
	for i := len(review) - 1; i >= 0; i-- {
		switch {
		case !review[i]:
		case i > cursor:
			next = i - cursor
		case i < cursor && over == 0:
			over = i - cursor
		}
	}
	if next == 0 && below && seen < count {
		next = len(review) - cursor
	}
	back := []string{"esc"}
	if !review[cursor] {
		if next == 0 {
			next = over
		}
		if next != 0 {
			add(i18n.T("herdr.codexHooks.next", "Show the next one"), MoveKeys(next))
		}
		return ctx
	}
	after, skip := back, back
	if next != 0 {
		after, skip = MoveKeys(next), MoveKeys(next)
	} else if over != 0 {
		after = MoveKeys(over)
	}
	add(i18n.T("herdr.codexHooks.trust", "Trust this hook"), []string{"t"}, after)
	add(i18n.T("herdr.codexHooks.skip", "Don't trust"), skip)
	return ctx
}

// codexHookValue is a field's words put together again: Codex breaks a row at
// a space, and also after a "/" and a word's "-". Only a piece with none of
// them that is longer than a row is cut, and then fills its row alone.
func codexHookValue(rows []promptRow, width, column int) string {
	out := rows[0].text
	for k, r := range rows[1:] {
		prev := rows[k].text
		n := len(prev)
		switch {
		case strings.HasSuffix(prev, "/"),
			n > 1 && prev[n-1] == '-' && prev[n-2] != ' ' && prev[n-2] != '-',
			!strings.ContainsAny(prev, " /-") && cellsOf(prev) >= width-column:
			out += r.text
		default:
			out += " " + r.text
		}
	}
	return out
}

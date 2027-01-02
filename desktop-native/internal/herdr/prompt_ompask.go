package herdr

// omp's own `ask` tool shows a form in a box docked above its composer, one
// question open at a time (ui/styles/forms/html-form.ts):
//
//	╭─ Ask · 1 of 3 answered ──────────────────────╮
//	│ ✓ Where should the cart be kept?             │
//	│    ✓ SQLite file   Redis                     │
//	│                                              │
//	│ Which checks should run before each release? │
//	│ ❯ ☑ Unit tests                               │
//	│   ☐ Type check                               │
//	│   ☐ Other: type your own                     │
//	│                                              │
//	│ ○ Name of the release branch                 │
//	│   release/next                               │
//	│                                              │
//	│   Submit                                     │
//	╰──────────────────────────────────────────────╯
//	  ⎋ Working…
//	 π > ⬢ Model > …/shop-service ▶─0.0%──
//	╰─
//
// Nothing in it is numbered, and the composer under it stays, so the chat
// showed no question at all, and a message sent from it threw the form away
// (GitHub: #1635).
//
// Its keys: ↑/↓ move in the open question, Tab and shift+Tab go to the next
// and the previous one (to its answer, or its first row), Enter picks and goes
// on (a form of one question is sent by it), Space ticks a box. Esc gives the
// keys to the composer, where shift+Tab takes them back and a second Esc
// cancels the form. A form without the keys draws no ❯. Alt+H folds it to one
// line, which swallows all that is typed until Enter unfolds it:
//
//	Ask hidden: Where should the cart be kept? · ⌥H/⏎ show · ⎋ composer

import (
	"strconv"
	"strings"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/lazyre"
)

var (
	reOmpAskCount  = lazyre.New(`^(?:(.*) · )?(\d+) of (\d+) answered$`)
	reOmpAskTimer  = lazyre.New(`\s*\([0-9][0-9hms: ]*\)$`)
	reOmpAskSkips  = lazyre.New(`^\S{1,3} +Sending your( message|$)`)
	reOmpAskOption = lazyre.New(`^(❯ |  )([◉○☑☐])(?: (.*))?$`)
	reOmpAskField  = lazyre.New(`^  │(?: (.*))?$`)
	reOmpAskValue  = lazyre.New(`^‹ (.*) ›  (\d+)/(\d+)$`)
	reOmpAskPopUp  = lazyre.New(`^  ╭─(↑?)─*╮$`)
	reOmpAskPopEnd = lazyre.New(`^  ╰─(↓?)─*╯$`)
	reOmpAskPopRow = lazyre.New(`^  │ (❯ |  )(.*?) *(✓)? *│$`)
	reOmpAskSubmit = lazyre.New(`^(❯ |  )Submit(?: .*)?$`)
	reOmpAskButton = lazyre.New(`(❯ |  )(\S+(?: \S+)*)`)
	reOmpAskFlag   = lazyre.New(`  \d+ flagged$`)
	reOmpAskFold   = lazyre.New(`^([✓○!]) (\S.*)$`)
	reOmpAskNote   = lazyre.New(`^ +Note for .* · `)
	reOmpAskNoted  = lazyre.New(`^(.*\S) +✎ (.*)$`)
	reOmpAskRange  = lazyre.New(`^(.*\S)  ([≥≤] \S+|\S+–\S+)$`)
	reOmpAskPills  = lazyre.New(` {3,}`)
	reOmpAskList   = lazyre.New(`^(?:•|\d+\.) `)
	reOmpAskHidden = lazyre.New(`^(\S.*) hidden: (.*?)(?: · [^·]*)? · [^·]*(?:composer|…)$`)
	reOmpAskOthers = lazyre.New(` \(\+\d+ more\)$`)
)

// ompAskForm is the form's box on the screen.
type ompAskForm struct {
	title string // its own, "" for omp's "Ask"
	// answered of total questions, total 0 for a form of one.
	answered, total int
	rows            []string // without the frame and the scroll bar
	// scrolls: it has more rows than the box shows; cut: also over the first.
	scrolls, cut bool
}

// ompAskBox is the open form on lines, nil when there is none. The box of an
// answered one stays in the conversation, as "─── ? Ask".
func ompAskBox(lines []string) *ompAskForm {
	below := 0
	for bottom := len(lines) - 1; bottom > 0 && below < 16; bottom-- {
		t := strings.TrimSpace(lines[bottom])
		if t == "" {
			continue
		}
		if ascii, ok := isOmpApprovalBottom(t); ok && below > 0 {
			if f := ompAskBoxAt(lines, bottom, ascii); f != nil {
				// The composer is right under it: a form an agent quotes has
				// the end of its code block or the next box there.
				for _, l := range lines[bottom+1:] {
					if u := strings.TrimSpace(l); u != "" {
						if isRule(u) || strings.HasPrefix(u, "╭") || strings.HasPrefix(u, "┌") || strings.HasPrefix(u, "```") {
							return nil
						}
						return f
					}
				}
				return nil
			}
		}
		below++
	}
	return nil
}

func ompAskBoxAt(lines []string, bottom int, ascii bool) *ompAskForm {
	var rows []string
	for i := bottom - 1; i >= 0; i-- {
		if row, ok := ompApprovalInner(lines[i], ascii); ok {
			rows = append([]string{row}, rows...)
			continue
		}
		title, ok := ompApprovalTopTitle(lines[i], ascii)
		if !ok || title == "" || strings.HasPrefix(title, "─") || strings.HasPrefix(title, "-") || strings.HasPrefix(title, "Allow ") {
			return nil
		}
		f := ompAskTitled(title)
		named := f.total == 0 && f.title != ""
		f.take(rows)
		// A single question under its own title: only the form's rows tell it
		// from any other box.
		if named && f.submitRow() < 0 {
			return nil
		}
		return f
	}
	return nil
}

// ompAskTitled is a form with this title: its own or omp's "Ask", how far it
// is, and the time left.
func ompAskTitled(title string) *ompAskForm {
	f := &ompAskForm{title: reOmpAskTimer.ReplaceAllString(title, "")}
	if m := reOmpAskCount.FindStringSubmatch(f.title); m != nil {
		f.title = m[1]
		f.answered, _ = strconv.Atoi(m[2])
		f.total, _ = strconv.Atoi(m[3])
	}
	if f.title == "Ask" {
		f.title = ""
	}
	return f
}

// take keeps the rows of the form: not the notice under them, nor the scroll
// bar on their right.
func (f *ompAskForm) take(rows []string) {
	for i := len(rows) - 1; i >= 0 && i >= len(rows)-5; i-- {
		if reOmpAskSkips.MatchString(rows[i]) {
			rows = rows[:i]
			break
		}
	}
	thumb, all := false, len(rows) > 0
	for _, r := range rows {
		thumb = thumb || strings.HasSuffix(r, "█")
		all = all && (strings.HasSuffix(r, "█") || strings.HasSuffix(r, "│"))
	}
	f.scrolls = thumb && all
	f.cut = f.scrolls && !strings.HasSuffix(rows[0], "█")
	for _, r := range rows {
		if f.scrolls {
			r = strings.TrimSuffix(strings.TrimSuffix(r, "█"), "│")
		}
		f.rows = append(f.rows, strings.TrimRight(r, " "))
	}
}

// submitRow is the row of buttons that ends the form, -1 when it is out of
// sight.
func (f *ompAskForm) submitRow() int {
	for i := len(f.rows) - 1; i >= 0; i-- {
		if f.rows[i] == "" {
			continue
		}
		if reOmpAskSubmit.MatchString(f.rows[i]) {
			return i
		}
		break
	}
	return -1
}

// ompAskHidden is the line of a folded form, its title and its question. It
// stands over omp's composer, whose row starts with "╰─" ("+-" in plain letters).
func ompAskHidden(lines []string) (title, question string, ok bool) {
	composer := false
	for i, below := len(lines)-1, 0; i >= 0 && below < 8; i-- {
		t := strings.TrimRight(lines[i], " ")
		if t == "" {
			continue
		}
		if composer {
			if m := reOmpAskHidden.FindStringSubmatch(t); m != nil {
				return m[1], reOmpAskOthers.ReplaceAllString(m[2], ""), true
			}
		}
		composer = composer || strings.HasPrefix(t, "╰─") && !strings.HasSuffix(t, "╯") || strings.HasPrefix(t, "+-") && !strings.HasSuffix(t, "+")
		below++
	}
	return "", "", false
}

// OmpAskShows reports whether a form of omp's waits on lines, open or folded.
func OmpAskShows(lines []string) bool {
	_, _, hidden := ompAskHidden(lines)
	return hidden || ompAskBox(lines) != nil
}

// ompAsk is the question of omp's form that is open on lines, nil when there
// is no form or nothing in it a card can answer (a note being written, a deck
// of cards to swipe).
func ompAsk(lines []string) *PendingPrompt {
	if title, question, ok := ompAskHidden(lines); ok {
		// Who has the keys can't be told: shift+Tab gives them to the form.
		p := &PendingPrompt{Cursor: -1, Bare: true, Cancel: true, CancelKeys: [][]string{{"shift+tab"}, {"esc"}, {"esc"}}}
		if head := ompAskTitled(title).header(); head != "" {
			p.Header = &head
		}
		if question != "…" {
			p.Question = &question
		}
		show := ompAskMore("enter")
		show.Keys = append([][]string{{"shift+tab"}}, show.Keys...)
		p.add(show)
		return p
	}
	f := ompAskBox(lines)
	if f == nil {
		return nil
	}
	away := true // the composer has the keys
	for _, r := range f.rows {
		if reOmpAskNote.MatchString(r) {
			return nil
		}
		if strings.HasPrefix(r, "❯ ") {
			away = false
		}
	}
	submit := f.submitRow()
	if submit >= 0 && strings.Contains(f.rows[submit], "❯ ") {
		away = false
	}

	p := &PendingPrompt{Cursor: -1, Bare: true, Cancel: true, CancelKeys: [][]string{{"esc"}, {"esc"}}}
	if away {
		p.CancelKeys = p.CancelKeys[:1]
	}
	if head := f.header(); head != "" {
		p.Header = &head
	}
	ok := false
	start, end := f.open()
	switch {
	case submit >= 0 && strings.Contains(f.rows[submit], "❯ "), start < 0 && submit >= 0:
		ok = f.review(p, submit, away)
	case start < 0:
	case reOmpAskOption.MatchString(f.rows[start]):
		ok = f.choices(p, start, end, away)
	default:
		ok = f.field(p, start, end, away)
	}
	if !ok {
		return nil
	}
	return p
}

// header is the form's own title and how far it is.
func (f *ompAskForm) header() string {
	if f.total == 0 {
		return f.title
	}
	n := i18n.T("herdr.ompAsk.progress", "{{answered}} of {{total}} answered", "answered", strconv.Itoa(f.answered), "total", strconv.Itoa(f.total))
	if f.title == "" {
		return n
	}
	return f.title + " · " + n
}

// open is the open question's rows, first and last: its choices or its field.
// -1 when every question is folded.
func (f *ompAskForm) open() (int, int) {
	for i := len(f.rows) - 1; i >= 0; i-- {
		r := f.rows[i]
		if !reOmpAskOption.MatchString(r) && !reOmpAskField.MatchString(r) && !reOmpAskPopEnd.MatchString(r) {
			continue
		}
		start, end := i, i
		if reOmpAskOption.MatchString(r) {
			more := func(k int) bool { return strings.HasPrefix(f.rows[k], "    ") }
			for end+1 < len(f.rows) && more(end+1) {
				end++
			}
			for start > 0 && (more(start-1) || reOmpAskOption.MatchString(f.rows[start-1])) {
				start--
			}
			// The start of a choice that scrolled out.
			for start < i && !reOmpAskOption.MatchString(f.rows[start]) {
				start++
			}
			return start, end
		}
		for start > 0 && strings.HasPrefix(f.rows[start-1], "  ") &&
			(reOmpAskField.MatchString(f.rows[start-1]) || reOmpAskPopUp.MatchString(f.rows[start-1]) || reOmpAskPopEnd.MatchString(f.rows[start-1])) {
			start--
		}
		for end+1 < len(f.rows) && strings.HasPrefix(f.rows[end+1], "    ") {
			end++ // what is wrong with the answer
		}
		return start, end
	}
	return -1, -1
}

// about reads what stands over the open question on row start: its question,
// and what the form says before it.
func (f *ompAskForm) about(p *PendingPrompt, start int) {
	// A long paragraph keeps a row between itself and its choices.
	end := start
	if end > 0 && f.rows[end-1] == "" {
		end--
	}
	label := end
	for label > 0 && f.rows[label-1] != "" {
		label--
	}
	if label < end && (reOmpAskFold.MatchString(f.rows[label]) || strings.HasPrefix(f.rows[end-1], "    ")) {
		label = end // another question's, or the end of a choice cut at the top
	}
	if end == start && label < end {
		// Its own label is drawn with the cursor, the rest of it set in.
		own := end
		for own > label && strings.HasPrefix(f.rows[own-1], "  ") {
			own--
		}
		if own > label && strings.HasPrefix(f.rows[own-1], "❯ ") {
			own--
		}
		if own < end {
			label = own
		}
	}
	question := ""
	for _, r := range f.rows[label:end] {
		question = promptJoin(question, strings.TrimSpace(strings.TrimPrefix(r, "❯ ")))
	}
	question = strings.TrimSuffix(question, " *")
	if m := reOmpAskRange.FindStringSubmatch(question); m != nil {
		question = strings.TrimSuffix(m[1], " *") + " (" + m[2] + ")"
	}
	if question != "" {
		if label == 0 && f.cut {
			question = "… " + question
		}
		p.Question = &question
	}

	_, text := ompAskFolds(f.rows[:label])
	for f.cut && len(text) > 0 && strings.HasPrefix(text[0], "  ") {
		text = text[1:] // what is left of a question or a choice cut at the top
	}
	ctx := &PromptContext{Detail: []string{}, Notes: []string{}}
	table, fresh := false, true
	for _, r := range text {
		table = table || strings.ContainsAny(r, "│┼") || strings.Contains(r, "───")
		n := len(ctx.Detail)
		switch {
		case r == "":
			fresh = true
			continue
		case fresh || reOmpAskList.MatchString(r):
			ctx.Detail = append(ctx.Detail, strings.TrimSpace(r))
		default:
			ctx.Detail[n-1] = promptJoin(ctx.Detail[n-1], strings.TrimSpace(r))
		}
		fresh = false
	}
	if f.cut && len(ctx.Detail) > 0 && text[0] != "" {
		ctx.Detail[0] = "… " + ctx.Detail[0]
	}
	if table {
		raw := strings.Trim(strings.Join(text, "\n"), "\n")
		ctx.Detail, ctx.Raw = []string{}, &raw
	}
	if len(ctx.Detail) > 0 || ctx.Raw != nil {
		p.Context = ctx
	}
}

// ompAskFolded is a question of the form that isn't open.
type ompAskFolded struct {
	mark, question, answer string
}

// ompAskFolds takes the folded questions out of rows; text is the rest.
func ompAskFolds(rows []string) (folds []ompAskFolded, text []string) {
	for i := 0; i < len(rows); i++ {
		m := reOmpAskFold.FindStringSubmatch(rows[i])
		if m == nil {
			text = append(text, rows[i])
			continue
		}
		q := ompAskFolded{mark: m[1], question: m[2]}
		var more []string
		for i+1 < len(rows) && strings.HasPrefix(rows[i+1], "  ") {
			i++
			more = append(more, rows[i])
		}
		if q.mark == "!" && len(more) > 1 {
			more = more[:len(more)-1] // "Required"
		}
		if n := len(more); n > 0 {
			q.answer = ompAskAnswer(q.mark, more[n-1])
			for _, r := range more[:n-1] {
				q.question = promptJoin(q.question, strings.TrimSpace(r))
			}
		}
		q.question = strings.TrimSuffix(q.question, " *")
		folds = append(folds, q)
	}
	return folds, text
}

// ompAskAnswer is a folded question's answer: the text in its field, or its
// ticked choices out of all of them in a row. "" when the row was cut before
// them.
func ompAskAnswer(mark, row string) string {
	if mark != "✓" {
		return i18n.T("herdr.ompAsk.noAnswer", "Not answered")
	}
	t := strings.TrimSpace(row)
	if !strings.HasPrefix(row, "   ") && !strings.HasPrefix(t, "✓ ") {
		return t
	}
	var ticked []string
	for _, pill := range reOmpAskPills.Split(t, -1) {
		if s, ok := strings.CutPrefix(pill, "✓ "); ok {
			ticked = append(ticked, s)
		} else if s, ok := strings.CutPrefix(pill, "Other: "); ok {
			ticked = append(ticked, s)
		}
	}
	return strings.Join(ticked, ", ")
}

// choices is an open question with a list: one answer, or a box at each.
func (f *ompAskForm) choices(p *PendingPrompt, start, end int, away bool) bool {
	f.about(p, start)
	boxes, own := false, false
	for _, r := range f.rows[start : end+1] {
		m := reOmpAskOption.FindStringSubmatch(r)
		if m == nil {
			t := strings.TrimSpace(r)
			o := &p.Options[len(p.Options)-1]
			switch {
			case own && !strings.HasPrefix(r, "     "), t == "Required":
				o.Detail = t
			default:
				o.Label = promptJoin(o.Label, t)
			}
			continue
		}
		o := PromptOption{Label: m[3], Selected: m[1] == "❯ "}
		ticked := m[2] == "◉" || m[2] == "☑"
		if m[2] == "☑" || m[2] == "☐" {
			boxes = true
		}
		o.Checked = &ticked
		own = strings.HasPrefix(o.Label, "Other:")
		p.add(o)
	}
	answer, at := -1, -1 // the row Tab goes to, and the one the cursor is on
	for i := range p.Options {
		o := &p.Options[i]
		if m := reOmpAskNoted.FindStringSubmatch(o.Label); m != nil {
			o.Label, o.Detail = m[1], m[2]
		}
		if said, ok := strings.CutPrefix(o.Label, "Other:"); ok && i == len(p.Options)-1 {
			o.Write = &PromptWrite{}
			said = strings.TrimSpace(said)
			if strings.HasPrefix("type your own", strings.TrimSuffix(said, "…")) {
				o.Label = "Type something"
			} else {
				o.Label, o.Write.Erase = said, len([]rune(said))+end-start
				if answer < 0 {
					answer = i
				}
			}
			if !boxes {
				o.Write.Done = [][]string{{"enter"}}
			}
		}
		if *o.Checked && answer < 0 {
			answer = i
		}
		if o.Selected {
			at = i
		}
	}
	last := len(p.Options) - 1
	before := start == 0 || p.Question == nil
	after := p.Options[last].Write == nil && end == len(f.rows)-1
	if away && (before || after && answer < 0) {
		// Where Tab would land is out of sight.
		p.Options = nil
		p.add(ompAskMore("shift+tab"))
		return true
	}
	if !away && at < 0 {
		return false
	}
	p.Cursor = at
	for i := range p.Options {
		o := &p.Options[i]
		switch {
		case o.Write != nil:
			o.Keys = ompAskKeys(away, at, max(answer, 0), i)
		case boxes:
			o.Keys = ompAskKeys(away, at, max(answer, 0), i, "space")
		default:
			o.Keys = ompAskKeys(away, at, max(answer, 0), i, "enter")
		}
		if !boxes {
			// One answer: the card shows which by the row, not by a box.
			o.Selected = i == at || away && i == answer
			o.Checked = nil
		}
	}
	if !away && after {
		p.add(ompAskMore(MoveKeys(last + 1 - at)...))
	}
	if !away && before {
		p.Options = append([]PromptOption{ompAskMore(MoveKeys(-at - 1)...)}, p.Options...)
		p.Cursor++
		for i := range p.Options {
			p.Options[i].Number = strconv.Itoa(i + 1)
		}
	}
	if boxes || f.total > 0 {
		f.goOn(p, away)
	}
	return true
}

// ompAskKeys takes the cursor from row at to row to and presses then. Without
// the keys the form takes them back first, on the row it had: a Tab and a
// shift+Tab go to the question's answer.
func ompAskKeys(away bool, at, answer, to int, then ...string) [][]string {
	if away {
		return [][]string{{"shift+tab"}, append(append([]string{"tab", "shift+tab"}, MoveKeys(to-answer)...), then...)}
	}
	if keys := append(MoveKeys(to-at), then...); len(keys) > 0 {
		return [][]string{keys}
	}
	return nil
}

// goOn is the button that leaves the question as it is now: on to the next,
// or it sends a form of one question.
func (f *ompAskForm) goOn(p *PendingPrompt, away bool) {
	p.Submit = &PromptSubmit{Label: "Next", Row: len(p.Options)}
	p.SubmitEmpty = true
	if away {
		p.SubmitKeys = [][]string{{"shift+tab"}}
	}
	p.SubmitKeys = append(p.SubmitKeys, []string{"tab"})
	if f.total == 0 {
		p.Submit.Label = "Submit"
		p.SubmitKeys = append(p.SubmitKeys, []string{"enter"})
	}
}

// field is an open question with a field for the user's words, or a list that
// opens under it.
func (f *ompAskForm) field(p *PendingPrompt, start, end int, away bool) bool {
	first := reOmpAskField.FindStringSubmatch(f.rows[start])
	if first == nil {
		return false
	}
	f.about(p, start)
	var back [][]string
	if away {
		back = [][]string{{"shift+tab"}}
	}
	if m := reOmpAskValue.FindStringSubmatch(first[1]); m != nil {
		if start+1 <= end && reOmpAskPopUp.MatchString(f.rows[start+1]) {
			return f.popUp(p, start+1, end)
		}
		// Enter answers with what it shows, Space opens the list.
		p.Cursor = 0
		p.add(PromptOption{Label: m[1], Selected: true, Keys: append(back[:len(back):len(back)], []string{"enter"})})
		if m[3] != "1" {
			more := ompAskMore()
			more.Keys = append(back[:len(back):len(back)], []string{"space"})
			p.add(more)
		}
		return true
	}

	o := PromptOption{Number: "1", Selected: true, Keys: back, Write: &PromptWrite{Done: [][]string{{"enter"}}}}
	said, hint := "", ""
	for i, r := range f.rows[start : end+1] {
		m := reOmpAskField.FindStringSubmatch(r)
		if m == nil {
			o.Detail = promptJoin(o.Detail, strings.TrimSpace(r))
			continue
		}
		t := strings.TrimSpace(m[1])
		// An empty field shows its hint after the cursor's cell.
		if i == 0 && (strings.HasPrefix(m[1], " ") || strings.HasPrefix(m[1], "▏")) {
			hint = strings.TrimSpace(strings.TrimPrefix(t, "▏"))
		} else if t != "" {
			said = promptJoin(said, t)
		}
	}
	if o.Label = said; said == "" {
		o.Label = "Type something"
		if o.Detail == "" {
			o.Detail = hint
		}
	}
	if said != "" {
		// A space the end of a row took is one more.
		o.Write.Erase = len([]rune(said)) + end - start
	}
	p.Cursor = 0
	p.Options = []PromptOption{o}
	f.goOn(p, away)
	return true
}

// popUp is the list open under a field, from row start on.
func (f *ompAskForm) popUp(p *PendingPrompt, start, end int) bool {
	above := reOmpAskPopUp.FindStringSubmatch(f.rows[start])[1] != ""
	below, at := false, -1
	for _, r := range f.rows[start+1 : end+1] {
		if m := reOmpAskPopEnd.FindStringSubmatch(r); m != nil {
			below = m[1] != ""
			break
		}
		m := reOmpAskPopRow.FindStringSubmatch(r)
		if m == nil {
			return false
		}
		if m[1] == "❯ " {
			at = len(p.Options)
		}
		p.add(PromptOption{Label: m[2], Selected: m[1] == "❯ "})
	}
	if at < 0 {
		return false
	}
	p.Cursor = at
	p.CancelKeys = append(p.CancelKeys, []string{"esc"}) // the list closes first
	n := len(p.Options)
	for i := range p.Options {
		p.Options[i].Keys = [][]string{append(MoveKeys(i-at), "enter")}
	}
	if below {
		p.add(ompAskMore(MoveKeys(n - at)...))
	}
	if above {
		p.add(ompAskMore(MoveKeys(-at - 1)...))
	}
	return true
}

// add puts a choice after the others, with the number it has in the card.
func (p *PendingPrompt) add(o PromptOption) {
	o.Number = strconv.Itoa(len(p.Options) + 1)
	p.Options = append(p.Options, o)
}

// ompAskMore is the choice that brings the ones out of sight on the screen.
func ompAskMore(keys ...string) PromptOption {
	return PromptOption{Label: i18n.T("herdr.ompAsk.more", "Show more choices"), Keys: [][]string{keys}}
}

// review is the end of the form, every question folded: the answers, each a
// way back to its question, and the button that sends them.
func (f *ompAskForm) review(p *PendingPrompt, submit int, away bool) bool {
	var back [][]string
	if away {
		back = [][]string{{"shift+tab"}}
	}
	folds, _ := ompAskFolds(f.rows[:submit])
	for i, q := range folds {
		keys := make([]string, len(folds)-i)
		for k := range keys {
			keys[k] = "shift+tab"
		}
		p.add(PromptOption{Label: q.question, Detail: q.answer, Keys: append(back[:len(back):len(back)], keys)})
	}
	// A form that can be refused has more buttons beside Submit.
	at, buttons := 0, []string{}
	for _, m := range reOmpAskButton.FindAllStringSubmatch(reOmpAskFlag.ReplaceAllString(f.rows[submit], ""), -1) {
		if m[1] == "❯ " {
			at = len(buttons)
		}
		buttons = append(buttons, m[2])
	}
	press := func(i int) [][]string {
		keys := make([]string, 0, len(buttons)+1)
		for k := at; k < i; k++ {
			keys = append(keys, "right")
		}
		for k := at; k > i; k-- {
			keys = append(keys, "left")
		}
		return append(back[:len(back):len(back)], append(keys, "enter"))
	}
	for i, b := range buttons {
		if i > 0 && b != "Cancel" { // that one is the card's ✕
			p.add(PromptOption{Label: b, Keys: press(i)})
		}
	}
	question := i18n.T("herdr.ompAsk.review", "Send these answers?")
	p.Question = &question
	p.Submit = &PromptSubmit{Label: "Submit", Row: len(p.Options)}
	p.SubmitKeys, p.SubmitEmpty = press(0), true
	return true
}

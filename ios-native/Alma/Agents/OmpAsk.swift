import Foundation

/// omp's own `ask` tool shows a form in a box docked above its composer, one
/// question open at a time. Port of desktop-native's prompt_ompask.go, read
/// against the same screens:
///
///     ╭─ Ask · 1 of 3 answered ──────────────────────╮
///     │ ✓ Where should the cart be kept?             │
///     │    ✓ SQLite file   Redis                     │
///     │                                              │
///     │ Which checks should run before each release? │
///     │ ❯ ☑ Unit tests                               │
///     │   ☐ Type check                               │
///     │   ☐ Other: type your own                     │
///     │                                              │
///     │ ○ Name of the release branch                 │
///     │   release/next                               │
///     │                                              │
///     │   Submit                                     │
///     ╰──────────────────────────────────────────────╯
///       ⎋ Working…
///      π > ⬢ Model > …/shop-service ▶─0.0%──
///     ╰─
///
/// Nothing in it is numbered, and the composer under it stays, so the chat
/// showed no question at all (GitHub: #1635).
///
/// Its keys: ↑/↓ move in the open question, Tab and shift+Tab go to the next
/// and the previous one (to its answer, or its first row), Enter picks and
/// goes on (a form of one question is sent by it), Space ticks a box. Esc
/// gives the keys to the composer, where shift+Tab takes them back and a
/// second Esc cancels the form. A form without the keys draws no ❯. Alt+H
/// folds it to one line, which swallows all that is typed until Enter unfolds
/// it:
///
///     Ask hidden: Where should the cart be kept? · ⌥H/⏎ show · ⎋ composer
extension PendingPrompt {
    /// A form of omp's waits on `lines`, open or folded.
    static func ompAskShows(_ lines: [String]) -> Bool {
        OmpAskForm.folded(lines) != nil || OmpAskForm.open(on: lines) != nil
    }

    /// The question of omp's form that is open on `lines`, nil when there is
    /// no form or nothing in it a card can answer (a note being written, a
    /// deck of cards to swipe).
    static func ompAsk(_ lines: [String]) -> PendingPrompt? {
        var p = PendingPrompt(options: [], bare: true, cancel: true)
        if let (title, question) = OmpAskForm.folded(lines) {
            // Who has the keys can't be told: shift+Tab gives them to the form.
            p.cancelKeys = [["shift+tab"], ["esc"], ["esc"]]
            p.header = OmpAskForm(title: title).header
            if question != "…" { p.question = question }
            p.add(.more([["shift+tab"], ["enter"]]))
            return p
        }
        guard let form = OmpAskForm.open(on: lines) else { return nil }
        if form.rows.contains(where: { $0.prefixMatch(of: #/ +Note for .* · /#) != nil }) { return nil }
        let submit = form.submitRow
        let onSubmit = submit.map { form.rows[$0].contains("❯ ") } ?? false
        // Without a cursor the composer has the keys.
        let away = !onSubmit && !form.rows.contains { $0.hasPrefix("❯ ") }
        p.cancelKeys = away ? [["esc"]] : [["esc"], ["esc"]]
        p.header = form.header
        let question = form.question
        let read: Bool
        if let submit, onSubmit || question == nil {
            read = form.review(&p, submit: submit, away: away)
        } else if let question {
            read = form.rows[question.lowerBound].wholeMatch(of: OmpAskForm.option) != nil
                ? form.choices(&p, question, away: away)
                : form.field(&p, question, away: away)
        } else {
            read = false
        }
        return read ? p : nil
    }

    /// Puts a choice after the others, with the number it has in the card.
    fileprivate mutating func add(_ option: Option) {
        var option = option
        option.number = "\(options.count + 1)"
        options.append(option)
    }
}

private extension PendingPrompt.Option {
    init(_ label: String, selected: Bool = false, detail: String? = nil, keys: [[String]]? = nil) {
        self.init(number: "", label: label, selected: selected, detail: detail, keys: keys)
    }

    /// The choice that brings the ones out of sight on the screen.
    static func more(_ keys: [[String]]) -> Self { .init(String(localized: "Show more choices"), keys: keys) }
}

/// The form's box on the screen.
private struct OmpAskForm {
    /// Its own title, "" for omp's "Ask".
    var title: String
    var answered = 0
    /// Its questions, 0 for a form of one.
    var total = 0
    /// Without the frame and the scroll bar.
    var rows: [String] = []
    /// Rows are cut over the first one shown.
    var cut = false

    nonisolated(unsafe) static let option = /(❯ |  )([◉○☑☐])(?: (.*))?/
    nonisolated(unsafe) private static let fieldRow = #/  │(?: (.*))?/#
    nonisolated(unsafe) private static let popUpTop = #/  ╭─(↑?)─*╮/#
    nonisolated(unsafe) private static let popUpEnd = #/  ╰─(↓?)─*╯/#
    nonisolated(unsafe) private static let fold = /([✓○!]) (\S.*)/

    private static func isField(_ r: String) -> Bool { r.wholeMatch(of: fieldRow) != nil }
    private static func isPopUp(_ r: String) -> Bool { r.wholeMatch(of: popUpTop) != nil }
    private static func isPopUpEnd(_ r: String) -> Bool { r.wholeMatch(of: popUpEnd) != nil }
    private static func isOption(_ r: String) -> Bool { r.wholeMatch(of: option) != nil }

    private static func trim(_ s: some StringProtocol) -> String { s.trimmingCharacters(in: .whitespaces) }

    private static func trimEnd(_ s: String) -> String {
        var s = Substring(s)
        while s.last == " " { s.removeLast() }
        return String(s)
    }

    private static func cutting(_ s: String, suffix: String) -> String {
        s.hasSuffix(suffix) ? String(s.dropLast(suffix.count)) : s
    }

    private static func moves(_ n: Int) -> [String] { Array(repeating: n < 0 ? "up" : "down", count: abs(n)) }

    // MARK: Finding it

    /// A form with this title: its own or omp's "Ask", how far it is, and the
    /// time left.
    init(title shown: String) {
        title = shown.replacing(#/\s*\([0-9][0-9hms: ]*\)$/#, with: "")
        if let m = title.wholeMatch(of: /(?:(.*) · )?(\d+) of (\d+) answered/) {
            answered = Int(m.output.2) ?? 0
            total = Int(m.output.3) ?? 0
            title = m.output.1.map(String.init) ?? ""
        }
        if title == "Ask" { title = "" }
    }

    /// The open form on `lines`. The box of an answered one stays in the
    /// conversation, as "─── ? Ask".
    static func open(on lines: [String]) -> Self? {
        var below = 0
        for bottom in lines.indices.dropFirst().reversed() {
            guard below < 16 else { return nil }
            let t = trim(lines[bottom])
            if t.isEmpty { continue }
            let (ascii, ok) = PendingPrompt.isOmpApprovalBottom(t)
            if ok, below > 0, let form = at(bottom, of: lines, ascii: ascii) {
                // The composer is right under it: a form an agent quotes has
                // the end of its code block or the next box there.
                guard let under = lines[(bottom + 1)...].lazy.map(trim).first(where: { !$0.isEmpty }) else { return nil }
                let rule = under.count >= 3 && under.allSatisfy { "─━═".contains($0) }
                return rule || ["╭", "┌", "```"].contains { under.hasPrefix($0) } ? nil : form
            }
            below += 1
        }
        return nil
    }

    private static func at(_ bottom: Int, of lines: [String], ascii: Bool) -> Self? {
        var rows: [String] = []
        for i in lines[..<bottom].indices.reversed() {
            if let row = PendingPrompt.ompApprovalInner(lines[i], ascii: ascii) {
                rows.append(row)
                continue
            }
            guard let title = PendingPrompt.ompApprovalTopTitle(lines[i], ascii: ascii),
                  !title.isEmpty, !title.hasPrefix("─"), !title.hasPrefix("-"), !title.hasPrefix("Allow ") else { return nil }
            var form = Self(title: title)
            form.take(rows.reversed())
            // A single question under its own title: only the form's rows tell
            // it from any other box.
            return form.total == 0 && !form.title.isEmpty && form.submitRow == nil ? nil : form
        }
        return nil
    }

    /// Keeps the rows of the form: not the notice under them, nor the scroll
    /// bar on their right.
    private mutating func take(_ shown: [String]) {
        var shown = shown
        if let notice = shown.indices.suffix(5).last(where: { shown[$0].prefixMatch(of: /\S{1,3} +Sending your(?: message|$)/) != nil }) {
            shown.removeSubrange(notice...)
        }
        let scrolls = shown.contains { $0.hasSuffix("█") } && shown.allSatisfy { $0.hasSuffix("█") || $0.hasSuffix("│") }
        cut = scrolls && !shown[0].hasSuffix("█")
        rows = shown.map { Self.trimEnd(scrolls ? String($0.dropLast()) : $0) }
    }

    /// The row of buttons that ends the form, nil when it is out of sight.
    var submitRow: Int? {
        guard let last = rows.lastIndex(where: { !$0.isEmpty }), rows[last].wholeMatch(of: /(❯ |  )Submit(?: .*)?/) != nil else { return nil }
        return last
    }

    /// The line of a folded form, its title and its question. It stands over
    /// omp's composer, whose row starts with "╰─" ("+-" in plain letters).
    static func folded(_ lines: [String]) -> (title: String, question: String)? {
        var composer = false
        var below = 0
        for line in lines.reversed() where below < 8 {
            let t = trimEnd(line)
            if t.isEmpty { continue }
            if composer, let m = t.wholeMatch(of: /(\S.*) hidden: (.*?)(?: · [^·]*)? · [^·]*(?:composer|…)/) {
                return (String(m.output.1), String(m.output.2).replacing(#/ \(\+\d+ more\)$/#, with: ""))
            }
            composer = composer || t.hasPrefix("╰─") && !t.hasSuffix("╯") || t.hasPrefix("+-") && !t.hasSuffix("+")
            below += 1
        }
        return nil
    }

    // MARK: Reading it

    /// The form's own title and how far it is.
    var header: String? {
        let far = total > 0 ? String(localized: "\(answered) of \(total) answered") : ""
        let words = [title, far].filter { !$0.isEmpty }
        return words.isEmpty ? nil : words.joined(separator: " · ")
    }

    /// The open question's rows: its choices or its field. nil when every
    /// question is folded.
    var question: ClosedRange<Int>? {
        guard let i = rows.lastIndex(where: { Self.isOption($0) || Self.isField($0) || Self.isPopUpEnd($0) }) else { return nil }
        var start = i, end = i
        let more = { rows[$0].hasPrefix("    ") }
        if Self.isOption(rows[i]) {
            while end + 1 < rows.count, more(end + 1) { end += 1 }
            while start > 0, more(start - 1) || Self.isOption(rows[start - 1]) { start -= 1 }
            // The start of a choice that scrolled out.
            while start < i, !Self.isOption(rows[start]) { start += 1 }
            return start...end
        }
        while start > 0, Self.isField(rows[start - 1]) || Self.isPopUp(rows[start - 1]) || Self.isPopUpEnd(rows[start - 1]) { start -= 1 }
        while end + 1 < rows.count, more(end + 1) { end += 1 } // what is wrong with the answer
        return start...end
    }

    /// What stands over the open question on row `start`: its question, and
    /// what the form says before it.
    private func about(_ p: inout PendingPrompt, _ start: Int) {
        // A long paragraph keeps a row between itself and its choices.
        let end = start > 0 && rows[start - 1].isEmpty ? start - 1 : start
        var label = end
        while label > 0, !rows[label - 1].isEmpty { label -= 1 }
        if label < end, rows[label].wholeMatch(of: Self.fold) != nil || rows[end - 1].hasPrefix("    ") {
            label = end // another question's, or the end of a choice cut at the top
        }
        if end == start, label < end {
            // Its own label is drawn with the cursor, the rest of it set in.
            var own = end
            while own > label, rows[own - 1].hasPrefix("  ") { own -= 1 }
            if own > label, rows[own - 1].hasPrefix("❯ ") { own -= 1 }
            if own < end { label = own }
        }
        var question = rows[label..<end].reduce("") {
            PendingPrompt.join($0, Self.trim($1.hasPrefix("❯ ") ? String($1.dropFirst(2)) : $1))
        }
        question = Self.cutting(question, suffix: " *")
        if let m = question.wholeMatch(of: /(.*\S)  ([≥≤] \S+|\S+–\S+)/) {
            question = Self.cutting(String(m.output.1), suffix: " *") + " (" + m.output.2 + ")"
        }
        if !question.isEmpty { p.question = label == 0 && cut ? "… " + question : question }

        var text = Self.folds(rows[..<label]).text
        if cut { text.removeFirst(text.prefix { $0.hasPrefix("  ") }.count) } // what is left of a question or a choice cut at the top
        var detail: [String] = []
        var fresh = true
        for r in text {
            if r.isEmpty {
                fresh = true
            } else if fresh || r.prefixMatch(of: #/(?:•|\d+\.) /#) != nil {
                detail.append(Self.trim(r))
                fresh = false
            } else {
                detail[detail.count - 1] = PendingPrompt.join(detail[detail.count - 1], Self.trim(r))
            }
        }
        if text.contains(where: { $0.contains("│") || $0.contains("┼") || $0.contains("───") }) {
            p.context = .init(title: "", raw: text.joined(separator: "\n").trimmingCharacters(in: .newlines))
        } else if !detail.isEmpty {
            if cut, text.first?.isEmpty == false { detail[0] = "… " + detail[0] }
            p.context = .init(title: "", detail: detail)
        }
    }

    /// The folded questions among `rows`, each with its answer, and the rest.
    private static func folds(_ rows: ArraySlice<String>) -> (folds: [(question: String, answer: String)], text: [String]) {
        var folds: [(question: String, answer: String)] = []
        var text: [String] = []
        var i = rows.startIndex
        while i < rows.endIndex {
            defer { i += 1 }
            guard let m = rows[i].wholeMatch(of: fold) else {
                text.append(rows[i])
                continue
            }
            let mark = m.output.1
            var question = String(m.output.2), answer = ""
            var more: [String] = []
            while i + 1 < rows.endIndex, rows[i + 1].hasPrefix("  ") {
                i += 1
                more.append(rows[i])
            }
            if mark == "!", more.count > 1 { more.removeLast() } // "Required"
            if let last = more.popLast() {
                answer = Self.answer(mark, last)
                question = more.reduce(question) { PendingPrompt.join($0, trim($1)) }
            }
            folds.append((cutting(question, suffix: " *"), answer))
        }
        return (folds, text)
    }

    /// A folded question's answer: the text in its field, or its ticked
    /// choices out of all of them in a row. "" when the row was cut before them.
    private static func answer(_ mark: Substring, _ row: String) -> String {
        guard mark == "✓" else { return String(localized: "Not answered") }
        let t = trim(row)
        guard row.hasPrefix("   ") || t.hasPrefix("✓ ") else { return t }
        return t.split(separator: #/ {3,}/#).compactMap { pill -> String? in
            ["✓ ", "Other: "].first { pill.hasPrefix($0) }.map { String(pill.dropFirst($0.count)) }
        }.joined(separator: ", ")
    }

    // MARK: Answering it

    /// An open question with a list: one answer, or a box at each.
    func choices(_ p: inout PendingPrompt, _ question: ClosedRange<Int>, away: Bool) -> Bool {
        let (start, end) = (question.lowerBound, question.upperBound)
        about(&p, start)
        var boxes = false, own = false
        for r in rows[question] {
            guard let m = r.wholeMatch(of: Self.option) else {
                let t = Self.trim(r), last = p.options.count - 1
                if own && !r.hasPrefix("     ") || t == "Required" {
                    p.options[last].detail = t
                } else {
                    p.options[last].label = PendingPrompt.join(p.options[last].label, t)
                }
                continue
            }
            var option = PendingPrompt.Option(String(m.output.3 ?? ""), selected: m.output.1 == "❯ ")
            option.checked = m.output.2 == "◉" || m.output.2 == "☑"
            if m.output.2 == "☑" || m.output.2 == "☐" { boxes = true }
            own = option.label.hasPrefix("Other:")
            p.add(option)
        }
        let last = p.options.count - 1
        var answer: Int? // the row Tab goes to
        for i in p.options.indices {
            if let m = p.options[i].label.wholeMatch(of: /(.*\S) +✎ (.*)/) {
                p.options[i].label = String(m.output.1)
                p.options[i].detail = String(m.output.2)
            }
            if i == last, p.options[i].label.hasPrefix("Other:") {
                let said = Self.trim(p.options[i].label.dropFirst(6))
                var write = PendingPrompt.Write(erase: 0, done: boxes ? [] : [["enter"]])
                if "type your own".hasPrefix(Self.cutting(said, suffix: "…")) {
                    p.options[i].label = "Type something"
                } else {
                    p.options[i].label = said
                    write.erase = said.unicodeScalars.count + end - start
                    answer = answer ?? i
                }
                p.options[i].write = write
            }
            if p.options[i].checked == true { answer = answer ?? i }
        }
        let at = p.options.firstIndex { $0.selected }
        let before = start == 0 || p.question == nil
        let after = p.options[last].write == nil && end == rows.count - 1
        if away, before || after && answer == nil {
            // Where Tab would land is out of sight.
            p.options = []
            p.add(.more([["shift+tab"]]))
            return true
        }
        guard away || at != nil else { return false }
        p.cursor = at
        for i in p.options.indices {
            let then = p.options[i].write != nil ? [] : [boxes ? "space" : "enter"]
            if away {
                // The form takes the keys back first, on the row it had: a Tab
                // and a shift+Tab go to the question's answer.
                p.options[i].keys = [["shift+tab"], ["tab", "shift+tab"] + Self.moves(i - (answer ?? 0)) + then]
            } else if let at {
                let keys = Self.moves(i - at) + then
                p.options[i].keys = keys.isEmpty ? nil : [keys]
            }
            if !boxes {
                // One answer: the card shows which by the row, not by a box.
                p.options[i].selected = i == at || away && i == answer
                p.options[i].checked = nil
            }
        }
        if let at, after { p.add(.more([Self.moves(last + 1 - at)])) }
        if let at, before {
            let shown = p.options
            p.options = []
            ([.more([Self.moves(-at - 1)])] + shown).forEach { p.add($0) }
            p.cursor = at + 1
        }
        if boxes || total > 0 { goOn(&p, away: away) }
        return true
    }

    /// The button that leaves the question as it is now: on to the next, or
    /// it sends a form of one question.
    private func goOn(_ p: inout PendingPrompt, away: Bool) {
        p.submit = (total == 0 ? "Submit" : "Next", p.options.count)
        p.submitEmpty = true
        p.submitKeys = (away ? [["shift+tab"]] : []) + [["tab"]] + (total == 0 ? [["enter"]] : [])
    }

    /// An open question with a field for the user's words, or a list that
    /// opens under it.
    func field(_ p: inout PendingPrompt, _ question: ClosedRange<Int>, away: Bool) -> Bool {
        let (start, end) = (question.lowerBound, question.upperBound)
        guard let first = rows[start].wholeMatch(of: Self.fieldRow) else { return false }
        about(&p, start)
        let back = away ? [["shift+tab"]] : []
        p.cursor = 0
        if let m = (first.output.1 ?? "").wholeMatch(of: /‹ (.*) ›  (\d+)\/(\d+)/) {
            if start < end, Self.isPopUp(rows[start + 1]) { return popUp(&p, start + 1, end) }
            // Enter answers with what it shows, Space opens the list.
            p.add(.init(String(m.output.1), selected: true, keys: back + [["enter"]]))
            if m.output.3 != "1" { p.add(.more(back + [["space"]])) }
            return true
        }
        var said = "", hint = "", wrong = ""
        for (i, r) in rows[question].enumerated() {
            guard let m = r.wholeMatch(of: Self.fieldRow) else {
                wrong = PendingPrompt.join(wrong, Self.trim(r))
                continue
            }
            let shown = m.output.1 ?? "", t = Self.trim(shown)
            // An empty field shows its hint after the cursor's cell.
            if i == 0, shown.hasPrefix(" ") || shown.hasPrefix("▏") {
                hint = Self.trim(t.hasPrefix("▏") ? String(t.dropFirst()) : t)
            } else if !t.isEmpty {
                said = PendingPrompt.join(said, t)
            }
        }
        var option = PendingPrompt.Option(said.isEmpty ? "Type something" : said, selected: true, keys: away ? back : nil)
        option.detail = [wrong, said.isEmpty ? hint : ""].first { !$0.isEmpty }
        // A space the end of a row took is one more.
        option.write = .init(erase: said.isEmpty ? 0 : said.unicodeScalars.count + end - start, done: [["enter"]])
        p.add(option)
        goOn(&p, away: away)
        return true
    }

    /// The list open under a field, from row `start` on.
    private func popUp(_ p: inout PendingPrompt, _ start: Int, _ end: Int) -> Bool {
        let above = rows[start].contains("↑")
        var below = false
        for r in rows[(start + 1)...end] {
            if Self.isPopUpEnd(r) {
                below = r.contains("↓")
                break
            }
            guard let m = r.wholeMatch(of: #/  │ (❯ |  )(.*?) *(✓)? *│/#) else { return false }
            p.add(.init(String(m.output.2), selected: m.output.1 == "❯ "))
        }
        guard let at = p.options.firstIndex(where: { $0.selected }) else { return false }
        p.cursor = at
        p.cancelKeys = (p.cancelKeys ?? []) + [["esc"]] // the list closes first
        let n = p.options.count
        for i in p.options.indices { p.options[i].keys = [Self.moves(i - at) + ["enter"]] }
        if below { p.add(.more([Self.moves(n - at)])) }
        if above { p.add(.more([Self.moves(-at - 1)])) }
        return true
    }

    /// The end of the form, every question folded: the answers, each a way
    /// back to its question, and the button that sends them.
    func review(_ p: inout PendingPrompt, submit: Int, away: Bool) -> Bool {
        let back = away ? [["shift+tab"]] : []
        let folds = Self.folds(rows[..<submit]).folds
        for (i, q) in folds.enumerated() {
            p.add(.init(q.question, detail: q.answer.isEmpty ? nil : q.answer, keys: back + [Array(repeating: "shift+tab", count: folds.count - i)]))
        }
        // A form that can be refused has more buttons beside Submit.
        let buttons = rows[submit].replacing(#/  \d+ flagged$/#, with: "").matches(of: /(❯ |  )(\S+(?: \S+)*)/)
        let at = buttons.firstIndex { $0.output.1 == "❯ " } ?? 0
        let press = { (i: Int) in back + [Array(repeating: i < at ? "left" : "right", count: abs(i - at)) + ["enter"]] }
        for (i, b) in buttons.enumerated() where i > 0 && b.output.2 != "Cancel" { // that one is the card's ✕
            p.add(.init(String(b.output.2), keys: press(i)))
        }
        p.question = String(localized: "Send these answers?")
        p.submit = ("Submit", p.options.count)
        p.submitKeys = press(0)
        p.submitEmpty = true
        return true
    }
}

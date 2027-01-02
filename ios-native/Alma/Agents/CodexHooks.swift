import Foundation

/// Codex runs no hook before the user trusts it, and asks on its /hooks
/// panel. First the events, with a count in a wide pane and a mark in a
/// narrow one:
///
///       ⚠ 5 hooks need review before they can run.
///
///       Event               Active/Installed
///
///     › PreToolUse          0/2 !
///       PermissionRequest   0/0
///     ↓
///
///       t trust all · enter review · esc close
///
/// Then an event's hooks, with what the one under the cursor runs:
///
///       PreToolUse hooks
///       2 hooks need review before they can run.
///
///     › [!]  1  Unnamed hook · new
///       [!]  2  Unnamed hook · new
///
///       Event     PreToolUse
///       Matcher   Bash
///       Command   python3 .codex/hooks/format-check.py --all
///                 --verbose
///       Trust     New hook - review required
///
///       t trust · esc back
///
/// The rows are a table, no choices to press, so the chat had no button that
/// trusts (GitHub: #1353). Mirrors desktop-native's codexHooks
/// (internal/herdr/prompt_codexhooks.go).
extension PendingPrompt {
    /// The review a /hooks panel waits for, nil when it waits for none:
    /// nothing there is left to trust.
    static func codexHooks(_ lines: [String]) -> PendingPrompt? {
        let words = { (row: String) in row.trimmingCharacters(in: .whitespaces) }
        guard let foot = lines.lastIndex(where: { !words($0).isEmpty }),
              words(lines[foot]).wholeMatch(of: /(?:(?:t trust all · enter review|t trust|space\/enter toggle) · )?esc (?:close|back)/) != nil
        else { return nil }
        var found: (row: Int, count: Int)?
        for i in stride(from: foot - 1, through: max(0, foot - 79), by: -1) {
            if let m = words(lines[i]).prefixMatch(of: /(?:⚠ )?(\d+) hooks? needs? review before\b/) {
                found = (i, Int(m.output.1) ?? 0)
                break
            }
        }
        guard let (ask, count) = found else { return nil }
        var question = words(lines[ask])
        if question.hasPrefix("⚠ ") { question = String(question.dropFirst(2)) }
        var at = ask + 1
        while at < foot, !words(lines[at]).isEmpty {
            question = join(question, words(lines[at]))
            at += 1
        }
        let title = words(lines[max(ask - 1, 0)])
        let rows = lines[at..<foot].map(trimRight)
        var p = PendingPrompt(question: question, options: [])
        p.bare = true
        p.cancel = true
        if title.wholeMatch(of: /[A-Za-z]+ hooks/) != nil {
            p.header = title
            (p.options, p.context) = codexHookReview(rows, count)
        } else {
            p.options = codexHookList(rows, count)
        }
        return p.options.isEmpty ? nil : p
    }

    /// The order the panel lists its events in.
    private static let codexHookEvents = [
        "PreToolUse", "PermissionRequest", "PostToolUse", "PreCompact", "PostCompact", "SessionStart", "SessionEnd",
        "UserPromptSubmit", "SubagentStart", "SubagentStop", "Stop", "Interrupt", "PreModelRequest", "PostModelRequest",
    ]

    private static func choices(_ list: [(label: String, keys: [[String]])]) -> [Option] {
        list.enumerated().map { Option(number: String($0 + 1), label: $1.label, selected: false, keys: $1.keys) }
    }

    private static func moves(_ steps: Int) -> [String] {
        Array(repeating: steps < 0 ? "up" : "down", count: abs(steps))
    }

    /// A choice for every event with hooks to review.
    private static func codexHookList(_ rows: [String], _ count: Int) -> [Option] {
        var events: [(name: String, review: Int, told: Bool)] = []
        var at: Int?
        var above = false, below = false
        for r in rows {
            switch r.trimmingCharacters(in: .whitespaces) {
            case "↑": above = true
            case "↓": below = true
            default: break
            }
            guard let m = r.firstMatch(of: /^([› ]) ([A-Za-z]+) +(?:\d+ +\d+ +(\d+)(?: .*)?|(\d+)\/(\d+)( !)?)$/) else { continue }
            if m.output.1 == "›" { at = events.count }
            if let n = m.output.3 {
                events.append((String(m.output.2), Int(n) ?? 0, true)) // the pane is wide enough for a count
            } else {
                let left = (m.output.5.flatMap { Int($0) } ?? 0) - (m.output.4.flatMap { Int($0) } ?? 0)
                events.append((String(m.output.2), m.output.6 == nil ? 0 : max(left, 1), false))
            }
        }
        guard let cursor = at else { return [] }
        var out: [(label: String, keys: [[String]])] = []
        for (i, e) in events.enumerated() where e.review > 0 {
            out.append((e.told && e.review > 1 ? "\(e.name) (\(e.review))" : e.name, [moves(i - cursor) + ["enter"]]))
        }
        if events.reduce(0, { $0 + $1.review }) < count, above || below {
            // The cursor goes round: up from the first row is the last one.
            let first = above ? codexHookEvents.firstIndex(of: events[cursor].name) : cursor
            out.append((String(localized: "Show more events"), [moves(below && first != nil ? -first! - 1 : events.count - cursor)]))
        }
        out.append((String(localized: "Trust all"), [["t"]]))
        return choices(out)
    }

    /// What can be done with the hook under the cursor, and what it is.
    private static func codexHookReview(_ rows: [String], _ count: Int) -> ([Option], Context?) {
        var context = Context(title: "", untitled: true)
        var review: [Bool] = []
        var at: Int?
        var below = false
        var fields: [(name: String, rows: [String])] = []
        var column = 0
        for r in rows {
            if fields.isEmpty, let m = r.firstMatch(of: /^([› ]) \[(.)\] +\d+ +(\S.*)$/) {
                if m.output.1 == "›" {
                    at = review.count
                    let name = String(m.output.3).replacing(#/ · [a-z ]+$/#, with: "")
                    if name != "Unnamed hook" { context.detail.append(name) }
                }
                review.append(m.output.2 == "!")
            } else if r.trimmingCharacters(in: .whitespaces) == "↓" {
                below = true
            } else if let m = r.firstMatch(of: /^  ([A-Z][A-Za-z ]*?)(  +)(\S.*)$/), column == 0 || 2 + m.output.1.count + m.output.2.count == column {
                column = 2 + m.output.1.count + m.output.2.count
                fields.append((String(m.output.1), [String(m.output.3)]))
            } else if !fields.isEmpty, r.count > column, r.prefix(column).allSatisfy({ $0 == " " }) {
                fields[fields.count - 1].rows.append(String(r.dropFirst(column)))
            }
        }
        guard let cursor = at else { return ([], nil) }
        let width = (rows.map { TerminalCells.width(of: $0) }.max() ?? 0) - column
        for f in fields {
            let text = codexHookValue(f.rows, width: width)
            switch f.name {
            case "Command": context.command = text
            case "Event", "Mode", "Timeout", "Trust": break
            default: context.detail.append("\(f.name): \(text)")
            }
        }
        // The next one to review under the cursor, else over it.
        var next = review.indices.first { $0 > cursor && review[$0] }.map { $0 - cursor }
        let over = review.indices.last { $0 < cursor && review[$0] }.map { $0 - cursor }
        if next == nil, below, review.filter({ $0 }).count < count { next = review.count - cursor }
        guard review[cursor] else {
            guard let to = next ?? over else { return ([], context) }
            return (choices([(String(localized: "Show the next one"), [moves(to)])]), context)
        }
        return (choices([
            (String(localized: "Trust this hook"), [["t"], (next ?? over).map(moves) ?? ["esc"]]),
            (String(localized: "Don't trust"), [next.map(moves) ?? ["esc"]]),
        ]), context)
    }

    /// A field's words put together again: Codex breaks a row at a space, and
    /// also after a "/" and a word's "-". Only a piece with none of them that
    /// is longer than a row is cut, and then fills its row alone.
    private static func codexHookValue(_ rows: [String], width: Int) -> String {
        var out = rows[0]
        for (prev, row) in zip(rows, rows.dropFirst()) {
            let end = prev.suffix(2)
            let cut = prev.hasSuffix("/") || end.count == 2 && end.last == "-" && end.first != " " && end.first != "-"
                || !prev.contains(where: { " /-".contains($0) }) && TerminalCells.width(of: prev) >= width
            out += cut ? row : " " + row
        }
        return out
    }

    // MARK: - Panels that only tell

    /// The rules over and under Codex's input box, the lowest one; nil when
    /// the screen shows none (a panel stands there).
    private static func codexBox(_ rows: [String]) -> Range<Int>? {
        var to: Int?
        for i in rows.indices.reversed() where rows[i].count >= 10 && rows[i].allSatisfy({ $0 == "─" }) {
            if let to, rows[i + 1] == "›" || rows[i + 1].hasPrefix("› ") { return i..<to }
            to = i
        }
        return nil
    }

    /// Whether a panel or a list of Codex's own has its keyboard: one that
    /// Esc closes and that waits on nobody. An approval is none, and neither
    /// is a question asked as Codex starts. desktop-native's CodexPanelOpen.
    static func codexPanelOpen(_ screen: String) -> Bool {
        let rows = blankHcNotes(screen.components(separatedBy: "\n")).map { row in
            String(row.reversed().drop(while: \.isWhitespace).reversed())
        }
        if rows.contains(where: { $0.firstMatch(of: /^ *hooks need review\b/.ignoresCase()) != nil }) { return false }
        // The answer coming in may hold anything.
        let look = rows.contains { $0.firstMatch(of: /\besc to interrupt\b/.ignoresCase()) != nil } ? 3 : 16
        let box = codexBox(rows)
        var seen = 0
        for i in rows.indices.reversed() where !rows[i].allSatisfy({ " │".contains($0) }) {
            seen += 1
            if seen > look { return false }
            if let box, i > box.lowerBound, i < box.upperBound { continue } // what is being typed
            if codexPanelKeys(rows[i]) { return true }
        }
        return false
    }

    private static func codexPanelKeys(_ row: String) -> Bool {
        row.contains(/(?:^ ?|· |│ ?|  )esc (?:close|back|dismiss & close|clear search\/close)(?: ·|  |[ │]*$)/)
            || row.contains(/\benter save · esc cancel[ │]*$/)
            || row.contains(#/  esc · close[ │]*$/#)
            || row.contains(/↑\/↓.*(?: · |  )esc[ │]*$/)
            || row.contains(/^ *press enter to confirm or esc to go back *$/.ignoresCase())
    }

    /// Whether `prompt`, read off Codex's screen, is something to answer. A
    /// panel of Codex's own is, when it numbers its choices (/model,
    /// /permissions) or shows hooks to review; the rows of one that only
    /// tells or sets things (/status, /experimental) were asked about as if
    /// it waited on them. desktop-native's CodexPanelAsks.
    static func codexPanelAsks(_ screen: String, _ prompt: PendingPrompt) -> Bool {
        !prompt.bare && prompt.options.count > 1 || !codexPanelOpen(screen)
            || codexHooks(blankHcNotes(screen.components(separatedBy: "\n"))) != nil
    }
}

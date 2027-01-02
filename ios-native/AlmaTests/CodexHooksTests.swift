@testable import Alma
import XCTest

/// Real Codex panes in desktop-native/internal/herdr/testdata/codex-screens;
/// hooks-review.json there says what each reads as. Desktop's
/// prompt_codexhooks_test.go and Android's CodexHooksTest read the same.
@MainActor
final class CodexHooksTests: XCTestCase {
    private struct Want: Decodable {
        struct Choice: Decodable {
            var label: String
            var keys: [[String]]
        }

        var header: String?
        var question: String
        var detail: [String]
        var command: String?
        var options: [Choice]
    }

    private static let ours: Set = ["Show more events", "Trust all", "Trust this hook", "Don't trust", "Show the next one"]

    private func fixture(_ name: String) throws -> String {
        try String(contentsOf: URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("desktop-native/internal/herdr/testdata/codex-screens/\(name)"), encoding: .utf8)
    }

    func testReadsRealScreens() throws {
        let screens = try JSONDecoder().decode([String: Want].self, from: Data(fixture("hooks-review.json").utf8))
        XCTAssertGreaterThanOrEqual(screens.count, 8)
        for (name, want) in screens {
            let screen = try fixture("\(name).txt")
            let p = try XCTUnwrap(PendingPrompt.parse(screen), name)
            XCTAssertTrue(PendingPrompt.screenAsks(screen, codex: true), name)
            XCTAssertEqual(p.header, want.header, name)
            XCTAssertEqual(p.question, want.question, name)
            XCTAssertEqual(p.context?.detail ?? [], want.detail, name)
            XCTAssertEqual(p.context?.command, want.command, name)
            // Alma's own words come in the simulator's language, an event's
            // name ("Stop") stays Codex's.
            XCTAssertEqual(p.options.map(\.label), want.options.map {
                Self.ours.contains($0.label) ? String(localized: String.LocalizationValue($0.label)) : $0.label
            }, name)
            XCTAssertEqual(p.options.map(\.keys), want.options.map(\.keys), name)
            XCTAssertEqual(p.options.map(\.number), want.options.indices.map { String($0 + 1) }, name)
            XCTAssertTrue(p.bare && p.cancel && p.cursor == nil, name)
        }
    }

    func testNothingToReview() throws {
        for name in ["hooks", "hooks-trusted", "hooks-none"] {
            let screen = try fixture("\(name).txt")
            XCTAssertNil(PendingPrompt.codexHooks(screen.components(separatedBy: "\n")), name)
            XCTAssertFalse(PendingPrompt.screenAsks(screen, codex: true), name)
        }
        // The same words higher up are only talk.
        XCTAssertNil(try PendingPrompt.codexHooks((fixture("hooks-two.txt") + "\n› Write tests\n").components(separatedBy: "\n")))
    }

    func testMoves() throws {
        let two = try fixture("hooks-two.txt")
        let keys = { (screen: String, i: Int) in try XCTUnwrap(PendingPrompt.parse(screen)).options[i].keys }
        let last = two.replacingOccurrences(of: "› [!]  1", with: "  [!]  1").replacingOccurrences(of: "  [!]  2", with: "› [!]  2")
        XCTAssertEqual(try keys(last, 0), [["t"], ["up"]])
        XCTAssertEqual(try keys(last, 1), [["esc"]])
        let hidden = two.replacingOccurrences(of: "2 hooks", with: "9 hooks")
            .replacingOccurrences(of: "  [!]  2  Unnamed hook · new\n", with: "  [x]  2  Unnamed hook\n↓\n")
        XCTAssertEqual(try keys(hidden, 1), [["down", "down"]])
        // Interrupt is the twelfth event: eleven rows up, and round to the end.
        let middle = try fixture("hooks-list-middle.txt").replacingOccurrences(of: "2 hooks need", with: "3 hooks need")
        XCTAssertEqual(try keys(middle, 2), [Array(repeating: "up", count: 12)])
        let long = two.replacingOccurrences(of: "  Command   python3 .codex/hooks/guard.py\n",
                                            with: "  Command   \(String(repeating: "x", count: 49))\n            \(String(repeating: "x", count: 9))\n")
        XCTAssertEqual(PendingPrompt.parse(long)?.context?.command, String(repeating: "x", count: 58))
        let named = two.replacingOccurrences(of: "1  Unnamed hook · new", with: "1  Format on save · modified")
        XCTAssertEqual(PendingPrompt.parse(named)?.context?.detail.first, "Format on save")
    }

    /// A panel of Codex's that only tells is no question, though its rows
    /// read as one by their shape; one with numbered choices is.
    func testPanels() throws {
        for name in ["status", "warnings", "experimental", "hooks"] {
            let screen = try fixture("\(name).txt")
            XCTAssertTrue(PendingPrompt.codexPanelOpen(screen), name)
            XCTAssertFalse(PendingPrompt.screenAsks(screen, codex: true), name)
        }
        for name in ["model", "permissions"] {
            XCTAssertTrue(PendingPrompt.screenAsks(try fixture("\(name).txt"), codex: true), name)
        }
        for name in ["approve-run", "approve-edit"] {
            let screen = try fixture("\(name).txt")
            XCTAssertFalse(PendingPrompt.codexPanelOpen(screen), name)
            XCTAssertTrue(PendingPrompt.screenAsks(screen, codex: true), name)
        }
    }
}

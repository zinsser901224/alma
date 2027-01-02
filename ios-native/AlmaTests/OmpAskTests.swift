@testable import Alma
import XCTest

/// Panes of the real omp with its `ask` form up, in
/// desktop-native/internal/herdr/testdata/omp-ask-screens; ask.json there says
/// what each reads as, null for nothing to answer. Desktop's
/// prompt_ompask_test.go and Android's OmpAskTest read the same.
@MainActor
final class OmpAskTests: XCTestCase {
    private struct Want: Decodable, Equatable {
        struct Choice: Decodable, Equatable {
            var label: String
            var detail: String?
            var keys: [[String]]?
            var selected: Bool?
            var checked: Bool?
            var erase: Int?
            var done: [[String]]?
        }

        var header: String?
        var question: String?
        var detail: [String]?
        var raw: String?
        var cursor: Int
        var options: [Choice]
        var submit: String?
        var submitKeys: [[String]]?
        var cancelKeys: [[String]]

        init?(_ p: PendingPrompt?) {
            guard let p else { return nil }
            header = p.header
            question = p.question
            detail = p.context.flatMap { $0.detail.isEmpty ? nil : $0.detail }
            raw = p.context?.raw
            cursor = p.cursor ?? -1
            options = p.options.map {
                Choice(label: $0.label, detail: $0.detail, keys: $0.keys, selected: $0.selected ? true : nil, checked: $0.checked,
                       erase: $0.write?.erase, done: $0.write.flatMap { $0.done.isEmpty ? nil : $0.done })
            }
            submit = p.submit?.label
            submitKeys = p.submitKeys
            cancelKeys = p.cancelKeys ?? []
        }

        /// Alma's own words in the simulator's language; the agent's stay.
        mutating func localize() {
            if let h = header, let m = h.firstMatch(of: /(\d+) of (\d+) answered$/), let done = Int(m.output.1), let all = Int(m.output.2) {
                header = String(h[..<m.range.lowerBound]) + String(localized: "\(done) of \(all) answered")
            }
            if question == "Send these answers?" { question = String(localized: "Send these answers?") }
            for i in options.indices {
                if options[i].label == "Show more choices" { options[i].label = String(localized: "Show more choices") }
                if options[i].detail == "Not answered" { options[i].detail = String(localized: "Not answered") }
            }
        }
    }

    private func fixture(_ name: String) throws -> String {
        try String(contentsOf: URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("desktop-native/internal/herdr/testdata/omp-ask-screens/\(name)"), encoding: .utf8)
    }

    private func check(_ name: String, _ screen: String, _ want: Want?) {
        let p = PendingPrompt.parse(screen)
        XCTAssertEqual(Want(p), want, name)
        XCTAssertEqual(PendingPrompt.screenDialog(screen), want != nil, name)
        XCTAssertEqual(PendingPrompt.screenAsks(screen), want != nil, name)
        guard let p else { return }
        XCTAssertFalse(PendingPrompt.inputBoxShows(screen), name)
        XCTAssertTrue(p.bare && p.cancel, name)
        XCTAssertEqual(p.submitEmpty, p.submit != nil, name)
        XCTAssertEqual(p.submitLabel != nil, p.submit != nil, name)
        XCTAssertEqual(p.options.map(\.number), p.options.indices.map { String($0 + 1) }, name)
        for i in p.options.indices { XCTAssertEqual(p.isFreeText(i), p.options[i].write != nil, name) }
    }

    func testReadsRealScreens() throws {
        let screens = try JSONDecoder().decode([String: Want?].self, from: Data(fixture("ask.json").utf8))
        XCTAssertGreaterThanOrEqual(screens.count, 26)
        for (name, asked) in screens {
            var want = asked
            want?.localize()
            let screen = try fixture("\(name).txt")
            check(name, screen, want)
            guard name == "radio" || name == "radio-folded" else { continue }
            // omp's plain look: only the frame is its own.
            let plain = zip("╭╮╰╯─│", "++++-|").reduce(screen) { $0.replacingOccurrences(of: String($1.0), with: String($1.1)) }
            check(name + " in plain letters", plain, want)
            let timed = screen.replacingOccurrences(of: "─ Ask ──────", with: "─ Ask (29s) ").replacingOccurrences(of: "Ask hidden:", with: "Ask (29s) hidden:")
            XCTAssertNotEqual(timed, screen)
            check(name + " with a time limit", timed, want)
        }
    }
}

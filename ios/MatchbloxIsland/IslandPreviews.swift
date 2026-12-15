import MatchbloxKit
import SwiftUI
import WidgetKit

/// The previews of each size and face, from the content state of testdata/push/content-state.json.
/// In a preview the fixture's host is followed and Show is Auto: a state with the stoker on
/// shows Usage, one without shows Sessions, and a fresh wait breaks through.
enum IslandPreview {
    static var running: Bool { ProcessInfo.processInfo.environment["XCODE_RUNNING_FOR_PREVIEWS"] == "1" }

    static func model(_ state: IslandState, now: Date) -> IslandModel {
        IslandModel(
            state: state,
            face: face(for: state, show: .auto, followed: state.host, now: now),
            names: IslandNames(sessions: [3: "api", 4: "docs", 5: "migrate", 6: "question"], accounts: [1: "anthropic", 2: "openai", 3: "cursor", 4: "anthropic"]),
            label: "ws-1",
            now: now)
    }

    /// testdata/push/content-state.json without its needs and phone ids, so only the previews
    /// that ask for a need show one.
    static let fixtureJSON = """
    {
      "host": "f10f7812",
      "burn": 2,
      "wait": 1,
      "wait_at": "2026-10-21T15:00:00Z",
      "top": {"n": 3, "state": "waits", "pct": 45, "out": "2026-10-21T16:40:00Z"},
      "accounts": [
        {"n": 1, "windows": [{"name": "5h", "pct": 62, "resets": "2026-10-21T17:00:00Z"}, {"name": "wk", "pct": 31, "resets": "2026-10-26T09:00:00Z"}], "lasts": true},
        {"n": 2, "windows": [{"name": "5h", "pct": 93, "resets": "2026-10-21T17:00:00Z"}, {"name": "wk", "pct": 71, "resets": "2026-10-26T09:00:00Z"}], "lasts": false, "runs_out": "2026-10-21T16:15:00Z"}
      ],
      "stoker": true
    }
    """

    static let fixture: IslandState = try! IslandJSON.decoder.decode(IslandState.self, from: Data(fixtureJSON.utf8))

    /// A Sessions face: the stoker off, so Auto shows it.
    static func sessions(_ dots: String, wait: Int = 0, burn: Int = 0, top: IslandState.Top?) -> IslandState {
        var s = fixture
        s.stoker = false
        s.dots = dots
        s.wait = wait
        s.waitAt = wait > 0 ? s.waitAt : nil
        s.burn = burn
        s.top = top
        return s
    }

    /// Three wait, the first on build-box: its tag, its question and Answer.
    static var threeWait: IslandState {
        var s = sessions("wwwbbid", wait: 3, burn: 2, top: .init(n: 6, state: "waits", pct: 0, host: "build-box", asks: true))
        s.need = 3
        s.needs = [.init(n: 6, kind: "question", host: "build-box"), .init(n: 3, kind: "command"), .init(n: 4, kind: "question")]
        return s
    }

    static var allWorking: IslandState { sessions("bbbb", burn: 4, top: .init(n: 3, state: "burns", pct: 62)) }

    static var quiet: IslandState { sessions("iid", top: .init(n: 3, state: "idle", pct: 0)) }

    /// The week's limit stopped every agent: blue dots, the 5 h bars, and when they come back.
    static var limitHit: IslandState {
        var s = sessions("oooi", top: .init(n: 3, state: "out", pct: 40, out: fixture.top?.out))
        s.back = fixture.top?.out
        for i in s.accounts.indices { s.accounts[i].idle = true }
        s.accounts[0].windows[1].pct = 100
        s.accounts[1].windows[0].pct = 40
        return s
    }

    /// Fourteen sessions: ten dots and `+4` on the compact, all of them elsewhere.
    static var fourteen: IslandState {
        var s = sessions("wwdbbbbbiiiiio", wait: 2, burn: 5, top: .init(n: 3, state: "waits", pct: 0, asks: true))
        s.need = 3
        s.needs = [.init(n: 3, kind: "command"), .init(n: 4, kind: "question", host: "build-box"), .init(n: 5, kind: "done")]
        return s
    }

    static var crowded: IslandState {
        var s = fourteen
        s.dots = "w" + String(repeating: "b", count: 19) + String(repeating: "i", count: 19) + "w"
        s.burn = 19
        s.accounts.append(AccountUse(n: 3, windows: [WindowUse(name: "mo", pct: 31)], lasts: true))
        s.accounts.append(AccountUse(n: 4, windows: [WindowUse(name: "5h", pct: 46)], lasts: true))
        return s
    }

    /// The fixture: the stoker runs and `api` waits; its wait began 5 minutes ago, so the
    /// break-through is over and the face is Usage, with `╿ 1`.
    static var usage: IslandState {
        var s = fixture
        s.waitAt = Date.now.addingTimeInterval(-300)
        return s
    }

    /// Usage while api burns and nothing waits.
    static var usageBurns: IslandState {
        var s = fixture
        s.wait = 0
        s.waitAt = nil
        s.top = .init(n: 3, state: "burns", pct: 62)
        return s
    }

    /// Usage with nothing on: the split's left is `▰`.
    static var usageNothingOn: IslandState {
        var s = usageBurns
        s.top = nil
        s.burn = 0
        return s
    }

    /// A wait that has just begun breaks through the Usage face.
    static var breakThrough: IslandState {
        var s = fixture
        s.waitAt = .now
        return s
    }
}

#Preview("Lock screen", as: .content, using: IslandAttributes(host: "f10f7812")) {
    MatchbloxIslandActivity()
} contentStates: {
    IslandPreview.threeWait
    IslandPreview.allWorking
    IslandPreview.quiet
    IslandPreview.limitHit
    IslandPreview.fourteen
    IslandPreview.crowded
    IslandPreview.usage
    IslandPreview.usageBurns
    IslandPreview.breakThrough
}

#Preview("Compact", as: .dynamicIsland(.compact), using: IslandAttributes(host: "f10f7812")) {
    MatchbloxIslandActivity()
} contentStates: {
    IslandPreview.threeWait
    IslandPreview.allWorking
    IslandPreview.quiet
    IslandPreview.limitHit
    IslandPreview.fourteen
    IslandPreview.crowded
    IslandPreview.usage
    IslandPreview.usageNothingOn
}

#Preview("Expanded", as: .dynamicIsland(.expanded), using: IslandAttributes(host: "f10f7812")) {
    MatchbloxIslandActivity()
} contentStates: {
    IslandPreview.threeWait
    IslandPreview.allWorking
    IslandPreview.quiet
    IslandPreview.limitHit
    IslandPreview.fourteen
    IslandPreview.crowded
    IslandPreview.usage
}

#Preview("Minimal", as: .dynamicIsland(.minimal), using: IslandAttributes(host: "f10f7812")) {
    MatchbloxIslandActivity()
} contentStates: {
    IslandPreview.threeWait
    IslandPreview.allWorking
    IslandPreview.quiet
    IslandPreview.limitHit
    IslandPreview.usage
}

import MatchbloxKit
import SwiftUI

/// Home before the first list: the island's dots, each one flashing at random through the
/// island's states, like heads striking in a box. When the list comes each dot takes its row's state, as the desk names it, so
/// the loading screen becomes the island; then the list fades in over it. No dot ever shows an
/// error: the line under the dots says what Pocket waits for.
struct LoadingDots: View {
    /// What Pocket waits for: "Connecting to desk…".
    let line: String
    /// The rows' dots once the list came; nil while it waits.
    let arrived: [IslandLook.Dot]?

    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    static let size: CGFloat = 12
    static let step = 0.16

    var body: some View {
        VStack(spacing: 22) {
            TimelineView(.animation(paused: reduceMotion || arrived != nil)) { context in
                grid(tick: tick(at: context.date))
            }
            .accessibilityHidden(true)
            // Only the line is an element: the list under the dots stays reachable.
            Text(line)
                .font(.footnote.monospaced())
                .foregroundStyle(Theme.muted)
                .multilineTextAlignment(.center)
                .padding(.horizontal, 24)
                .accessibilityIdentifier("loading")
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(Theme.bg)
    }

    /// "3 need you · 5 working" for the dots the list came with; "No sessions" for none.
    static func counts(_ dots: [IslandLook.Dot]) -> String {
        let waits = dots.filter { $0 == .waits }.count
        let works = dots.filter { $0 == .works }.count
        let parts = [waits > 0 ? "\(waits) need you" : nil, works > 0 ? "\(works) working" : nil].compactMap { $0 }
        if !parts.isEmpty { return parts.joined(separator: " · ") }
        return dots.isEmpty ? "No sessions" : "All quiet"
    }

    /// The flash count since a fixed date; nil once the list came or with Reduce Motion.
    private func tick(at date: Date) -> UInt64? {
        guard arrived == nil, !reduceMotion else { return nil }
        return UInt64(date.timeIntervalSinceReferenceDate / Self.step)
    }

    private func grid(tick: UInt64?) -> some View {
        let gap = Self.size * 0.9
        return VStack(spacing: gap) {
            ForEach(0..<IslandLook.wideDots / IslandLook.dotsPerRow, id: \.self) { row in
                HStack(spacing: gap) {
                    ForEach(0..<IslandLook.dotsPerRow, id: \.self) { column in
                        let i = row * IslandLook.dotsPerRow + column
                        let d = dot(i, tick: tick)
                        DotView(dot: d, size: Self.size)
                            .animation(
                                arrived == nil ? .easeInOut(duration: 0.2) : .easeOut(duration: 0.25).delay(Double(i) * 0.02),
                                value: d)
                    }
                }
            }
        }
    }

    /// While Pocket waits, a state picked at random per dot and flash, about one dot in three lit;
    /// once the list came, the row's state, and unlit past the last row.
    private func dot(_ i: Int, tick: UInt64?) -> IslandLook.Dot {
        if let arrived { return i < arrived.count ? arrived[i] : .done }
        guard let tick else { return .done }
        switch Self.mix(tick &* 0x9E37_79B9_7F4A_7C15 ^ UInt64(i) &* 0xBF58_476D_1CE4_E5B9) % 9 {
        case 0: return .waits
        case 1: return .works
        case 2: return .idle
        default: return .done
        }
    }

    /// splitmix64's finish: a pure scramble, so a dot's flash depends only on the time.
    private static func mix(_ v: UInt64) -> UInt64 {
        var x = v ^ (v >> 31)
        x = x &* 0x94D0_49BB_1331_11EB
        return x ^ (x >> 29)
    }
}

#Preview("waiting") {
    LoadingDots(line: "Connecting to desk…", arrived: nil)
}

#Preview("arrived") {
    LoadingDots(line: "Connecting to desk…", arrived: [.waits, .waits, .works, .idle, .done, .works, .idle])
}

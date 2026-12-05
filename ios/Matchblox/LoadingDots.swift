import MatchbloxKit
import SwiftUI

/// Home before the first list: the island's dots, unlit, with a light running along them in
/// reading order. When the list comes each dot takes its row's state, as the desk names it, so
/// the loading screen becomes the island; then the list fades in over it. No dot ever shows an
/// error: the line under the dots says what Pocket waits for.
struct LoadingDots: View {
    /// What Pocket waits for: "Connecting to desk…".
    let line: String
    /// The rows' dots once the list came; nil while it waits.
    let arrived: [IslandLook.Dot]?

    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    static let size: CGFloat = 12
    static let step = 0.07

    var body: some View {
        VStack(spacing: 22) {
            TimelineView(.animation(paused: reduceMotion || arrived != nil)) { context in
                grid(lit: litDot(at: context.date))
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

    /// The first of the two lit dots of the running light; nil once the list came or with
    /// Reduce Motion.
    private func litDot(at date: Date) -> Int? {
        guard arrived == nil, !reduceMotion else { return nil }
        return Int(date.timeIntervalSinceReferenceDate / Self.step) % IslandLook.wideDots
    }

    private func grid(lit: Int?) -> some View {
        let gap = Self.size * 0.9
        return VStack(spacing: gap) {
            ForEach(0..<IslandLook.wideDots / IslandLook.dotsPerRow, id: \.self) { row in
                HStack(spacing: gap) {
                    ForEach(0..<IslandLook.dotsPerRow, id: \.self) { column in
                        let i = row * IslandLook.dotsPerRow + column
                        DotView(dot: dot(i, lit: lit), size: Self.size)
                            .animation(.easeOut(duration: 0.25).delay(Double(i) * 0.02), value: arrived)
                    }
                }
            }
        }
    }

    /// Unlit while Pocket waits, the light on two dots; once the list came, the row's state,
    /// and unlit past the last row.
    private func dot(_ i: Int, lit: Int?) -> IslandLook.Dot {
        if let arrived { return i < arrived.count ? arrived[i] : .done }
        guard let lit else { return .done }
        return i == lit || i == (lit + 1) % IslandLook.wideDots ? .waits : .done
    }
}

#Preview("waiting") {
    LoadingDots(line: "Connecting to desk…", arrived: nil)
}

#Preview("arrived") {
    LoadingDots(line: "Connecting to desk…", arrived: [.waits, .waits, .works, .idle, .done, .works, .idle])
}

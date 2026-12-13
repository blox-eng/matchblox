import MatchbloxKit
import SwiftUI

/// The stoker's head (DESIGN.md §4, the stoker's head): a dark sphere with one flame inside.
/// The sphere and the flame are two baked pictures; each state moves one thing, from the clock,
/// and nothing moves with Reduce Motion. Drawn on a 300-point square, as the approved canvas.
struct StokerHead: View {
    let face: StokerFace
    /// Grows by one for each word the voice starts; the flame lifts by that word's length.
    var words = 0
    var wordLength = 0
    var reduceMotion = false

    var body: some View {
        GeometryReader { geo in
            let side = min(geo.size.width, geo.size.height)
            let unit = side / 300
            if let motion = StokerFlame.motion(for: face.state, reduceMotion: reduceMotion) {
                TimelineView(.animation(minimumInterval: 1.0 / 30)) { context in
                    head(unit: unit, breath: Self.breath(motion, at: context.date))
                }
            } else {
                head(unit: unit, breath: nil)
            }
        }
        .aspectRatio(1, contentMode: .fit)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("The stoker")
        .accessibilityValue(spokenState)
    }

    /// One breath out and back over the motion's period, eased.
    private static func breath(_ motion: StokerFlame.Motion, at date: Date) -> (StokerFlame.Motion.Part, Double) {
        let phase = date.timeIntervalSinceReferenceDate.truncatingRemainder(dividingBy: motion.period) / motion.period
        let eased = 0.5 - 0.5 * cos(2 * .pi * phase)
        return (motion.part, motion.from + (motion.to - motion.from) * eased)
    }

    private func head(unit: CGFloat, breath: (StokerFlame.Motion.Part, Double)?) -> some View {
        let flameBreath = breath.flatMap { $0.0 == .flame ? $0.1 : nil } ?? 1
        let emberGlow = breath.flatMap { $0.0 == .ember ? $0.1 : nil } ?? (face.state == .rest ? 0.8 : 0)
        let size = StokerFlame.size(face.state)
        let flameAnchor = UnitPoint(x: 0.5, y: 238.0 / 300)
        return ZStack {
            Image("stoker-sphere").resizable()
            Ellipse()
                .fill(RadialGradient(colors: [Art.floor, Art.floor.opacity(0)], center: .center,
                                     startRadius: 0, endRadius: 96 * unit))
                .frame(width: 192 * unit, height: 24 * unit)
                .opacity(Art.floorGlow(face.state))
                .position(x: 150 * unit, y: 282 * unit)
            ZStack {
                Circle()
                    .fill(RadialGradient(stops: Art.ember, center: .center, startRadius: 0, endRadius: 96 * unit))
                    .frame(width: 192 * unit, height: 192 * unit)
                    .position(x: 150 * unit, y: 196 * unit)
                    .opacity(emberGlow)
                ZStack {
                    Circle()
                        .fill(RadialGradient(stops: Art.heart, center: .center, startRadius: 0,
                                             endRadius: Art.glowRadius(face.state) * unit))
                        .frame(width: 2 * Art.glowRadius(face.state) * unit, height: 2 * Art.glowRadius(face.state) * unit)
                        .position(x: 150 * unit, y: 174 * unit)
                        .opacity(Art.glow(face.state))
                    Image("stoker-flame").resizable()
                        .scaleEffect(size, anchor: flameAnchor)
                        .opacity(size > 0 ? 1 : 0)
                }
                .scaleEffect(flameBreath, anchor: flameAnchor)
                .keyframeAnimator(initialValue: 1.0, trigger: words) { content, lift in
                    content.scaleEffect(lift, anchor: flameAnchor)
                } keyframes: { _ in
                    KeyframeTrack {
                        SpringKeyframe(StokerFlame.wordPulse(length: wordLength, reduceMotion: reduceMotion), duration: 0.12)
                        SpringKeyframe(1.0, duration: 0.24)
                    }
                }
                Circle()
                    .fill(RadialGradient(stops: Art.depth, center: UnitPoint(x: 0.44, y: 0.38),
                                         startRadius: 0, endRadius: 151 * unit))
                Image("stoker-sphere").resizable().opacity(0.28)
            }
            .mask(Circle().frame(width: 244 * unit, height: 244 * unit).position(x: 150 * unit, y: 150 * unit))
        }
        .frame(width: 300 * unit, height: 300 * unit)
    }

    private var spokenState: String {
        switch face.state {
        case .rest: face.line.map { "at rest. \($0)" } ?? "at rest"
        case .listen: "listening"
        case .work: "working"
        case .speak: "speaking"
        }
    }
}

/// The approved canvas's colours and strengths for the parts drawn live (design/0022).
private enum Art {
    static let floor = Color(red: 1, green: 0.541, blue: 0.180)

    static let ember: [Gradient.Stop] = [
        .init(color: Color(red: 1, green: 0.478, blue: 0.188).opacity(0.9), location: 0),
        .init(color: Color(red: 0.784, green: 0.188, blue: 0.102).opacity(0.55), location: 0.4),
        .init(color: Color(red: 0.290, green: 0.055, blue: 0.024).opacity(0), location: 1),
    ]

    static let heart: [Gradient.Stop] = [
        .init(color: Color(red: 1, green: 0.706, blue: 0.369).opacity(0.75), location: 0),
        .init(color: Color(red: 0.878, green: 0.314, blue: 0.110).opacity(0.28), location: 0.45),
        .init(color: Color(red: 0.478, green: 0.141, blue: 0.063).opacity(0), location: 1),
    ]

    static let depth: [Gradient.Stop] = [
        .init(color: .black.opacity(0), location: 0.55),
        .init(color: .black.opacity(0.28), location: 0.85),
        .init(color: .black.opacity(0.6), location: 1),
    ]

    static func floorGlow(_ state: StokerFace.State) -> Double {
        switch state {
        case .rest: 0.05
        case .listen: 0.1
        case .work: 0.18
        case .speak: 0.28
        }
    }

    static func glow(_ state: StokerFace.State) -> Double {
        switch state {
        case .rest: 0
        case .listen: 0.5
        case .work: 0.7
        case .speak: 0.9
        }
    }

    static func glowRadius(_ state: StokerFace.State) -> CGFloat {
        switch state {
        case .rest: 60
        case .listen: 70
        case .work: 92
        case .speak: 104
        }
    }
}

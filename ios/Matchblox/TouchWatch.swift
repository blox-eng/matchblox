import SwiftUI
import UIKit

/// Hears every touch on a view and claims none of them. A SwiftUI `DragGesture` on the list
/// took the touch from the swipe buttons, so Kill and Snooze did nothing (#656's first build).
/// This recognizer never leaves `.possible` while a finger is down, and fails when it lifts.
struct TouchWatch: UIGestureRecognizerRepresentable {
    let onTouch: () -> Void

    func makeUIGestureRecognizer(context: Context) -> Watcher {
        let watcher = Watcher()
        watcher.delegate = context.coordinator
        return watcher
    }

    func updateUIGestureRecognizer(_ recognizer: Watcher, context: Context) {
        recognizer.onTouch = onTouch
    }

    func makeCoordinator(converter: CoordinateSpaceConverter) -> Coordinator { Coordinator() }

    final class Coordinator: NSObject, UIGestureRecognizerDelegate {
        func gestureRecognizer(_ gesture: UIGestureRecognizer, shouldRecognizeSimultaneouslyWith other: UIGestureRecognizer) -> Bool {
            true
        }
    }

    final class Watcher: UIGestureRecognizer {
        var onTouch: () -> Void = {}

        override init(target: Any?, action: Selector?) {
            super.init(target: target, action: action)
            cancelsTouchesInView = false
            delaysTouchesBegan = false
            delaysTouchesEnded = false
        }

        convenience init() { self.init(target: nil, action: nil) }

        override func touchesBegan(_ touches: Set<UITouch>, with event: UIEvent) { onTouch() }
        override func touchesMoved(_ touches: Set<UITouch>, with event: UIEvent) { onTouch() }

        override func touchesEnded(_ touches: Set<UITouch>, with event: UIEvent) {
            onTouch()
            if numberOfTouches <= touches.count { state = .failed }
        }

        override func touchesCancelled(_ touches: Set<UITouch>, with event: UIEvent) {
            onTouch()
            state = .failed
        }
    }
}

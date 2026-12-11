import AppKit
import AVFoundation
import MatchbloxKit
import Observation
import Speech

/// The voice key: tap ⌥Space while the window is in front, speak, tap it again. The words are
/// typed into the selected session's prompt and wait there for the person's Enter; Esc while
/// listening drops them. Speech is turned into text on this Mac.
@MainActor
@Observable
final class MacVoice {
    private(set) var draft = VoiceDraft()

    /// The selected row's id, read at the press.
    @ObservationIgnored var target: () -> String? = { nil }

    @ObservationIgnored private var monitor: Any?
    @ObservationIgnored private var listening: Listening?

    private static let space: UInt16 = 49
    private static let escape: UInt16 = 53

    func start() {
        guard monitor == nil else { return }
        monitor = NSEvent.addLocalMonitorForEvents(matching: [.keyDown, .keyUp]) { [weak self] event in
            MainActor.assumeIsolated { self?.handle(event) ?? event }
        }
    }

    func stop() {
        if let monitor { NSEvent.removeMonitor(monitor) }
        monitor = nil
        listening?.cancel()
        listening = nil
        draft.drop()
    }

    /// The words heard, for the window to type into their session; the draft is idle after.
    func take() -> (text: String, target: String)? { draft.send() }

    func targetChanged(to target: String?) {
        listening?.cancel()
        listening = nil
        draft.targetChanged(to: target)
    }

    /// Returns nil for a key the voice takes, so the pane never sees it. Only keys for this
    /// window count.
    private func handle(_ event: NSEvent) -> NSEvent? {
        guard let window, event.window === window else { return event }
        let voiceKey = event.keyCode == Self.space && event.modifierFlags.contains(.option)
        switch (event.type, draft.state) {
        case (.keyDown, .listening) where voiceKey:
            if !event.isARepeat { release() }
            return nil
        case (.keyDown, _) where voiceKey:
            if !event.isARepeat { press() }
            return nil
        case (.keyUp, _) where voiceKey:
            return nil
        case (.keyDown, .listening) where event.keyCode == Self.escape,
             (.keyDown, .refused) where event.keyCode == Self.escape:
            cancel()
            return nil
        default:
            return event
        }
    }

    /// Esc: the microphone stops and nothing is typed.
    func cancel() {
        listening?.cancel()
        listening = nil
        draft.drop()
    }

    func refuse(_ why: String) { draft.refuse(why) }

    /// The window whose keys this voice takes.
    @ObservationIgnored weak var window: NSWindow?

    /// The first tap; the microphone, the model and the transcriber answer later, each for this
    /// hold only. A hold stopped or replaced before they answer never turns the microphone on.
    private func press() {
        listening?.cancel()
        listening = nil
        guard let hold = draft.press(target: target()) else { return }
        Task {
            let allowed = await Self.allowed()
            guard draft.permit(allowed, for: hold) else { return }
            let listening = Listening(
                live: { [weak self] in self?.draft.isLive(hold) ?? false },
                heard: { [weak self] text in self?.draft.heard(text, for: hold) }
            )
            self.listening = listening
            do {
                try await listening.start()
            } catch {
                listening.cancel()
                if self.listening === listening { self.listening = nil }
                draft.failed(Self.why(error), for: hold)
            }
        }
    }

    private func release() {
        guard let hold = draft.release() else { return }
        let listening = self.listening
        self.listening = nil
        Task {
            await listening?.finish()
            draft.finished(hold)
        }
    }

    private static func why(_ error: Error) -> String {
        (error as? VoiceError)?.line ?? error.localizedDescription
    }

    nonisolated private static func allowed() async -> Bool {
        let mic = await AVCaptureDevice.requestAccess(for: .audio)
        let speech = await withCheckedContinuation { done in
            SFSpeechRecognizer.requestAuthorization { done.resume(returning: $0 == .authorized) }
        }
        return mic && speech
    }
}

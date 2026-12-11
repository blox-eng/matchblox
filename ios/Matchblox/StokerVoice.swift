import AVFoundation
import MatchbloxKit
import Observation
import Speech

/// The stoker's voice on Pocket (design/0022): hold the match to listen, let go to ask, and the
/// answer is spoken in the system voice. The microphone runs only between press and release,
/// and speech becomes text on the iPhone with the Mac's on-device transcriber (`Listening`).
@MainActor
@Observable
final class StokerVoice: NSObject {
    private(set) var face = StokerFace()
    private(set) var heard = ""
    private(set) var answer = ""
    /// Grows by one for each word the voice starts, so the flame lifts with it.
    private(set) var words = 0
    private(set) var wordLength = 0
    /// What stops the stoker from listening; nil when it may listen.
    private(set) var blocked: StokerListen?
    /// Why the last hold heard nothing, in the words the screen shows.
    private(set) var problem: String?

    /// The live state of every paired machine, read when an answer is made.
    @ObservationIgnored var states: () -> [PhoneState] = { [] }

    /// A `Listening` while the microphone runs; `Listening` exists from iOS 26.
    @ObservationIgnored private var listening: AnyObject?
    /// Each hold's number: a late result of an older hold changes nothing.
    @ObservationIgnored private var hold = 0
    @ObservationIgnored private let voice = AVSpeechSynthesizer()

    override init() {
        super.init()
        voice.delegate = self
    }

    /// The finger goes down. Over a spoken answer it cuts in.
    func press() {
        voice.stopSpeaking(at: .immediate)
        stopListening()
        problem = nil
        let decision = Self.decision()
        blocked = decision == .listen ? nil : decision
        switch decision {
        case .listen:
            start()
        case .ask:
            // The system asks now; the finger is off the match by then, so the next hold listens.
            Task {
                await Self.askPermissions()
                let next = Self.decision()
                blocked = next == .listen ? nil : next
            }
        case .settings, .refuse:
            break
        }
    }

    /// The finger lifts: the microphone stops at once, then the words go to the stoker.
    func release() {
        guard face.state == .listen else { return }
        let mine = hold
        guard #available(iOS 26.0, *), let listening = listening as? Listening else {
            stopListening()
            finish(heard: "")
            return
        }
        self.listening = nil
        Task {
            await listening.finish()
            guard hold == mine else { return }
            if !listening.recorded, heard.isEmpty {
                problem = listening.downloading
                    ? "The speech model is getting ready. Hold the match again in a moment."
                    : "Hold the match while you talk, then let go."
            }
            finish(heard: heard)
        }
    }

    /// The screen goes away or the touch is cancelled: no microphone, no voice, back to rest.
    func cancel() {
        hold += 1
        stopListening()
        voice.stopSpeaking(at: .immediate)
        face.cancel()
        deactivate()
    }

    func setNeedsYou(_ waits: Bool) {
        feel(face.setNeedsYou(waits))
    }

    private func start() {
        guard #available(iOS 26.0, *) else { return }
        hold += 1
        let mine = hold
        heard = ""
        answer = ""
        feel(face.press())
        do {
            let session = AVAudioSession.sharedInstance()
            try session.setCategory(.playAndRecord, mode: .default, options: [.defaultToSpeaker, .duckOthers])
            try session.setActive(true)
        } catch {
            fail(error)
            return
        }
        let listening = Listening(
            live: { [weak self] in self?.hold == mine && self?.face.state == .listen },
            heard: { [weak self] text in if self?.hold == mine { self?.heard = text } }
        )
        self.listening = listening
        Task {
            do {
                try await listening.start()
            } catch {
                if hold == mine { fail(error) }
            }
        }
    }

    private func finish(heard text: String) {
        let step = face.release(heard: text)
        feel(step.feel)
        guard step.wantsAnswer else {
            deactivate()
            return
        }
        answer = StokerAnswer.answer(to: text, states: states(), now: Date(), locale: .current, timeZone: .current)
        feel(face.answered())
        voice.speak(AVSpeechUtterance(string: answer))
    }

    private func stopListening() {
        if #available(iOS 26.0, *) { (listening as? Listening)?.cancel() }
        listening = nil
    }

    private func fail(_ error: Error) {
        stopListening()
        face.cancel()
        problem = (error as? VoiceError).map { "The microphone didn't start: \($0.line)." }
            ?? "The microphone didn't start. Hold the match to try again."
        deactivate()
    }

    private func deactivate() {
        try? AVAudioSession.sharedInstance().setActive(false, options: .notifyOthersOnDeactivation)
    }

    private func feel(_ feel: StokerFace.Feel) {
        switch feel {
        case .none: break
        case .tick: Haptics.strike()
        case .pulse: Haptics.soft()
        case .twoTaps: Haptics.twoTaps()
        }
    }

    private static func decision() -> StokerListen {
        var onDevice = false
        if #available(iOS 26.0, *) { onDevice = true }
        return StokerListen.decide(mic: mic(), speech: speech(), onDevice: onDevice)
    }

    private static func mic() -> StokerListen.Permission {
        switch AVAudioApplication.shared.recordPermission {
        case .granted: .granted
        case .denied: .denied
        default: .undetermined
        }
    }

    private static func speech() -> StokerListen.Permission {
        switch SFSpeechRecognizer.authorizationStatus() {
        case .authorized: .granted
        case .denied, .restricted: .denied
        default: .undetermined
        }
    }

    nonisolated private static func askPermissions() async {
        _ = await AVAudioApplication.requestRecordPermission()
        await withCheckedContinuation { (done: CheckedContinuation<Void, Never>) in
            SFSpeechRecognizer.requestAuthorization { _ in done.resume() }
        }
    }
}

extension StokerVoice: AVSpeechSynthesizerDelegate {
    nonisolated func speechSynthesizer(_ synthesizer: AVSpeechSynthesizer, willSpeakRangeOfSpeechString characterRange: NSRange,
                                       utterance: AVSpeechUtterance) {
        let length = characterRange.length
        Task { @MainActor in
            words += 1
            wordLength = length
        }
    }

    nonisolated func speechSynthesizer(_ synthesizer: AVSpeechSynthesizer, didFinish utterance: AVSpeechUtterance) {
        Task { @MainActor in
            let felt = face.spoke()
            feel(felt)
            // A hold that began in the meantime owns the audio session now.
            if felt == .pulse { deactivate() }
        }
    }
}

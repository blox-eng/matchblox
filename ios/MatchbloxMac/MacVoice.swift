import AppKit
import AVFoundation
import MatchbloxKit
import Observation
import Speech

/// The voice key: hold ⌥Space while the window is in front, speak, let go. The words wait in
/// the input bar; Return gives them to the session that was selected, Esc drops them. Speech is
/// turned into text on this Mac.
@MainActor
@Observable
final class MacVoice {
    private(set) var draft = VoiceDraft()

    /// The selected row's id, read at the press.
    @ObservationIgnored var target: () -> String? = { nil }
    /// Gets the words and the row they were spoken for.
    @ObservationIgnored var onSend: (String, String) -> Void = { _, _ in }

    @ObservationIgnored private var monitor: Any?
    @ObservationIgnored private var listening: Listening?

    private static let space: UInt16 = 49
    private static let returnKey: UInt16 = 36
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

    /// The words that wait, for the input bar to hold until Return; the draft is idle after.
    func take() -> (text: String, target: String)? { draft.send() }

    func targetChanged(to target: String?) {
        listening?.cancel()
        listening = nil
        draft.targetChanged(to: target)
    }

    /// Returns nil for a key the voice line takes, so the pane never sees it. Only keys for this
    /// window count.
    private func handle(_ event: NSEvent) -> NSEvent? {
        guard let window, event.window === window else { return event }
        let voiceKey = event.keyCode == Self.space && event.modifierFlags.contains(.option)
        switch (event.type, draft.state) {
        case (.keyDown, _) where voiceKey:
            if !event.isARepeat { press() }
            return nil
        case (.keyUp, .listening) where event.keyCode == Self.space:
            release()
            return nil
        case (.keyDown, .preview) where event.keyCode == Self.returnKey:
            if let sent = draft.send() { onSend(sent.text, sent.target) }
            return nil
        case (.keyDown, .preview) where event.keyCode == Self.escape,
             (.keyDown, .refused) where event.keyCode == Self.escape:
            draft.drop()
            return nil
        default:
            return event
        }
    }

    /// The window whose keys this voice takes.
    @ObservationIgnored weak var window: NSWindow?

    /// The key is down now; the microphone, the model and the transcriber answer later, each for
    /// this hold only. A hold let go or replaced before they answer never turns the microphone on.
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

/// One hold of the key: the microphone into an on-device transcriber.
@MainActor
private final class Listening {
    private let live: () -> Bool
    private let heard: (String) -> Void
    private let engine = AVAudioEngine()
    private var cancelled = false
    private var analyzer: SpeechAnalyzer?
    private var input: AsyncStream<AnalyzerInput>.Continuation?
    private var results: Task<Void, Never>?
    private var done = ""

    init(live: @escaping () -> Bool, heard: @escaping (String) -> Void) {
        self.live = live
        self.heard = heard
    }

    /// The hold may still record: not cancelled here, and still the draft's live hold.
    private var mayRecord: Bool { !cancelled && live() }

    func start() async throws {
        // The Mac's own language when the transcriber has it, else English: a region such as
        // en_BG has no model of its own.
        var found = await SpeechTranscriber.supportedLocale(equivalentTo: Locale.current)
        if found == nil { found = await SpeechTranscriber.supportedLocale(equivalentTo: Locale(identifier: "en-US")) }
        guard let locale = found else { throw VoiceError.noLanguage(Locale.current.identifier) }
        let transcriber = SpeechTranscriber(locale: locale, transcriptionOptions: [], reportingOptions: [.volatileResults], attributeOptions: [])
        if let request = try await AssetInventory.assetInstallationRequest(supporting: [transcriber]) {
            try await request.downloadAndInstall()
        }
        let analyzer = SpeechAnalyzer(modules: [transcriber])
        self.analyzer = analyzer
        guard let format = await SpeechAnalyzer.bestAvailableAudioFormat(compatibleWith: [transcriber]) else {
            throw VoiceError.noFormat
        }
        let (stream, input) = AsyncStream<AnalyzerInput>.makeStream()
        self.input = input
        results = Task { [weak self] in
            do {
                for try await result in transcriber.results {
                    self?.take(String(result.text.characters), final: result.isFinal)
                }
            } catch {}
        }
        try await analyzer.start(inputSequence: stream)

        let node = engine.inputNode
        let from = node.outputFormat(forBus: 0)
        guard from.sampleRate > 0, let converter = AVAudioConverter(from: from, to: format) else {
            throw VoiceError.noMicrophone
        }
        // The model download or the analyzer may have taken a while: a hold let go or replaced
        // since then turns nothing on.
        guard mayRecord else {
            input.finish()
            await analyzer.cancelAndFinishNow()
            return
        }
        node.installTap(onBus: 0, bufferSize: 4096, format: from, block: Self.tap(converter: converter, to: format, input: input))
        engine.prepare()
        try engine.start()
        if !mayRecord { cancel() }
    }

    /// The tap runs on the audio thread, so it is made outside the main actor.
    nonisolated private static func tap(
        converter: AVAudioConverter, to format: AVAudioFormat, input: AsyncStream<AnalyzerInput>.Continuation
    ) -> AVAudioNodeTapBlock {
        { buffer, _ in
            let ratio = format.sampleRate / buffer.format.sampleRate
            let capacity = AVAudioFrameCount(Double(buffer.frameLength) * ratio) + 1
            guard let out = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: capacity) else { return }
            var given = false
            _ = converter.convert(to: out, error: nil) { _, status in
                if given { status.pointee = .noDataNow; return nil }
                given = true
                status.pointee = .haveData
                return buffer
            }
            input.yield(AnalyzerInput(buffer: out))
        }
    }

    func finish() async {
        cancelled = true
        engine.inputNode.removeTap(onBus: 0)
        engine.stop()
        input?.finish()
        try? await analyzer?.finalizeAndFinishThroughEndOfInput()
        await results?.value
    }

    func cancel() {
        cancelled = true
        engine.inputNode.removeTap(onBus: 0)
        engine.stop()
        input?.finish()
        results?.cancel()
        Task { [analyzer] in await analyzer?.cancelAndFinishNow() }
    }

    private func take(_ text: String, final: Bool) {
        if final {
            done += (done.isEmpty ? "" : " ") + text
            heard(done)
        } else {
            heard(done.isEmpty ? text : done + " " + text)
        }
    }
}

/// Why voice did not start, in the words the voice line shows.
enum VoiceError: Error {
    case noLanguage(String)
    case noFormat
    case noMicrophone

    var line: String {
        switch self {
        case .noLanguage(let id): "this Mac has no speech model for \(id)"
        case .noFormat: "the speech model takes no audio this Mac gives"
        case .noMicrophone: "no microphone answers"
        }
    }
}

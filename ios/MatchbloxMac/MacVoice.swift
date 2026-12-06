import AppKit
import AVFoundation
import MatchbloxKit
import Observation
import Speech

/// The voice key: hold ⌥Space while the window is in front, speak, let go. The words wait in
/// the voice line; Return gives them to the session that was selected, Esc drops them. Speech is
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

    func targetChanged(to target: String?) {
        listening?.cancel()
        listening = nil
        draft.targetChanged(to: target)
    }

    /// Returns nil for a key the voice line takes, so the pane never sees it.
    private func handle(_ event: NSEvent) -> NSEvent? {
        let voiceKey = event.keyCode == Self.space && event.modifierFlags.contains(.option)
        switch (event.type, draft.state) {
        case (.keyDown, _) where voiceKey:
            if !event.isARepeat { Task { await press() } }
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

    private func press() async {
        let allowed = await Self.allowed()
        draft.press(target: target(), allowed: allowed)
        guard case .listening = draft.state else { return }
        let listening = Listening { [weak self] text in self?.draft.heard(text) }
        self.listening = listening
        do {
            try await listening.start()
        } catch {
            self.listening = nil
            draft.drop()
        }
    }

    private func release() {
        let listening = self.listening
        self.listening = nil
        Task {
            await listening?.finish()
            draft.release()
        }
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
    private let heard: (String) -> Void
    private let engine = AVAudioEngine()
    private var analyzer: SpeechAnalyzer?
    private var input: AsyncStream<AnalyzerInput>.Continuation?
    private var results: Task<Void, Never>?
    private var done = ""

    init(heard: @escaping (String) -> Void) { self.heard = heard }

    func start() async throws {
        let transcriber = SpeechTranscriber(locale: Locale.current, transcriptionOptions: [], reportingOptions: [.volatileResults], attributeOptions: [])
        if let request = try await AssetInventory.assetInstallationRequest(supporting: [transcriber]) {
            try await request.downloadAndInstall()
        }
        let analyzer = SpeechAnalyzer(modules: [transcriber])
        self.analyzer = analyzer
        guard let format = await SpeechAnalyzer.bestAvailableAudioFormat(compatibleWith: [transcriber]) else { return }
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
        guard let converter = AVAudioConverter(from: from, to: format) else { return }
        node.installTap(onBus: 0, bufferSize: 4096, format: from, block: Self.tap(converter: converter, to: format, input: input))
        engine.prepare()
        try engine.start()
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
        engine.inputNode.removeTap(onBus: 0)
        engine.stop()
        input?.finish()
        try? await analyzer?.finalizeAndFinishThroughEndOfInput()
        await results?.value
    }

    func cancel() {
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

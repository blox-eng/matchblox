import AVFoundation
import Speech

/// One hold: the microphone into an on-device transcriber. The Mac's voice key and Pocket's
/// Stoker screen share it, so speech becomes text on the device in one way only.
@available(iOS 26.0, macOS 26.0, *)
@MainActor
final class Listening {
    private let live: () -> Bool
    private let heard: (String) -> Void
    private let engine = AVAudioEngine()
    private var cancelled = false
    private var analyzer: SpeechAnalyzer?
    private var input: AsyncStream<AnalyzerInput>.Continuation?
    private var results: Task<Void, Never>?
    private var done = ""
    /// The microphone ran in this hold: false while the model still got ready.
    private(set) var recorded = false
    /// True once this hold had to fetch the speech model first.
    private(set) var downloading = false

    init(live: @escaping () -> Bool, heard: @escaping (String) -> Void) {
        self.live = live
        self.heard = heard
    }

    /// The hold may still record: not cancelled here, and still the draft's live hold.
    private var mayRecord: Bool { !cancelled && live() }

    func start() async throws {
        // The device's own language when the transcriber has it, else English: a region such as
        // en_BG has no model of its own.
        var found = await SpeechTranscriber.supportedLocale(equivalentTo: Locale.current)
        if found == nil { found = await SpeechTranscriber.supportedLocale(equivalentTo: Locale(identifier: "en-US")) }
        guard let locale = found else { throw VoiceError.noLanguage(Locale.current.identifier) }
        let transcriber = SpeechTranscriber(locale: locale, transcriptionOptions: [], reportingOptions: [.volatileResults], attributeOptions: [])
        if let request = try await AssetInventory.assetInstallationRequest(supporting: [transcriber]) {
            downloading = true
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
        recorded = true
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

    #if os(macOS)
    private static let device = "Mac"
    #else
    private static let device = "iPhone"
    #endif

    var line: String {
        switch self {
        case .noLanguage(let id): "this \(Self.device) has no speech model for \(id)"
        case .noFormat: "the speech model takes no audio this \(Self.device) gives"
        case .noMicrophone: "no microphone answers"
        }
    }
}

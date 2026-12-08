import MatchbloxKit
import SwiftUI

/// The Mac pairs by the link `matchblox pair` prints: paste it, and the Mac pairs as Pocket does.
struct MacPairView: View {
    let store: HostStore
    let onPaired: (Host) -> Void

    @State private var text = ""
    @State private var payload: PairPayload?
    @State private var line: String?
    @State private var pairing = false

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Image("mark")
                .resizable()
                .frame(width: 44, height: 44)
                .accessibilityHidden(true)
            Text("Pair with a machine")
                .font(.system(size: 20, weight: .semibold))
                .foregroundStyle(Tokens.fg)
            Text("On the machine, run `matchblox pair` and paste its link here.")
                .foregroundStyle(Tokens.muted)
            TextField("matchblox://pair?…", text: $text)
                .textFieldStyle(.roundedBorder)
                .font(MacType.mono)
                .onSubmit { Task { await pair() } }
                .onChange(of: text) { read() }
            if let payload, let hint = PairHint.remoteLogin(linkHost: payload.host, localNames: Self.localNames) {
                Text(hint).foregroundStyle(Tokens.muted)
            }
            if let line {
                Text(line).foregroundStyle(Theme.neg)
            }
            HStack {
                Spacer()
                Button(pairing ? "Pairing…" : "Pair") { Task { await pair() } }
                    .keyboardShortcut(.defaultAction)
                    .disabled(payload == nil || pairing)
            }
        }
        .font(MacType.body)
        .padding(28)
        .frame(maxWidth: 560)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(Tokens.bg)
    }

    /// This Mac's own names, for the Remote Login line.
    private static var localNames: [String] {
        Foundation.Host.current().names + [ProcessInfo.processInfo.hostName]
    }

    private func read() {
        line = nil
        guard let url = Pairing.firstLink(in: text) else {
            payload = nil
            return
        }
        do {
            payload = try PairPayload(url: url)
        } catch {
            payload = nil
            line = Pairing.message(for: error)
        }
    }

    private func pair() async {
        guard let payload, !pairing else { return }
        pairing = true
        defer { pairing = false }
        let name = Pairing.cleanName(ProcessInfo.processInfo.hostName)
        switch await PairFlow.run(PairDraft(payload: payload, phoneName: name.isEmpty ? "Mac" : name), store: store) {
        case .paired(let host):
            onPaired(host)
        case .failed(let message, _):
            line = message
        }
    }
}

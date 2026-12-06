import MatchbloxKit
import SwiftUI

/// The pairing step until a machine is paired, then the window.
struct MacRoot: View {
    let store: HostStore
    @State private var hosts: [Host] = []
    let model: NeedsYouModel

    var body: some View {
        Group {
            if hosts.isEmpty {
                MacPairView(store: store) { _ in hosts = store.real() }
            } else {
                MacWindow(model: model)
            }
        }
        .frame(minWidth: 720, minHeight: 440)
        .background(Tokens.bg)
        .preferredColorScheme(.dark)
        .onAppear { hosts = store.real() }
        .onChange(of: hosts, initial: true) { model.connect(hosts: hosts) }
    }
}

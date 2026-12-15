import MatchbloxKit
import SwiftUI

/// The pairing step until a machine is paired, then the window.
struct MacRoot: View {
    let store: HostStore
    @State private var hosts: [Host] = []
    let model: NeedsYouModel
    @State private var showsChat = false
    @State private var chat = ChatDemo()

    var body: some View {
        Group {
            if hosts.isEmpty {
                MacPairView(store: store) { _ in hosts = store.real() }
                    .safeAreaInset(edge: .bottom) {
                        Button("Try chat demo", action: openChat)
                            .padding(.bottom, 24)
                    }
            } else {
                MacWindow(model: model, onDemo: openChat)
            }
        }
        .frame(minWidth: 720, minHeight: 440)
        .background(Tokens.bg)
        .preferredColorScheme(.dark)
        .sheet(isPresented: $showsChat) {
            VStack(spacing: 0) {
                HStack {
                    Text("api-fix").font(.headline)
                    Spacer()
                    Button("Done") { showsChat = false }
                        .keyboardShortcut(.cancelAction)
                }
                .padding(16)
                ChatDemoView(chat: $chat)
            }
            .foregroundStyle(Theme.fg)
            .background(Theme.bg)
            .frame(width: 620, height: 470)
        }
        .onAppear { hosts = store.real() }
        .onChange(of: hosts, initial: true) { model.connect(hosts: hosts) }
    }

    private func openChat() {
        chat = ChatDemo()
        showsChat = true
    }
}

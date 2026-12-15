import MatchbloxKit
import SwiftUI

struct ChatDemoSheet: View {
    @Environment(\.dismiss) private var dismiss
    @State private var chat = ChatDemo()

    var body: some View {
        VStack(spacing: 0) {
            HStack {
                Text("api-fix").font(.headline)
                Spacer()
                Button("Done") { dismiss() }
                    .keyboardShortcut(.cancelAction)
            }
            .padding(16)
            ChatDemoView(chat: $chat)
        }
        .foregroundStyle(Theme.fg)
        .background(Theme.bg)
        #if os(macOS)
        .frame(width: 620, height: 470)
        #endif
    }
}

struct ChatDemoView: View {
    @Binding var chat: ChatDemo
    @State private var draft = ChatDemo.followUp

    var body: some View {
        VStack(spacing: 0) {
            header
            Divider().overlay(Theme.hair)
            ScrollViewReader { reader in
                ScrollView {
                    VStack(alignment: .leading, spacing: 22) {
                        ForEach(chat.entries.indices, id: \.self) { index in
                            row(chat.entries[index])
                                .id(index)
                        }
                    }
                    .frame(maxWidth: 620, alignment: .leading)
                    .padding(.horizontal, 22)
                    .padding(.vertical, 24)
                    .frame(maxWidth: .infinity)
                }
                .defaultScrollAnchor(.bottom, for: .sizeChanges)
                .onChange(of: chat.entries.count) { _, count in
                    reader.scrollTo(count - 1, anchor: .bottom)
                }
            }
            composer
        }
        .background(Theme.bg)
        .foregroundStyle(Theme.fg)
    }

    private var header: some View {
        HStack {
            Text("Chat demo · Scripted replies")
                .font(.footnote)
                .foregroundStyle(Theme.muted)
            Spacer(minLength: 8)
            Menu {
                ForEach(ChatDemo.Harness.allCases.filter { $0 != chat.harness }, id: \.self) { next in
                    Button("Switch to \(next.name)") { chat.switchTo(next) }
                }
            } label: {
                HStack(spacing: 6) {
                    mark(chat.harness)
                    Text(chat.harness.name)
                    Image(systemName: "chevron.down")
                        .imageScale(.small)
                }
                .font(.subheadline.weight(.medium))
                .padding(.vertical, 6)
            }
            .accessibilityLabel("Harness, \(chat.harness.name)")
            .accessibilityIdentifier("chat-harness")
        }
        .padding(.horizontal, 16)
        .frame(minHeight: 44)
    }

    @ViewBuilder
    private func row(_ entry: ChatDemo.Entry) -> some View {
        switch entry {
        case let .message(harness, text):
            VStack(alignment: .leading, spacing: 6) {
                HStack(spacing: 6) {
                    if let harness { mark(harness) }
                    Text(harness?.name ?? "You")
                        .font(.footnote.weight(.semibold))
                }
                .foregroundStyle(Theme.muted)
                Text(text)
                    .font(.body)
                    .lineSpacing(3)
                    .textSelection(.enabled)
            }
            .padding(harness == nil ? 12 : 0)
            .background(harness == nil ? Theme.wash : Color.clear, in: RoundedRectangle(cornerRadius: 12))
            .frame(maxWidth: .infinity, alignment: harness == nil ? .trailing : .leading)
        case let .switched(from, to):
            HStack(spacing: 10) {
                Rectangle().fill(Theme.hair).frame(height: 1)
                HStack(spacing: 6) {
                    Text(from.name)
                    Image(systemName: "arrow.right")
                        .accessibilityHidden(true)
                    Text(to.name)
                }
                .font(.footnote)
                .foregroundStyle(Theme.muted)
                .accessibilityElement(children: .ignore)
                .accessibilityLabel("Switched from \(from.name) to \(to.name)")
                .accessibilityIdentifier("chat-switch")
                Rectangle().fill(Theme.hair).frame(height: 1)
            }
        }
    }

    private var composer: some View {
        HStack(alignment: .bottom, spacing: 8) {
            TextField("Message", text: $draft, axis: .vertical)
                .textFieldStyle(.plain)
                .lineLimit(1...4)
                .padding(.vertical, 11)
                .accessibilityIdentifier("chat-draft")
            Button {
                if chat.send(draft) { draft = "" }
            } label: {
                Image(systemName: "arrow.up")
                    .font(.body.weight(.semibold))
                    .frame(width: 44, height: 44)
                    .background(Theme.wash, in: Circle())
            }
            .buttonStyle(.plain)
            .foregroundStyle(Theme.accent)
            .disabled(draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            .accessibilityLabel("Send message")
            .accessibilityIdentifier("chat-send")
        }
        .padding(.leading, 14)
        .padding(4)
        .background(Theme.bg, in: RoundedRectangle(cornerRadius: 22))
        .overlay {
            RoundedRectangle(cornerRadius: 22)
                .strokeBorder(Theme.hair)
                .allowsHitTesting(false)
        }
        .frame(maxWidth: 620)
        .padding(.horizontal, 16)
        .padding(.vertical, 10)
        .frame(maxWidth: .infinity)
    }

    @ViewBuilder
    private func mark(_ harness: ChatDemo.Harness) -> some View {
        if let asset = AgentMark.asset(harness.rawValue) {
            Image(asset)
                .renderingMode(.template)
                .resizable()
                .scaledToFit()
                .frame(width: 14, height: 14)
                .accessibilityHidden(true)
        }
    }
}

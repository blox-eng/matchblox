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
    @FocusState private var composing: Bool
    @State private var choosingHarness = false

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
            Button {
                composing = false
                choosingHarness = true
            } label: {
                HStack(spacing: 6) {
                    ChatAgentMark(agent: chat.harness.rawValue)
                    Text(chat.harness.name)
                    Image(systemName: "chevron.down")
                        .imageScale(.small)
                }
                .font(.subheadline.weight(.medium))
                .frame(minHeight: 44)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Hand off, current agent \(chat.harness.name)")
            .accessibilityIdentifier("chat-harness")
            .popover(isPresented: $choosingHarness) {
                ChatHandoffPicker(current: chat.harness, targets: chat.handoffTargets) { next in
                    chat.handoff(to: next)
                }
                #if os(iOS)
                .presentationDetents([.medium, .large])
                #endif
            }
        }
        .padding(.horizontal, 16)
        .frame(minHeight: 44)
    }

    @ViewBuilder
    private func row(_ entry: ChatDemo.Entry) -> some View {
        switch entry {
        case let .message(harness, text):
            ChatMessageView(
                author: harness?.name ?? "You",
                agent: harness?.rawValue,
                isUser: harness == nil,
                text: text
            )
        case let .switched(from, to):
            HStack(spacing: 10) {
                Rectangle().fill(Theme.hair).frame(height: 1)
                HStack(spacing: 6) {
                    ChatAgentMark(agent: from.rawValue)
                    Text(from.name)
                    Image(systemName: "arrow.right")
                        .accessibilityHidden(true)
                    ChatAgentMark(agent: to.rawValue)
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
            TextField("Message", text: $chat.draft, axis: .vertical)
                .textFieldStyle(.plain)
                .lineLimit(1...4)
                .focused($composing)
                .padding(.vertical, 11)
                .accessibilityIdentifier("chat-draft")
            Button {
                chat.send()
            } label: {
                Image(systemName: "arrow.up")
                    .font(.body.weight(.semibold))
                    .frame(width: 44, height: 44)
                    .background(Theme.wash, in: Circle())
            }
            .buttonStyle(.plain)
            .foregroundStyle(Theme.accent)
            .disabled(chat.draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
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
}

private struct ChatHandoffPicker: View {
    @Environment(\.dismiss) private var dismiss
    let current: ChatDemo.Harness
    let targets: [ChatDemo.Harness]
    let onHandoff: (ChatDemo.Harness) -> Void
    @State private var destination: ChatDemo.Harness?

    var body: some View {
        VStack(alignment: .leading, spacing: 16) {
            VStack(alignment: .leading, spacing: 6) {
                Text("Hand off session")
                    .font(.headline)
                Text("\(current.name) hands the work to your chosen agent. This conversation stays open.")
                    .font(.subheadline)
                    .foregroundStyle(Theme.muted)
            }

            ScrollView {
                VStack(spacing: 4) {
                    ForEach(targets, id: \.self) { harness in
                        candidate(harness)
                    }
                }
            }
            .scrollBounceBehavior(.basedOnSize)
            .frame(maxHeight: 192)

            HStack {
                Button("Cancel") { dismiss() }
                    .keyboardShortcut(.cancelAction)
                Spacer()
                Button("Hand off") {
                    guard let destination else { return }
                    onHandoff(destination)
                    dismiss()
                }
                .buttonStyle(.borderedProminent)
                .tint(Theme.accent)
                .foregroundStyle(Theme.bg)
                .disabled(destination == nil)
                .accessibilityIdentifier("chat-confirm-handoff")
            }
            .frame(minHeight: 44)
        }
        .padding(20)
        .foregroundStyle(Theme.fg)
        .background(Theme.bg)
        #if os(macOS)
        .frame(width: 350)
        #endif
    }

    private func candidate(_ harness: ChatDemo.Harness) -> some View {
        Button {
            destination = harness
        } label: {
            HStack(spacing: 10) {
                ChatAgentMark(agent: harness.rawValue)
                Text(harness.name)
                Spacer()
                if destination == harness {
                    Image(systemName: "checkmark")
                        .foregroundStyle(Theme.muted)
                        .accessibilityHidden(true)
                }
            }
            .padding(.horizontal, 12)
            .frame(minHeight: 44)
            .background(destination == harness ? Theme.wash : Color.clear, in: RoundedRectangle(cornerRadius: 8))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(destination == harness ? .isSelected : [])
        .accessibilityIdentifier("chat-target-\(harness.rawValue)")
    }
}

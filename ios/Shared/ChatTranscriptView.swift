import MatchbloxKit
import SwiftUI

struct ChatTranscriptView: View {
    let core: HostLinkCore
    let session: String
    let machine: String?

    @State private var transcript: ChatTranscript?
    @State private var issue: String?
    @State private var loading = true
    @State private var revision = 0
    @State private var showsContext = false
    @State private var reviews: ReviewSnapshot?

    var body: some View {
        HStack(spacing: 0) {
            transcriptPane
            #if os(macOS)
            if showsContext {
                Divider()
                context.frame(width: 223)
            }
            #endif
        }
        #if os(iOS)
        .sheet(isPresented: $showsContext) {
            NavigationStack {
                context
                    .navigationTitle("Conversation")
                    .navigationBarTitleDisplayMode(.inline)
                    .toolbar {
                        ToolbarItem(placement: .confirmationAction) {
                            Button("Done") { showsContext = false }
                        }
                    }
            }
        }
        #endif
        .background(Theme.bg)
        .foregroundStyle(Theme.fg)
        .task(id: revision) { await read() }
        .task(id: session) {
            reviews = nil
            for await snapshot in core.reviewFeed() {
                if Task.isCancelled { break }
                reviews = snapshot
            }
        }
    }

    private var transcriptPane: some View {
        VStack(spacing: 0) {
            HStack {
                Text("Transcript")
                    .font(.subheadline.weight(.semibold))
                Spacer()
                Button {
                    revision += 1
                } label: {
                    Image(systemName: "arrow.clockwise")
                        .frame(minWidth: 44, minHeight: 44)
                }
                .buttonStyle(.plain)
                .foregroundStyle(Theme.accent)
                .accessibilityLabel("Refresh transcript")
                .disabled(loading)
                Button { showsContext.toggle() } label: {
                    Image(systemName: "sidebar.right")
                        .frame(minWidth: 44, minHeight: 44)
                }
                .buttonStyle(.plain)
                .accessibilityLabel(showsContext ? "Hide conversation details" : "Show conversation details")
            }
            .padding(.horizontal, 16)
            Divider().overlay(Theme.hair)

            if let issue {
                Text(issue)
                    .foregroundStyle(Theme.muted)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(16)
            }
            if let transcript, !transcript.messages.isEmpty {
                messages(transcript)
            } else if loading {
                ProgressView()
                    .accessibilityLabel("Reading transcript")
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if issue == nil {
                Text("There are no messages yet.")
                    .foregroundStyle(Theme.muted)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                Spacer()
            }
        }
    }

    private var context: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 12) {
                if let agent = transcript?.agent {
                    Text("Current agent").font(.headline)
                    HStack {
                        ChatAgentMark(agent: agent)
                        Text(AgentMark.name(agent) ?? agent)
                    }
                }
                Text("Pull requests").font(.headline)
                if let reviews {
                    let cards = reviews.reviews.filter { $0.id == session }
                    if cards.isEmpty {
                        Text("No review activity for this session.")
                            .foregroundStyle(Theme.muted)
                    }
                    ForEach(Array(cards.enumerated()), id: \.offset) { _, card in
                        DisclosureGroup(card.number.map { "#\($0) · \(card.branch)" } ?? card.branch) {
                            Text(card.line).frame(maxWidth: .infinity, alignment: .leading)
                            ForEach(card.why, id: \.self) { Text($0).foregroundStyle(Theme.muted) }
                        }
                        .font(.footnote)
                    }
                } else {
                    ProgressView().accessibilityLabel("Reading review activity")
                }
            }
            .padding(16)
        }
        .background(Theme.bg)
    }

    private func messages(_ transcript: ChatTranscript) -> some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 22) {
                if transcript.truncated == true {
                    Text("Showing recent messages")
                        .font(.footnote)
                        .foregroundStyle(Theme.muted)
                }
                ForEach(transcript.messages.indices, id: \.self) { index in
                    let message = transcript.messages[index]
                    ChatMessageView(
                        author: author(message, agent: transcript.agent),
                        agent: message.role == "assistant" ? transcript.agent : nil,
                        isUser: message.role == "user",
                        text: message.text
                    )
                }
            }
            .frame(maxWidth: 620, alignment: .leading)
            .padding(22)
            .frame(maxWidth: .infinity)
        }
        .defaultScrollAnchor(.bottom)
    }

    private func author(_ message: ChatTranscript.Message, agent: String) -> String {
        switch message.role {
        case "user": "You"
        case "assistant": AgentMark.name(agent) ?? agent
        default: "Another session"
        }
    }

    private func read() async {
        loading = true
        defer { loading = false }
        do {
            let next = try await core.chatTranscript(id: session, machine: machine)
            guard !Task.isCancelled else { return }
            transcript = next
            issue = nil
        } catch {
            if !Task.isCancelled { issue = error.localizedDescription }
        }
    }
}


struct ChatMessageView: View {
    let author: String
    let agent: String?
    let isUser: Bool
    let text: String

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 6) {
                if let agent {
                    ChatAgentMark(agent: agent)
                        .accessibilityRepresentation { Text(author) }
                } else {
                    Text(author).font(.footnote.weight(.semibold))
                }
            }
            .foregroundStyle(Theme.muted)
            Text(text)
                .font(.body)
                .lineSpacing(3)
                .textSelection(.enabled)
        }
        .padding(isUser ? 12 : 0)
        .background(isUser ? Theme.wash : Color.clear, in: RoundedRectangle(cornerRadius: 12))
        .frame(maxWidth: .infinity, alignment: isUser ? .trailing : .leading)
    }
}

struct ChatAgentMark: View {
    let agent: String

    var body: some View {
        if let asset = AgentMark.asset(agent) {
            Image(asset)
                .renderingMode(.template)
                .resizable()
                .scaledToFit()
                .frame(width: 14, height: 14)
                .accessibilityHidden(true)
        }
    }
}

import MatchbloxKit
import SwiftUI

/// One calm line under the session's top bar while its change waits for the owner's review:
/// `<name> waits for your review · Review`. A tap opens the review over the session; closing
/// it comes back here. It reads the link's review cards after each snapshot, and draws nothing
/// when no review waits.
struct ReviewBanner: View {
    let core: HostLinkCore?
    /// The session's phone id, as the review card names it.
    let session: String
    /// The session screen's `BOX`: a review left for the box opens at the same place next time.
    let onBox: () -> Void

    @State private var card: ReviewCard?
    @State private var open: ReviewCard?

    init(core: HostLinkCore?, session: String, onBox: @escaping () -> Void) {
        self.core = core
        self.session = session
        self.onBox = onBox
    }

    var body: some View {
        VStack(spacing: 0) {
            // Always here, so the task reads the cards while no review waits.
            Color.clear.frame(height: 0)
            if let card {
                Button { open = card } label: {
                    HStack(spacing: 0) {
                        Text("\(card.name) waits for your review · ")
                            .foregroundStyle(Theme.muted)
                        Text("Review")
                            .foregroundStyle(Theme.accent)
                        Spacer(minLength: 0)
                    }
                    .font(.footnote)
                    .lineLimit(1)
                    .padding(.horizontal, 16)
                    .frame(maxWidth: .infinity, minHeight: 36, alignment: .leading)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .background(Theme.wash)
                .overlay(alignment: .bottom) { Rectangle().fill(Theme.hair).frame(height: 1) }
                .accessibilityLabel("\(card.name) waits for your review")
                .accessibilityHint("Opens the review")
                .accessibilityIdentifier("review-banner")
            }
        }
        .task(id: session) {
            guard let core else { return }
            for await cards in core.reviewFeed() {
                card = cards.waiting(session: session)
            }
        }
        .fullScreenCover(isPresented: Binding(get: { open != nil }, set: { if !$0 { open = nil } })) {
            if let open, let core {
                ReviewEntry(review: open, host: core, onChat: { _ in self.open = nil }, onBox: onBox, onClose: { self.open = nil })
            }
        }
    }
}

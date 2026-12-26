import MatchbloxKit
import SwiftUI

/// The card before the limit: the running account's week ends before it resets. Its gold button
/// opens the hand off's sheet on the account with the most room, or on every choice when no
/// account keeps the conversation. "Not now" hides the card until the forecast changes.
struct LimitCard: View {
    let model: LimitCardModel
    let onContinue: (ChatDestination) -> Void
    let onOtherChoices: () -> Void
    let onNotNow: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HandoffSign(glyph: model.sign, color: Theme.warn, word: model.title, font: .headline)
            Text(model.detail)
                .font(.subheadline)
                .foregroundStyle(Theme.muted)
            if let most = model.most, let title = model.button {
                HandoffGoldButton(title: title, id: "limit-continue") { onContinue(most) }
                HStack(spacing: 8) {
                    HandoffPlainButton(title: LimitCardModel.otherChoices, id: "limit-other", action: onOtherChoices)
                    HandoffPlainButton(title: LimitCardModel.notNow, id: "limit-not-now", action: onNotNow)
                }
            } else {
                HandoffGoldButton(title: LimitCardModel.otherChoices, id: "limit-other", action: onOtherChoices)
                HandoffPlainButton(title: LimitCardModel.notNow, id: "limit-not-now", action: onNotNow)
            }
        }
        .padding(14)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Theme.bg, in: RoundedRectangle(cornerRadius: 10))
        .overlay { RoundedRectangle(cornerRadius: 10).strokeBorder(Theme.hair).allowsHitTesting(false) }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("limit-card")
    }
}

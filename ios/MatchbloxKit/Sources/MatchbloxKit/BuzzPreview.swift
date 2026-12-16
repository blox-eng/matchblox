import Foundation

/// A display-only part of the opened notification. The ticket stays with BuzzAnswer.
public struct BuzzPreview: Codable, Equatable, Sendable {
    public let title: String
    public let agent: String
    public let machine: String?
    public let chain: String?
    public let ask: String
    public let lines: [String]

    public static let key = "sessionPreview"

    public var subtitle: String {
        [chain, machine].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · ")
    }

    public static func read(_ text: String) -> Self? {
        guard let preview = try? JSONDecoder().decode(Self.self, from: Data(text.utf8)),
              !preview.title.isEmpty, !preview.ask.isEmpty else { return nil }
        return preview
    }
}

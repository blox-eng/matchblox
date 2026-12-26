import Foundation

/// How the chat reads an entry's text. Agent text can be steered by a repo or a web page, so
/// only a web link stays a link: `matchblox://` would pair or answer with one tap.
public enum ChatText {
    /// The text as inline markdown: emphasis, code and web links. A link to any other scheme
    /// keeps its text and loses its link; a text that is no markdown shows as it is.
    public static func markdown(_ text: String) -> AttributedString {
        let options = AttributedString.MarkdownParsingOptions(interpretedSyntax: .inlineOnlyPreservingWhitespace)
        guard let parsed = try? AttributedString(markdown: text, options: options) else { return AttributedString(text) }
        var shown = parsed
        for run in parsed.runs {
            if let link = run.link, !isWebLink(link) { shown[run.range].link = nil }
        }
        return shown
    }

    public static func isWebLink(_ url: URL) -> Bool {
        ["http", "https"].contains(url.scheme?.lowercased() ?? "")
    }

    /// What a tool call with no path runs: the `command` the decoder found in it, else its
    /// input's `command`, `pattern` or `url`, else the text's first line. Nil for an empty text.
    public static func toolSummary(_ text: String, command: String? = nil) -> String? {
        if let command, let line = firstLine(command) { return line }
        if let object = (try? JSONSerialization.jsonObject(with: Data(text.utf8))) as? [String: Any] {
            for key in ["command", "pattern", "url"] {
                if let value = object[key] as? String, let line = firstLine(value) { return line }
            }
        }
        return firstLine(text)
    }

    /// Who sent a message to whom, as its card heads it: "api → web-cart". The sender alone when
    /// the receiver is not named, and "An agent" when the sender is not.
    public static func messageHeader(_ extra: [String: String]) -> String {
        let from = extra["from"].flatMap { $0.isEmpty ? nil : $0 } ?? "An agent"
        guard let to = extra["to"], !to.isEmpty else { return from }
        return from + " → " + to
    }

    /// A sent review's comments: the pasted text without its first line, which the header says.
    public static func reviewBody(_ text: String) -> String {
        guard let cut = text.firstIndex(of: "\n") else { return text }
        return text[cut...].trimmingCharacters(in: .whitespacesAndNewlines)
    }

    /// A sent review's card header: "Review · 2 comments".
    public static func reviewHeader(_ extra: [String: String]) -> String {
        guard let n = extra["comments"].flatMap(Int.init), n > 0 else { return "Review" }
        return "Review · \(n) " + (n == 1 ? "comment" : "comments")
    }

    private static func firstLine(_ text: String) -> String? {
        text.split(whereSeparator: \.isNewline).first.map { String($0.prefix(120)) }
    }
}

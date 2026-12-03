import LocalAuthentication
import MatchbloxKit
import SwiftUI
import UIKit

/// A waiting review, from its card to Finish: the files, one hunk a screen, a comment on a line,
/// and Finish, over the belt in its Review layout. `host` is the link of the card's computer
/// (`HostLink.core`). `onClose` shows home again; `onChat` opens the agent's session by its id.
struct ReviewEntry: View {
    let review: ReviewCard
    let host: any ReviewHost
    var onChat: (String) -> Void = { _ in }
    let onClose: () -> Void

    var body: some View {
        ReviewStage(review: review, host: host, onChat: onChat, onClose: onClose)
            .ignoresSafeArea(.keyboard)
    }
}

private struct ReviewStage: UIViewControllerRepresentable {
    let review: ReviewCard
    let host: any ReviewHost
    let onChat: (String) -> Void
    let onClose: () -> Void

    func makeUIViewController(context: Context) -> ReviewController {
        let onChat = onChat
        let onClose = onClose
        return ReviewController(card: review, host: host) { exit in
            switch exit {
            case .close: onClose()
            case .chat(let id): onChat(id)
            }
        }
    }

    func updateUIViewController(_ controller: ReviewController, context: Context) {}
}

/// The review's screens over its belt, as the session screen lays its terminal over its belt:
/// the belt rides on the keyboard while a comment is written.
final class ReviewController: UIViewController {
    private let model: ReviewModel
    private let belt = BeltView()

    init(card: ReviewCard, host: any ReviewHost, onExit: @escaping (ReviewNav.Exit) -> Void) {
        model = ReviewModel(card: card, host: host, check: FaceIDCheck(), before: BeltLayout.load(from: .standard))
        super.init(nibName: nil, bundle: nil)
        model.onExit = { [weak self] exit in
            if exit == .close, let self, self.belt.layout == .review { self.belt.turn(to: self.model.nav.leave) }
            onExit(exit)
        }
    }

    required init?(coder: NSCoder) { nil }

    override func viewDidLoad() {
        super.viewDidLoad()
        view.backgroundColor = UIColor(Theme.bg)
        let screens = UIHostingController(rootView: ReviewScreens(model: model))
        screens.view.backgroundColor = .clear
        // The belt rides on the keyboard, and the screens end on the belt: no second inset.
        screens.safeAreaRegions.remove(.keyboard)
        addChild(screens)
        screens.view.translatesAutoresizingMaskIntoConstraints = false
        belt.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(screens.view)
        view.addSubview(belt)
        NSLayoutConstraint.activate([
            screens.view.topAnchor.constraint(equalTo: view.topAnchor),
            screens.view.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            screens.view.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            screens.view.bottomAnchor.constraint(equalTo: belt.topAnchor),
            belt.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            belt.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            belt.bottomAnchor.constraint(equalTo: view.keyboardLayoutGuide.topAnchor),
        ])
        screens.didMove(toParent: self)

        // The review's keys send codes of matchblox's own; the head's press sends Return.
        belt.onSend = { [weak self] bytes in
            guard let key = ReviewBelt.key(bytes) else { return }
            self?.model.press(key)
        }
        belt.onHeadNotches = { [weak self] notches in self?.model.roll(notches) ?? .end }
        belt.onHeadPage = { [weak self] older in self?.model.roll(older ? 1 : -1) ?? .end }
        // A layout picked in the drawer is the person's pick, and leaves the review.
        belt.onLayout = { [weak self] picked in
            if picked != .review { self?.model.onExit(.close) }
        }
        belt.onBox = { [weak self] in self?.model.onExit(.close) }
        belt.onKeyboard = { [weak self] in self?.view.endEditing(true) }
        belt.showReview()

        Task { await model.load() }
    }
}

/// The Face ID check before a send or an ok: the passcode stands in for a face, as it does for
/// every key of the app.
struct FaceIDCheck: OwnerCheck {
    func check(_ reason: String) async -> Bool {
        let context = LAContext()
        defer { context.invalidate() }
        return (try? await context.evaluatePolicy(.deviceOwnerAuthentication, localizedReason: reason)) ?? false
    }
}

/// One review's state on the phone: the change read from the host, where the reader is, the
/// comments kept at its head, and the line of the last act.
@MainActor
@Observable
final class ReviewModel {
    enum Phase: Equatable {
        case reading
        case ready
        case failed(String)
    }

    private(set) var nav: ReviewNav
    private(set) var phase = Phase.reading
    private(set) var shown: ReviewBody?
    /// The comments kept at the head shown, as the host last said, and those kept since.
    private(set) var kept: [ReviewComment] = []
    /// Finish's comments and push, read again each time Finish opens.
    private(set) var finish: ReviewFinish?
    /// The last act's answer, or what the owner must do next.
    private(set) var line: String?
    private(set) var busy = false
    var draft = ""
    var typed = ""

    let host: any ReviewHost
    private let check: any OwnerCheck
    @ObservationIgnored var onExit: (ReviewNav.Exit) -> Void = { _ in }

    init(card: ReviewCard, host: any ReviewHost, check: any OwnerCheck, before: BeltLayout) {
        nav = ReviewNav(card: card, before: before)
        self.host = host
        self.check = check
    }

    var card: ReviewCard { nav.card }

    func load() async {
        phase = .reading
        switch await ReviewSession.load(card, from: host) {
        case .ready(let shown, let comments):
            self.shown = shown
            kept = comments.unsent
            nav.loaded(shown.review)
            phase = .ready
        case .failed(let why), .unreached(let why):
            phase = .failed(why)
        }
    }

    func press(_ key: ReviewBelt.Key) {
        if key == .comment, nav.screen == .comment {
            Task { await keep() }
            return
        }
        guard !busy || key == .chat else { return }
        let was = nav.screen
        line = nil
        if let exit = nav.press(key) {
            onExit(exit)
            return
        }
        if nav.screen == .comment, was != .comment { draft = "" }
        if nav.screen == .finish, was != .finish { Task { await readFinish() } }
    }

    func open(file: Int) {
        nav.open(file: file)
    }

    func choose(line: Int) {
        nav.choose(line: line)
    }

    /// The head's detents, in the head's sense (positive: older, as a terminal scrolls back):
    /// a roll down goes back a hunk, a roll up goes on. Off a hunk the head only bumps.
    func roll(_ notches: Int) -> HeadRoute {
        let route = nav.roll(-notches)
        return route == .nothing ? .end : route
    }

    func keep() async {
        let text = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        guard let shown, var comment = nav.anchor, !text.isEmpty, !busy else { return }
        comment.text = text
        busy = true
        let outcome = await ReviewSession.keep(comment, card: card, shown: shown, via: host)
        busy = false
        if case .done = outcome {
            kept.removeAll { $0.file == comment.file && $0.line == comment.line && $0.side == comment.side }
            kept.append(comment)
            draft = ""
            nav.commented()
        } else {
            line = Self.words(outcome)
        }
    }

    func send() async {
        guard let finish, !busy else { return }
        busy = true
        let outcome = await finish.send(via: host, check: check)
        busy = false
        line = Self.words(outcome)
        if case .done = outcome { await readFinish() }
    }

    func ok() async {
        guard let finish, !busy else { return }
        busy = true
        let outcome = await finish.ok(typed: typed.trimmingCharacters(in: .whitespaces).lowercased(), via: host, check: check)
        busy = false
        line = outcome == .needsYes ? "type yes to discard \(finish.comments.count == 1 ? "the comment" : "the comments")" : Self.words(outcome)
        if case .done = outcome {
            typed = ""
            await readFinish()
        }
    }

    /// The comments at the head shown and the push an ok is for, as the host has them now.
    private func readFinish() async {
        guard let shown else { return }
        switch await ReviewSession.comments(card, shown: shown, via: host) {
        case .ready(_, let comments):
            kept = comments.unsent
            finish = ReviewFinish(card: card, shown: shown, comments: comments)
        case .failed(let why), .unreached(let why):
            finish = nil
            line = why
        }
    }

    private static func words(_ outcome: ReviewOutcome) -> String {
        switch outcome {
        case .done(let line), .refused(let line), .unreached(let line): line
        case .needsYes: "type yes to discard the comments"
        case .notChecked: "Face ID did not pass · nothing was sent"
        }
    }
}

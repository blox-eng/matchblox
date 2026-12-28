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
    /// `BOX`: the review keeps its place, closes, and this opens the box; nil closes only.
    var onBox: (() -> Void)?
    let onClose: () -> Void

    @Environment(\.scenePhase) private var scenePhase

    /// The app switcher keeps a snapshot of the screen: away from it, the review's diff is
    /// covered, as the session screen covers its pane. A full screen cover sits above that one.
    var body: some View {
        ReviewStage(review: review, host: host, onChat: onChat, onBox: onBox, onClose: onClose)
            .ignoresSafeArea(.keyboard)
            .overlay {
                if scenePhase != .active {
                    Theme.bg
                        .ignoresSafeArea()
                        .accessibilityElement()
                        .accessibilityIdentifier("review-privacy-cover")
                        #if DEBUG
                        .onAppear { UITestLog.shared.add("review-cover") }
                        #endif
                }
            }
    }
}

private struct ReviewStage: UIViewControllerRepresentable {
    let review: ReviewCard
    let host: any ReviewHost
    let onChat: (String) -> Void
    let onBox: (() -> Void)?
    let onClose: () -> Void

    func makeUIViewController(context: Context) -> ReviewController {
        let onChat = onChat
        let onBox = onBox
        let onClose = onClose
        let controller = ReviewController(card: review, host: host) { exit in
            switch exit {
            case .close: onClose()
            case .chat(let id): onChat(id)
            }
        }
        controller.onBox = {
            onClose()
            onBox?()
        }
        return controller
    }

    func updateUIViewController(_ controller: ReviewController, context: Context) {}
}

/// The review's screens over its belt, as the session screen lays its terminal over its belt:
/// the belt rides on the keyboard while a comment is written.
final class ReviewController: UIViewController {
    private let model: ReviewModel
    private let belt = BeltView()
    /// `BOX` was pressed: the place is kept, and the review closes for the box.
    var onBox: () -> Void = {}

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
        belt.onBox = { [weak self] in
            guard let self else { return }
            self.model.keepPlace()
            self.belt.turn(to: self.model.nav.leave)
            self.onBox()
        }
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
    /// Finish's comments and push, read again each time Finish opens.
    private(set) var finish: ReviewFinish?
    /// The last act's answer, or what the owner must do next.
    private(set) var line: String?
    private(set) var busy = false
    /// The text of the comment open under its line.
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
            nav.loaded(shown.review, comments: comments.unsent, ranges: shown.ranges)
            if let place = ReviewBox.places.take(for: card) { nav.restore(place) }
            phase = .ready
            if nav.screen == .finish { await readFinish() } // the sidebar's send, or back from the box
        case .failed(let why), .unreached(let why):
            phase = .failed(why)
        }
    }

    /// A press of the head saves the comment open, or opens the chosen line's, its text ready.
    func press(_ key: ReviewBelt.Key) {
        if key == .comment, nav.editing != nil {
            Task { await keep() }
            return
        }
        guard !busy || key == .chat else { return }
        let was = nav.screen
        line = nil
        if let exit = nav.press(key) {
            if exit == .close { _ = ReviewBox.places.take(for: card) }
            onExit(exit)
            return
        }
        draft = nav.editing?.comment.text ?? ""
        if nav.screen == .finish, was != .finish { Task { await readFinish() } }
    }

    func open(file: Int) {
        nav.open(file: file)
    }

    /// A tap on a line opens its comment in place: its text to edit, or a new one.
    func tap(line: Int) {
        guard !busy else { return }
        let was = nav.editing
        nav.tap(line: line, draft: draft)
        if nav.editing != was { draft = nav.editing?.comment.text ?? "" }
    }

    /// The field closes unsaved.
    func dismiss() {
        nav.dismiss()
        draft = ""
    }

    /// Before the box: where the review is, so it opens there again.
    func keepPlace() {
        ReviewBox.places.keep(nav.place, for: card)
    }

    /// The head's detents, in the head's sense (positive: older, as a terminal scrolls back):
    /// a roll down goes back a hunk, a roll up goes on. Off a hunk the head only bumps.
    func roll(_ notches: Int) -> HeadRoute {
        if nav.editing != nil { draft = "" }
        let route = nav.roll(-notches)
        return route == .nothing ? .end : route
    }

    /// Saves the comment open: its new text, or none to take it away.
    func keep() async {
        guard let shown, !busy, let comment = nav.save(draft) else { return }
        busy = true
        let outcome = await ReviewSession.keep(comment, card: card, shown: shown, via: host)
        busy = false
        line = Self.words(outcome)
        if case .done = outcome {
            draft = ""
            nav.saved(comment)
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

    /// Drops the card of a held push; the push waits on the desk.
    func dismissCard() async {
        guard let finish, !busy else { return }
        busy = true
        let outcome = await finish.dismiss(via: host, check: check)
        busy = false
        line = Self.words(outcome)
    }

    /// The comments at the head shown and the push an ok is for, as the host has them now.
    private func readFinish() async {
        guard let shown else { return }
        switch await ReviewSession.comments(card, shown: shown, via: host) {
        case .ready(_, let comments):
            nav.refreshed(comments: comments.unsent)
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

/// Where each review was left for the box, for as long as the app runs: the next open of that
/// review starts there, if its head is the same.
@MainActor
enum ReviewBox {
    static var places = ReviewPlaces()
}

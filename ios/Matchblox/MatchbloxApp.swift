import MatchbloxKit
import SwiftUI
import UserNotifications

/// Asks iOS for the push tokens at launch, names the buzz categories and ends stray activities.
/// Nothing here connects to a host, except an Approve or Decline from a notification.
final class AppDelegate: NSObject, UIApplicationDelegate, UNUserNotificationCenterDelegate {
    func application(
        _ application: UIApplication,
        didFinishLaunchingWithOptions launchOptions: [UIApplication.LaunchOptionsKey: Any]? = nil
    ) -> Bool {
        UNUserNotificationCenter.current().delegate = self
        let buzz = UNNotificationCategory(
            identifier: BuzzPayload.category,
            actions: [],
            intentIdentifiers: [],
            hiddenPreviewsBodyPlaceholder: BuzzPayload.hiddenBody,
            options: []
        )
        let answer = UNNotificationCategory(
            identifier: BuzzPayload.answerCategory,
            actions: BuzzAnswer.actions.map(\.notificationAction),
            intentIdentifiers: [],
            hiddenPreviewsBodyPlaceholder: BuzzPayload.hiddenBody,
            options: []
        )
        UNUserNotificationCenter.current().setNotificationCategories([buzz, answer])
        MainActor.assumeIsolated {
            PushTokens.shared.begin()
            IslandSettings.endStrayActivities()
        }
        return true
    }

    func application(_ application: UIApplication, didRegisterForRemoteNotificationsWithDeviceToken deviceToken: Data) {
        let token = hexToken(deviceToken)
        MainActor.assumeIsolated {
            PushTokens.shared.device = token
            IslandSettings.keptDeviceToken = token
        }
    }

    func application(_ application: UIApplication, didFailToRegisterForRemoteNotificationsWithError error: Error) {
        islandLog.error("no device token: \(String(describing: error), privacy: .public)")
    }

    /// Approve or Decline sends the buzz's answer to its host, with the app left in the
    /// background (`NotificationAnswer`). A tapped buzz opens its session through the link handling of
    /// a tapped island: `userInfo["open"]`, which the buzz extension sets, else the link of the
    /// buzz's plain id (`BuzzPayload.link`).
    nonisolated func userNotificationCenter(
        _ center: UNUserNotificationCenter,
        didReceive response: UNNotificationResponse,
        withCompletionHandler completionHandler: @escaping () -> Void
    ) {
        let userInfo = response.notification.request.content.userInfo
        if let choice = BuzzAnswer.choice(action: response.actionIdentifier),
           let answer = BuzzAnswer(userInfo: userInfo),
           let event = BuzzPayload.event(userInfo),
           let machine = BuzzPayload.answerMachine(userInfo) {
            let name = BuzzAnswer.name(line: response.notification.request.content.body)
            Task { @MainActor in
                await NotificationAnswer.send(choice, answer: answer, host: event.target, machine: machine, name: name)
                completionHandler()
            }
            return
        }
        let url = (userInfo["open"] as? String).flatMap(URL.init(string:)).flatMap(OpenLink.init(url:))?.url
            ?? BuzzPayload.link(userInfo)
        if let url {
            Task { @MainActor in UIApplication.shared.open(url) }
        }
        completionHandler()
    }

    /// A buzz that comes while the app is open shows as a banner too.
    nonisolated func userNotificationCenter(
        _ center: UNUserNotificationCenter,
        willPresent notification: UNNotification,
        withCompletionHandler completionHandler: @escaping (UNNotificationPresentationOptions) -> Void
    ) {
        completionHandler([.banner, .list, .sound])
    }
}

@main
struct MatchbloxApp: App {
    @UIApplicationDelegateAdaptor(AppDelegate.self) private var appDelegate
    private let store = HostStore.standard
    @State private var router: Router
    @Environment(\.scenePhase) private var scenePhase
    @State private var needsYou = NeedsYouModel()
    /// The stream of the session the router shows, or of the one it just left while its screen
    /// slides away: closed then, so no key reaches it.
    @State private var session: SessionStream?
    /// One line over the screen for a moment, such as a session that ended.
    @State private var notice: String?
    /// Narrow: the list lies over the open session. Wide: the list is folded away.
    @State private var drawer = false
    @State private var folded = false
    @State private var scanProblem: String?
    @State private var scanNotice: String?

    init() {
        #if DEBUG
        let arguments = ProcessInfo.processInfo.arguments
        if arguments.contains("-resetStokerPreference") {
            UserDefaults.standard.removeObject(forKey: StokerDock.visibilityKey)
        }
        // The UI test's empty store.
        if arguments.contains("-resetHosts") {
            try? FileManager.default.removeItem(at: HostStore.standard.file)
        }
        // The UI test's way to the demo host, with no pairing screen in between.
        if arguments.contains("-openDemoHost") {
            do {
                try HostStore.standard.upsert(.demo)
            } catch {
                fatalError("The demo host did not save: \(error)")
            }
        }
        // The UI test's raw console. Every other UI test launch turns it off, so a test that
        // turned it on leaves it on for none after it.
        if arguments.contains("-rawConsole") {
            RawConsole().on = true
        } else if arguments.contains("-openDemoHost") || arguments.contains("-resetHosts") {
            RawConsole().on = false
        }
        #endif
        let raw = RawConsole().on
        _router = State(initialValue: Router(first: Opening.first(hosts: HostStore.standard.all(), raw: raw), raw: raw))
    }

    var body: some Scene {
        WindowGroup {
            NavigationStack(path: sessionPath) {
                base
                    .toolbar(.hidden, for: .navigationBar)
                    .navigationDestination(for: SessionPath.self) { path in
                        sessionScreen(path)
                            .toolbar(.hidden, for: .navigationBar)
                    }
            }
            .accessibilityHidden(router.session != nil && router.layer != nil)
            // BOX from a session: home over it, and `‹` back to it as it was.
            .overlay {
                if router.session != nil, let shown = router.layer {
                    sessionLayer(shown)
                }
            }
            .foregroundStyle(Theme.fg)
            .fontDesign(.monospaced)
            .tint(Theme.accent)
            .preferredColorScheme(.dark)
            #if DEBUG
            .overlay(alignment: .topLeading) { testLog }
            // The UI test's buzz for a demo session, a moment after a card's sheet comes up: the
            // demo host has no link, so its session goes to where a link's goes. The wait outlasts
            // XCUITest's first look at the sheet, which can come 2 s after the tap.
            .onChange(of: needsYou.sheet != nil) { _, up in
                guard up, let id = UserDefaults.standard.string(forKey: "demoBuzzOverSheet") else { return }
                Task {
                    try? await Task.sleep(for: .seconds(4))
                    openSession(SessionTarget(host: .demo, id: id, name: ""))
                }
            }
            #endif
            .onOpenURL(perform: open)
            .onChange(of: place) { _, place in LastPlace().remember(place) }
            .onChange(of: router, initial: true) { followRouter() }
            .onChange(of: router.session.map { needsYou.sessions(of: $0.target.host) } ?? []) { _, sessions in
                if let host = router.session?.target.host { router.named(sessions, on: host) }
            }
            .onChange(of: sessionMachineReach) { _, reachable in
                if let reachable { session?.machine(reachable: reachable) }
            }
            .onChange(of: scenePhase) { _, phase in
                switch phase {
                case .background:
                    needsYou.scene(active: false)
                    #if DEBUG
                    UITestLog.shared.scanContainer()
                    #endif
                case .active: needsYou.scene(active: true)
                default: break
                }
            }
        }
    }

    /// The route under any open session, as today.
    private var base: some View {
        ZStack {
            Theme.bg.ignoresSafeArea()
            switch router.base {
            case .scan:
                ScanView(
                    problem: scanProblem,
                    notice: scanNotice,
                    onCode: open,
                    onDemo: store.offersDemo ? { go(.demoScan) } : nil,
                    onCancel: store.all().isEmpty ? nil : { go(Opening.first(hosts: store.all(), raw: RawConsole().on)) }
                )
            case .demoScan:
                DemoScanView(
                    store: store,
                    onDone: {
                        withAnimation(UIAccessibility.isReduceMotionEnabled ? nil : .easeOut(duration: 0.3)) {
                            go(.needsYou)
                        }
                    },
                    onBack: { go(Opening.first(hosts: store.all(), raw: RawConsole().on)) }
                )
            case .pair(let draft):
                PairingView(
                    draft: draft,
                    store: store,
                    onPaired: { _ in
                        withAnimation(UIAccessibility.isReduceMotionEnabled ? nil : .easeOut(duration: 0.3)) {
                            go(.needsYou)
                        }
                    },
                    onScanAgain: { go(.scan) }
                )
                .id(draft.payload.key)
            case .console(let host):
                ConsoleView(
                    host: host,
                    onFailure: { failure in
                        var sight = HostSight()
                        sight.markFailed(host.fingerprint)
                        go(.reach(host, failure))
                    },
                    onHosts: Opening.consoleOffersHosts(hostCount: store.all().count) ? { openHome() } : nil,
                    onScanAgain: { go(.scan) }
                )
                .id(host.fingerprint)
                .transition(.move(edge: .trailing))
                .zIndex(1)
                .accessibilityHidden(router.layer != nil)
                if let shown = router.layer {
                    layer(shown, behind: host)
                        .zIndex(2)
                }
            // A session opens beside Needs you on a wide screen, and over it on a narrow one.
            case .needsYou, .session:
                SessionDeck(open: router.session != nil, drawer: $drawer, folded: $folded) {
                    NeedsYouView(
                        model: needsYou,
                        onConsole: RawConsole().on ? { go(.console($0)) } : nil,
                        onSession: { target in
                            drawer = false
                            folded = true // wide: the session takes the screen; ☰ brings the list back
                            openSession(target)
                        },
                        onSettings: { go(.hosts) }
                    )
                    .onAppear { needsYou.connect(hosts: store.all()) }
                } pane: {
                    if let open = router.session {
                        sessionScreen(SessionPath(place: open))
                    }
                }
            case .hosts:
                home(behind: nil)
            case .reach(let host, let failure):
                ReachView(
                    host: host,
                    failure: failure,
                    store: store,
                    onRetry: { go(.console($0)) },
                    onScanAgain: { go(.scan) }
                )
            case .island:
                IslandView(store: store, onBack: { go(.hosts) })
            }
            if let notice {
                Text(notice)
                    .font(.footnote)
                    .foregroundStyle(Theme.fg)
                    .padding(.horizontal, 14)
                    .padding(.vertical, 10)
                    .background(Theme.wash, in: Capsule())
                    .overlay(Capsule().strokeBorder(Theme.hair, lineWidth: 1))
                    .frame(maxHeight: .infinity, alignment: .top)
                    .padding(.top, 8)
                    .onTapGesture { self.notice = nil }
                    .task(id: notice) {
                        try? await Task.sleep(for: .seconds(8))
                        guard !Task.isCancelled else { return }
                        self.notice = nil
                    }
                    .zIndex(3)
            }
        }
    }

    /// The open session on the stack's path: zero or one. A pop, `‹` or a swipe back, leaves it.
    /// Over Needs you the deck shows it instead, so the stack's path stays empty.
    private var sessionPath: Binding<[SessionPath]> {
        Binding(
            get: { deckShowsSession ? [] : router.session.map { [SessionPath(place: $0)] } ?? [] },
            set: { path in
                if path.isEmpty, router.session != nil { router.back() }
            }
        )
    }

    private var deckShowsSession: Bool {
        switch router.base {
        case .needsYou, .session: true
        default: false
        }
    }

    /// The session screen on its stream, which keeps its name while it slides away.
    @ViewBuilder
    private func sessionScreen(_ path: SessionPath) -> some View {
        if let session, session.path == path {
            SessionView(
                stream: session,
                dot: needsYou.dot(of: path.place.target),
                agent: needsYou.sessions(of: path.place.target.host).first { $0.id == path.place.target.id }?.agent,
                view: needsYou.sessions(of: path.place.target.host).first { $0.id == session.sessionID }?.view,
                context: needsYou.sessions(of: path.place.target.host).first { $0.id == session.sessionID }?.contextPct
                    .map { Int($0.rounded()) },
                onBack: { router.back() },
                onBox: openHome
            )
            .id(session.opens)
        } else {
            Theme.bg.ignoresSafeArea()
        }
    }

    /// Whether the desk reaches the open session's machine, from home's list.
    private var sessionMachineReach: Bool? {
        guard let session, let host = router.session?.target.host else { return nil }
        return needsYou.reachable(session.computer, on: host)
    }

    /// Where Pocket is, for the next launch: the open session, else the route under it.
    private var place: Route {
        guard let open = router.session else { return router.base }
        return .session(open.target.host, id: open.target.id, name: open.target.name)
    }

    /// Keeps one stream, the open session's: a new open closes the one before it, and a session
    /// the router left is closed. A session that ends goes back, and Needs you says so.
    private func followRouter() {
        guard let open = router.session else {
            session?.close()
            return
        }
        if let session, session.path == SessionPath(place: open), session.opens == router.opens {
            session.named(open.target.name)
            return
        }
        session?.close()
        needsYou.connect(hosts: store.all())
        let opens = router.opens
        let stream = SessionStream(
            place: open, opens: opens, link: needsYou.link(for: open.target), machine: needsYou.machine(of: open.target)
        )
        stream.onEnded = { line in
            guard router.opens == opens, router.session != nil else { return }
            router.back()
            notice = line
        }
        session = stream
    }

    /// Home or Live Activity over the console `live`, opaque so the console takes no tap.
    @ViewBuilder
    private func layer(_ shown: Router.Layer, behind live: Host) -> some View {
        Group {
            switch shown {
            case .home: home(behind: live)
            case .island: IslandView(store: store, onBack: { router.back() })
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(Theme.bg.ignoresSafeArea())
        .contentShape(Rectangle())
    }

    /// Home or Live Activity over the open session, which stays open under it.
    @ViewBuilder
    private func sessionLayer(_ shown: Router.Layer) -> some View {
        Group {
            switch shown {
            case .home: home(behind: nil, session: router.session?.target.name)
            case .island: IslandView(store: store, onBack: { router.back() })
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(Theme.bg.ignoresSafeArea())
        .contentShape(Rectangle())
    }

    /// Home over the console `live` or over the open `session`, or on its own when both are nil.
    private func home(behind live: Host?, session: String? = nil) -> some View {
        HostsView(
            store: store,
            backHost: live,
            backSession: session,
            onOpen: { host in
                if host.fingerprint == live?.fingerprint {
                    router.back()
                } else {
                    go(RawConsole().on ? .console(host) : .needsYou)
                }
            },
            onBack: { router.back() },
            onRawConsole: { on in
                RawConsole().on = on
                // Off, nothing shows the console: not even the one under home.
                if !on, case .console = router.base { go(.hosts) }
            },
            onNeedsYou: store.all().isEmpty ? nil : { go(.needsYou) },
            onPair: { go(.scan) },
            onIsland: { go(.island) },
            onDemo: { go(.demoScan) },
            onHostRemoved: { host in
                if HomeRemove.clearsBack(removedFingerprint: host.fingerprint, backFingerprint: live?.fingerprint) {
                    go(.hosts)
                }
                needsYou.connect(hosts: store.all())
            },
            direct: needsYou.direct,
            onRemoveDemo: { needsYou.removeDemo(link: $0) }
        )
    }

    /// The `BOX` stamp: home, drawn over the raw console or the session, which stays connected.
    /// The keyboard goes down so it does not sit over home.
    private func openHome() {
        UIApplication.shared.sendAction(#selector(UIResponder.resignFirstResponder), to: nil, from: nil, for: nil)
        router.box()
    }

    private func go(_ next: Route) {
        scanProblem = nil
        scanNotice = nil
        notice = nil
        router.go(next)
    }

    /// A row, a buzz, the island or a link opens its session over home. A push under a sheet
    /// still on screen leaves the session screen blank, so the answer sheet closes first and
    /// opens it from its `onDismiss`; the belt editor or a link's sheet closes first too.
    private func openSession(_ target: SessionTarget) {
        if needsYou.sheet != nil {
            needsYou.opening = target
            needsYou.sheet = nil
            return
        }
        let root = UIApplication.shared.connectedScenes.lazy.compactMap { ($0 as? UIWindowScene)?.keyWindow?.rootViewController }.first
        guard let root, root.presentedViewController != nil else {
            router.open(target, from: .needsYou, raw: RawConsole().on)
            return
        }
        root.dismiss(animated: true) { router.open(target, from: .needsYou, raw: RawConsole().on) }
    }

    /// An asking row the island or a link names opens its answer sheet over home, on its machine;
    /// a sheet or another screen that covers home closes first.
    private func answer(_ row: NeedsYouModel.Row) {
        go(.needsYou)
        let root = UIApplication.shared.connectedScenes.lazy.compactMap { ($0 as? UIWindowScene)?.keyWindow?.rootViewController }.first
        guard needsYou.sheet == nil, let root, root.presentedViewController != nil else {
            needsYou.sheet = row
            return
        }
        root.dismiss(animated: true) { needsYou.sheet = row }
    }

    /// A tapped session (`matchblox://open`) opens through `openSession`, an asking one through
    /// `answer`, other links through the
    /// router; an open console gives way to them and to a new pairing code only.
    private func open(_ url: URL) {
        if url.host == "open" {
            if let link = OpenLink(url: url) {
                if !RawConsole().on, let target = Router.target(of: link, hosts: store.all()) {
                    if link.ask, let row = needsYou.row(named: link, on: target.host) {
                        answer(row)
                    } else {
                        openSession(target)
                    }
                } else {
                    router.open(link, hosts: store.all(), raw: RawConsole().on)
                }
            } else if case .console = router.base {
                return
            } else {
                go(Opening.first(hosts: store.all(), raw: RawConsole().on))
            }
            return
        }
        if case .console = router.base, url.host?.lowercased() != "pair" { return }
        do {
            let payload = try PairPayload(url: url)
            go(.pair(PairDraft(payload: payload, phoneName: Pairing.cleanName(UIDevice.current.name))))
        } catch {
            scanProblem = Pairing.message(for: error)
            router.go(.scan)
        }
    }

    #if DEBUG
    /// The UI tests' log: a point the eye cannot see.
    @ViewBuilder
    private var testLog: some View {
        if UITestLog.shows {
            Text("log")
                .font(.system(size: 1))
                .opacity(0.05)
                .allowsHitTesting(false)
                .accessibilityIdentifier("ui-test-log")
                .accessibilityValue(UITestLog.shared.words.joined(separator: " "))
        }
    }
    #endif
}

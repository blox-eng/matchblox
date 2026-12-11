import XCTest
@testable import MatchbloxKit

final class StokerListenTests: XCTestCase {
    private let all: [StokerListen.Permission] = [.granted, .denied, .undetermined]

    func testNoOnDeviceSpeechRefusesToListen() {
        for mic in all {
            for speech in all {
                XCTAssertNotEqual(StokerListen.decide(mic: mic, speech: speech, onDevice: false), .listen, "\(mic) \(speech)")
            }
        }
        XCTAssertEqual(StokerListen.decide(mic: .granted, speech: .granted, onDevice: false),
                       .refuse("Speech on this iPhone needs the network. The stoker only listens on the device."))
    }

    func testDeniedShowsSettings() {
        let settings = StokerListen.settings("Allow the microphone and speech in Settings to talk to the stoker.")
        XCTAssertEqual(StokerListen.decide(mic: .denied, speech: .granted, onDevice: true), settings)
        XCTAssertEqual(StokerListen.decide(mic: .granted, speech: .denied, onDevice: true), settings)
        XCTAssertEqual(StokerListen.decide(mic: .denied, speech: .undetermined, onDevice: true), settings)
    }

    func testUndecidedAsks() {
        XCTAssertEqual(StokerListen.decide(mic: .undetermined, speech: .granted, onDevice: true), .ask)
        XCTAssertEqual(StokerListen.decide(mic: .granted, speech: .undetermined, onDevice: true), .ask)
    }

    func testAllGrantedListens() {
        XCTAssertEqual(StokerListen.decide(mic: .granted, speech: .granted, onDevice: true), .listen)
    }
}

import Foundation

/// Whether the stoker may listen. Speech becomes text on the iPhone or not at all: no answer
/// here ever lets audio leave the phone (design/0022, privacy).
public enum StokerListen: Equatable, Sendable {
    case listen
    case ask
    case settings(String)
    case refuse(String)

    public enum Permission: Equatable, Sendable {
        case granted, denied, undetermined
    }

    public static func decide(mic: Permission, speech: Permission, onDevice: Bool) -> StokerListen {
        guard onDevice else {
            return .refuse("Speech on this iPhone needs the network. The stoker only listens on the device.")
        }
        if mic == .denied || speech == .denied {
            return .settings("Allow the microphone and speech in Settings to talk to the stoker.")
        }
        if mic == .undetermined || speech == .undetermined { return .ask }
        return .listen
    }
}

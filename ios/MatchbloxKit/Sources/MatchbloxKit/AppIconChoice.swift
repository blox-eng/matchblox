/// One colour set of the mark, as the app's icon (DESIGN.md §3). `all` is
/// generated from internal/mark, with the asset catalog's icons.
public struct AppIconChoice: Equatable, Hashable, Sendable, Identifiable {
    public let slug: String
    public let name: String

    public var id: String { slug }

    /// The alternate icon's name for `setAlternateIconName`; nil for the app's own icon.
    public var iconName: String? { self == Self.all[0] ? nil : "AppIcon-" + slug }

    /// The asset catalog image that shows the icon in the picker.
    public var preview: String { "icon-" + slug }

    /// The choice behind the app's `alternateIconName`; an unknown name is the app's own icon.
    public static func current(_ alternateIconName: String?) -> AppIconChoice {
        all.first { $0.iconName == alternateIconName } ?? all[0]
    }
}

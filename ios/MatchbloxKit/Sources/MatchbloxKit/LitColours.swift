/// The lit diff tokens of DESIGN.md §2.3 "Diff", as 0xRRGGBB: new code burns, old code is ash,
/// the code itself is in cool tones. The one place Pocket writes a diff colour; Go's is
/// `litColours` in `internal/app/theme.go`. A changed word in new code is bold, in old code
/// struck.
public struct LitColours: Equatable, Sendable {
    public let emberRow: UInt32
    public let emberGutter: UInt32
    public let emberNum: UInt32
    public let emberSign: UInt32
    public let emberWash: UInt32
    public let emberWord: UInt32
    public let ashRow: UInt32
    public let ashGutter: UInt32
    public let ashNum: UInt32
    public let ashSign: UInt32
    public let ashText: UInt32
    public let ashWash: UInt32
    public let ashWord: UInt32
    public let hunkRow: UInt32
    public let hunk: UInt32
    public let syntaxKeyword: UInt32
    public let syntaxString: UInt32
    public let syntaxFunction: UInt32
    public let syntaxComment: UInt32

    public static let dark = LitColours(
        emberRow: 0x22180D, emberGutter: 0x2B1E0F, emberNum: 0xB98F44, emberSign: 0xF5A54A, emberWash: 0x5A3510, emberWord: 0xFFD27A,
        ashRow: 0x17171A, ashGutter: 0x1D1D21, ashNum: 0x8A8C96, ashSign: 0x8E96A8, ashText: 0x8C8A88, ashWash: 0x2C2D33, ashWord: 0x9A9CA6,
        hunkRow: 0x161A22, hunk: 0x8E96A8,
        syntaxKeyword: 0xA9B6CC, syntaxString: 0xB9C79E, syntaxFunction: 0xF2EADB, syntaxComment: 0x9A907F
    )

    public static let light = LitColours(
        emberRow: 0xFBEBD3, emberGutter: 0xF5DFBE, emberNum: 0x7A5418, emberSign: 0xA0500C, emberWash: 0xF3CB8E, emberWord: 0x5C2E00,
        ashRow: 0xEDEBE6, ashGutter: 0xE4E2DC, ashNum: 0x5F5E66, ashSign: 0x5C6270, ashText: 0x6A6661, ashWash: 0xDAD8D2, ashWord: 0x57565E,
        hunkRow: 0xE7EAF0, hunk: 0x4F5870,
        syntaxKeyword: 0x3E5478, syntaxString: 0x4D6233, syntaxFunction: 0x2B2418, syntaxComment: 0x6E6455
    )
}

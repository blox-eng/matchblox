/// Resets the scroll region (`ESC [ r`) before each full redraw of the console (`ESC [ 2 J`).
///
/// The console sets a region only around one scroll, and ends it with the rows it knows
/// (`ESC [ 1 ; 25 r`). Bytes it wrote before it heard of a resize reach the resized terminal
/// after it, and leave a region that ends above the new bottom. The console then draws the
/// whole screen again, but erasing the screen keeps the region: that frame's line feeds would
/// scroll only the top rows, and the rows it does not draw again stay stale.
/// Every other byte passes through unchanged and in order. Bytes that may start a clear wait
/// for the next read.
public struct RedrawMargins: Sendable {
    private static let clear = Array("\u{1b}[2J".utf8)
    private static let reset = Array("\u{1b}[r".utf8)

    private var held: [UInt8] = []

    public init() {}

    public mutating func feed(_ bytes: ArraySlice<UInt8>) -> [UInt8] {
        if held.isEmpty && !bytes.contains(Self.clear[0]) {
            return Array(bytes)
        }
        var pass: [UInt8] = []
        pass.reserveCapacity(bytes.count + held.count + Self.reset.count)
        for byte in bytes {
            consume(byte, into: &pass)
        }
        return pass
    }

    private mutating func consume(_ byte: UInt8, into pass: inout [UInt8]) {
        if byte == Self.clear[held.count] {
            held.append(byte)
            if held.count == Self.clear.count {
                pass += Self.reset + held
                held = []
            }
            return
        }
        // No clear: what was held passes, and this byte may start one.
        pass += held
        held = []
        if byte == Self.clear[0] { held = [byte] } else { pass.append(byte) }
    }
}

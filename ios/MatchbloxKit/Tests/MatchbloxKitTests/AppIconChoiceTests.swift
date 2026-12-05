import XCTest
@testable import MatchbloxKit

final class AppIconChoiceTests: XCTestCase {
    func testThePickerListsEverySetWithTheMarkFirst() {
        XCTAssertEqual(AppIconChoice.all.count, 16)
        let first = AppIconChoice.all[0]
        XCTAssertEqual(first.name, "Four red")
        XCTAssertNil(first.iconName, "the mark is the app's own icon, not an alternate")
        XCTAssertEqual(Set(AppIconChoice.all.map(\.slug)).count, 16)
        XCTAssertEqual(Set(AppIconChoice.all.map(\.name)).count, 16)
    }

    func testAnAlternateIsNamedForItsAppIconSet() {
        let sea = AppIconChoice.all.first { $0.slug == "sea" }
        XCTAssertEqual(sea?.iconName, "AppIcon-sea")
        XCTAssertEqual(sea?.preview, "icon-sea")
        XCTAssertEqual(AppIconChoice.all[0].preview, "icon-four-red")
        XCTAssertEqual(AppIconChoice.all.first { $0.slug == "one-dark" }?.name, "Three red, one dark")
    }

    func testTheCurrentIconIsFoundByItsName() {
        XCTAssertEqual(AppIconChoice.current(nil), AppIconChoice.all[0])
        XCTAssertEqual(AppIconChoice.current("AppIcon-ember").slug, "ember")
        XCTAssertEqual(AppIconChoice.current("AppIcon-gone"), AppIconChoice.all[0])
    }
}

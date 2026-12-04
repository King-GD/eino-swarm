import XCTest

final class BindFlowTests: XCTestCase {
  func testManualQuietReportKeepsResultAfterReopen() {
    let app = XCUIApplication()
    app.launch()
    let back = app.buttons["Back"].firstMatch
    XCTAssertTrue(back.waitForExistence(timeout: 10))
    back.tap()
    let wait = app.buttons.matching(NSPredicate(format: "label CONTAINS %@", "Watch the nightly export")).firstMatch
    XCTAssertTrue(wait.waitForExistence(timeout: 5))
    wait.tap()

    let last = app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH %@", "Last check")).firstMatch
    let next = app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH %@", "Next check")).firstMatch
    let finding = app.staticTexts["Earlier finding."]
    let result = app.staticTexts["The latest check completed successfully."]
    XCTAssertTrue(next.waitForExistence(timeout: 5))
    XCTAssertFalse(last.exists)
    XCTAssertTrue(finding.exists)
    app.buttons["Run now"].tap()
    XCTAssertTrue(result.waitForExistence(timeout: 5))
    XCTAssertTrue(last.waitForExistence(timeout: 5))
    XCTAssertTrue(next.exists)
    XCTAssertTrue(finding.exists)
    XCTAssertTrue(result.exists)
    back.tap()
    XCTAssertTrue(wait.waitForExistence(timeout: 5))
    wait.tap()
    XCTAssertTrue(last.waitForExistence(timeout: 5))
    XCTAssertTrue(result.exists)
    XCTAssertTrue(finding.exists)
    let screenshot = XCTAttachment(screenshot: app.screenshot())
    screenshot.name = "Manual check result after reopening"
    screenshot.lifetime = .keepAlways
    add(screenshot)
  }
}

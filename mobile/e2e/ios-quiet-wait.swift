import XCTest

final class BindFlowTests: XCTestCase {
  func testQuietCheckUpdatesWaitAndKeepsEarlierFinding() {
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
    XCTAssertTrue(next.waitForExistence(timeout: 5))
    XCTAssertFalse(last.exists)
    XCTAssertTrue(finding.exists)
    let runs = app.staticTexts.matching(identifier: "Scheduled check.")
    let notices = runs.count

    app.buttons["Run now"].tap()
    XCTAssertTrue(last.waitForExistence(timeout: 5))
    XCTAssertTrue(next.exists)
    XCTAssertTrue(finding.exists)
    XCTAssertEqual(runs.count, notices)
    let screenshot = XCTAttachment(screenshot: app.screenshot())
    screenshot.name = "Quiet check still waiting"
    screenshot.lifetime = .keepAlways
    add(screenshot)
  }
}

import XCTest

// Packaged offline fixture with /?mock=1&tick=0&history=failed-turn-retry.
final class BindFlowTests: XCTestCase {
  func testRetryContinuesTheFailedPairedTurn() {
    continueAfterFailure = false
    let app = XCUIApplication()
    app.launch()
    let back = app.buttons["Back"].firstMatch
    XCTAssertTrue(back.waitForExistence(timeout: 15))
    back.tap()
    let thread = app.buttons.matching(NSPredicate(format: "label CONTAINS 'Sweep the unused exports'")).firstMatch
    XCTAssertTrue(thread.waitForExistence(timeout: 8))
    thread.tap()

    let failure = app.staticTexts["The model connection closed."]
    let retry = app.buttons["Retry"]
    XCTAssertTrue(failure.waitForExistence(timeout: 8))
    XCTAssertTrue(retry.isHittable)
    XCTAssertEqual(app.buttons.matching(identifier: "Retry").count, 1)
    record(app, "failed-turn")

    retry.tap()
    let result = app.staticTexts["The observation is confirmed."]
    XCTAssertTrue(result.waitForExistence(timeout: 8))
    XCTAssertFalse(retry.exists)
    XCTAssertFalse(failure.exists)
    XCTAssertEqual(app.staticTexts.matching(identifier: "Verify the latest observation.").count, 1)
    XCTAssertTrue(app.staticTexts["The inspection result was saved."].exists)
    record(app, "continued-turn")

    back.tap()
    thread.tap()
    XCTAssertTrue(result.waitForExistence(timeout: 8))
    XCTAssertFalse(failure.exists)
    XCTAssertFalse(retry.exists)
  }

  private func record(_ app: XCUIApplication, _ phase: String) {
    let shot = XCTAttachment(screenshot: app.screenshot())
    shot.name = phase
    shot.lifetime = .keepAlways
    add(shot)
  }
}

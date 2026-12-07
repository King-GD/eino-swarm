import XCTest

final class BindFlowTests: XCTestCase {
  func testForegroundSurvivesBrokenPipe() {
    continueAfterFailure = false
    let app = XCUIApplication()
    app.launch()
    XCTAssertTrue(app.webViews.firstMatch.waitForExistence(timeout: 15))

    XCUIDevice.shared.press(.home)
    XCTAssertTrue(app.wait(for: .runningBackground, timeout: 5)
      || app.wait(for: .runningBackgroundSuspended, timeout: 5))
    app.activate()

    // activate() can relaunch a dead process. Require the original foreground
    // callback to finish the real write and publish its result in the WebView.
    XCTAssertTrue(app.staticTexts["Foreground write returned EPIPE"].waitForExistence(timeout: 10))
    XCTAssertEqual(app.state, .runningForeground)
    let reached = XCTAttachment(screenshot: app.screenshot())
    reached.name = "iOS foreground after EPIPE"
    reached.lifetime = .keepAlways
    add(reached)
  }
}

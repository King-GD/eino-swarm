import XCTest

final class BindFlowTests: XCTestCase {
  func testThinkingOffRequiresAChoiceAfterTheRouteChanges() {
    continueAfterFailure = false
    let app = XCUIApplication()
    app.launch()

    let message = app.textViews["Message"].firstMatch
    XCTAssertTrue(message.waitForExistence(timeout: 20))
    message.tap()
    let draft = "Keep this draft."
    message.typeText(draft)
    let thinking = control("Thinking level", in: app)
    XCTAssertTrue(thinking.waitForExistence(timeout: 8))
    thinking.tap()
    let off = control("Thinking off", in: app)
    XCTAssertTrue(off.waitForExistence(timeout: 5))
    off.tap()

    let model = control("Model", in: app)
    XCTAssertTrue(model.waitForExistence(timeout: 5))
    model.tap()
    let refresh = app.buttons["Refresh models"]
    XCTAssertTrue(refresh.waitForExistence(timeout: 5))
    refresh.tap()
    let close = app.buttons["Close"]
    XCTAssertTrue(close.waitForExistence(timeout: 5))
    close.tap()

    let notice = "Thinking off is unavailable for this model. Choose a different thinking level or model."
    XCTAssertTrue(app.staticTexts[notice].waitForExistence(timeout: 8))
    XCTAssertEqual(message.value as? String, draft)
    let send = app.buttons.matching(NSPredicate(format: "label IN %@", ["Send", "Follow-up"])).firstMatch
    XCTAssertTrue(send.exists)
    XCTAssertFalse(send.isEnabled)
    capture("stale-thinking-effort", in: app)

    thinking.tap()
    let low = control("Low thinking", in: app)
    XCTAssertTrue(low.waitForExistence(timeout: 5))
    XCTAssertFalse(off.exists)
    capture("supported-thinking-efforts", in: app)
    low.tap()
    XCTAssertTrue(send.isEnabled)
    XCTAssertEqual(message.value as? String, draft)
  }

  private func control(_ label: String, in app: XCUIApplication) -> XCUIElement {
    app.descendants(matching: .any).matching(NSPredicate(format: "label == %@", label)).firstMatch
  }

  private func capture(_ name: String, in app: XCUIApplication) {
    let attachment = XCTAttachment(screenshot: app.screenshot())
    attachment.name = name
    attachment.lifetime = .keepAlways
    add(attachment)
  }
}

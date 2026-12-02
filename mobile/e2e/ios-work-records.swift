import XCTest

// Run in the disposable ios-layout fixture with /?mock=1&tick=0&graph=on.
final class BindFlowTests: XCTestCase {
  func testWorkRecordsScopeAndActions() throws {
    continueAfterFailure = false
    let app = XCUIApplication()
    app.launch()

    let back = app.buttons["Back"].firstMatch
    XCTAssertTrue(back.waitForExistence(timeout: 20))
    back.tap()
    let task = app.buttons["Open Sweep the unused exports"].firstMatch
    XCTAssertTrue(task.waitForExistence(timeout: 8))
    task.tap()

    let workRecords = app.buttons["Work records"].firstMatch
    XCTAssertTrue(workRecords.waitForExistence(timeout: 8) && workRecords.isHittable)
    workRecords.tap()

    let scope = app.webViews.firstMatch.descendants(matching: .any).matching(identifier: "Graph scope")
    let select = scope.firstMatch
    // The dialog trigger and pressed to-dos have distinct WKWebView AX roles.
    let replay = app.otherElements["Replay into the graph"].firstMatch
    let enrich = app.buttons["Enrich from text"].firstMatch
    let existing = todo(app, "Identify the organisation")
    XCTAssertTrue(existing.waitForExistence(timeout: 8))
    XCTAssertEqual(scope.count, 1)
    XCTAssertEqual(select.value as? String, "Current task")
    XCTAssertTrue(select.isHittable && replay.isHittable && replay.isEnabled && enrich.isHittable && enrich.isEnabled)
    record(app, "work-records-current-task")

    replay.tap()
    let confirm = app.staticTexts["This graph already has records"].firstMatch
    let keep = app.buttons["Write on the current graph"].firstMatch
    let clear = app.buttons["Clear, then write"].firstMatch
    XCTAssertTrue(confirm.waitForExistence(timeout: 5))
    XCTAssertTrue(keep.isHittable && clear.isHittable)
    record(app, "work-records-replay-confirmation")
    keep.tap()
    XCTAssertTrue(todo(app, "Replay completed").waitForExistence(timeout: 10))
    XCTAssertTrue(existing.exists, "Replay on the current graph must preserve its saved to-dos")

    let ready = XCTNSPredicateExpectation(predicate: NSPredicate { _, _ in enrich.isHittable && enrich.isEnabled }, object: app)
    XCTAssertEqual(XCTWaiter.wait(for: [ready], timeout: 5), .completed)
    enrich.tap()
    XCTAssertTrue(todo(app, "Semantic enrichment completed").waitForExistence(timeout: 10))
    XCTAssertTrue(existing.exists)

    XCTAssertTrue(select.isHittable)
    select.tap()
    let wheel = app.pickerWheels.firstMatch
    if wheel.waitForExistence(timeout: 1) {
      wheel.adjust(toPickerWheelValue: "Project graph")
      record(app, "work-records-scope-options")
      let done = app.toolbars.buttons.matching(NSPredicate(format: "label IN %@", ["Done", "selected"])).firstMatch
      XCTAssertTrue(done.exists && done.isHittable)
      done.tap()
    } else {
      let project = app.descendants(matching: .any).matching(identifier: "Project graph").firstMatch
      XCTAssertTrue(project.waitForExistence(timeout: 5) && project.isHittable)
      record(app, "work-records-scope-options")
      project.tap()
    }
    XCTAssertTrue(app.staticTexts["0 subjects · 0 links"].firstMatch.waitForExistence(timeout: 8))
    XCTAssertEqual(select.value as? String, "Project graph")
    XCTAssertFalse(replay.exists || enrich.exists)
    record(app, "work-records-project-graph")
  }

  override func tearDownWithError() throws {
    let app = XCUIApplication()
    if (testRun?.failureCount ?? 0) > 0 { record(app, "work-records-native-failure") }
    app.terminate()
    XCTAssertTrue(app.wait(for: .notRunning, timeout: 5))
  }

  private func todo(_ app: XCUIApplication, _ title: String) -> XCUIElement {
    app.switches.matching(NSPredicate(format: "label BEGINSWITH %@", title + " ")).firstMatch
  }

  private func record(_ app: XCUIApplication, _ name: String) {
    let screenshot = XCTAttachment(screenshot: app.screenshot())
    screenshot.name = name
    screenshot.lifetime = .keepAlways
    add(screenshot)
    let tree = XCTAttachment(string: app.debugDescription)
    tree.name = name + "-accessibility"
    tree.lifetime = .keepAlways
    add(tree)
  }
}

import Foundation
import XCTest

// Run on iPhone 17 with scripts/ios-layout-fixture.py. The fixture copies the
// packaged app and enables the existing offline walkthrough; shipping assets
// and the user's installed app are never edited.
final class BindFlowTests: XCTestCase {
  func testPCTimeoutsSaveReopenAfterNumericKeyboard() throws {
    let app = XCUIApplication()
    app.launch()
    let back = app.buttons["Back"].firstMatch
    XCTAssertTrue(back.waitForExistence(timeout: 15))
    back.tap()
    app.buttons["Menu"].firstMatch.tap()
    recordAgentPage(app, name: "pc-timeouts-menu-entry")
    app.menuItems["PC timeouts"].firstMatch.tap()
    let agent = app.textFields["Sub-agent lifetime (seconds)"].firstMatch
    XCTAssertTrue(agent.waitForExistence(timeout: 8))
    XCTAssertEqual(agent.value as? String, "600", "an explicitly configured lifetime must not be silently replaced by the new default")
    recordAgentPage(app, name: "pc-timeouts-loaded-existing-values")
    agent.tap()
    XCTAssertTrue(app.keyboards.firstMatch.waitForExistence(timeout: 5))
    // Focus moves the sheet above the keyboard. Resolve the field's new frame
    // before placing the caret after its digits and deleting the old value.
    agent.coordinate(withNormalizedOffset: CGVector(dx: 0.9, dy: 0.5)).tap()
    app.typeText(String(repeating: XCUIKeyboardKey.delete.rawValue, count: 3))
    guard agent.value as? String == "" else {
      recordAgentPage(app, name: "pc-timeouts-number-clear-failed")
      XCTFail("clear the actual configured number before entering its replacement")
      return
    }
    app.typeText("3600")
    guard agent.value as? String == "3600" else {
      recordAgentPage(app, name: "pc-timeouts-number-replacement-failed")
      XCTFail("the actual numeric value must be replaced before Save")
      return
    }
    recordAgentPage(app, name: "pc-timeouts-number-keyboard-focused")
    let done = app.toolbars.buttons.allElementsBoundByIndex.last
    XCTAssertNotNil(done, "the packaged numeric input must expose its keyboard dismissal accessory")
    done?.tap()
    XCTAssertTrue(app.keyboards.firstMatch.waitForNonExistence(timeout: 5))
    let close = try XCTUnwrap(app.buttons.matching(identifier: "Close").allElementsBoundByIndex.last)
    let save = app.buttons["Save PC timeouts"].firstMatch
    XCTAssertTrue(close.isHittable, "number entry must not zoom Close off the iPhone")
    XCTAssertTrue(save.isHittable, "Save must remain visible after keyboard dismissal")
    XCTAssertGreaterThanOrEqual(save.frame.minX, app.frame.minX)
    XCTAssertLessThanOrEqual(save.frame.maxX, app.frame.maxX)
    recordAgentPage(app, name: "pc-timeouts-keyboard-dismissed-controls")
    save.tap()
    XCTAssertTrue(app.staticTexts["PC timeouts saved."].waitForExistence(timeout: 8))
    close.tap()
    app.buttons["Menu"].firstMatch.tap()
    recordAgentPage(app, name: "pc-timeouts-menu-entry")
    app.menuItems["PC timeouts"].firstMatch.tap()
    XCTAssertTrue(agent.waitForExistence(timeout: 8))
    XCTAssertEqual(agent.value as? String, "3600", "reopening must read the value saved on this offline PC")
    XCTAssertEqual(app.textFields["First byte (seconds) · Walkthrough"].firstMatch.value as? String, "30")
    recordAgentPage(app, name: "pc-timeouts-saved-reopened")
    try XCTUnwrap(app.buttons.matching(identifier: "Close").allElementsBoundByIndex.last).tap()
    XCTAssertTrue(app.buttons["Menu"].firstMatch.exists)
  }

  func testPCTimeoutsLegacyHostFeedbackStaysLocal() throws {
    let app = XCUIApplication()
    app.launch()
    let back = app.buttons["Back"].firstMatch
    XCTAssertTrue(back.waitForExistence(timeout: 15), "requires timeouts=legacy")
    back.tap()
    app.buttons["Menu"].firstMatch.tap()
    recordAgentPage(app, name: "pc-timeouts-menu-entry")
    app.menuItems["PC timeouts"].firstMatch.tap()
    let error = app.staticTexts["Update the PC app to edit its timeouts."].firstMatch
    XCTAssertTrue(error.waitForExistence(timeout: 8))
    XCTAssertFalse(app.textFields["Sub-agent lifetime (seconds)"].exists)
    XCTAssertFalse(app.buttons["Save PC timeouts"].firstMatch.isEnabled)
    recordAgentPage(app, name: "pc-timeouts-legacy-local-feedback")
    try XCTUnwrap(app.buttons.matching(identifier: "Close").allElementsBoundByIndex.last).tap()
    XCTAssertTrue(error.waitForNonExistence(timeout: 5))
    XCTAssertTrue(app.buttons["Menu"].firstMatch.exists)
    recordAgentPage(app, name: "pc-timeouts-legacy-inbox-usable")
  }

  func testModelRefreshReplacesNamesAndKeepsExplicitSelection() throws {
    let app = XCUIApplication()
    app.launch()
    focusMessage(app)
    let model = composerPickerControl(app, label: "Model")
    XCTAssertTrue(model.waitForExistence(timeout: 15), "requires the default offline catalog fixture")
    model.tap()
    let oldChoice = app.otherElements["scripted"].firstMatch
    XCTAssertTrue(oldChoice.waitForExistence(timeout: 5))
    oldChoice.tap()
    focusMessage(app)
    model.tap()
    let refresh = app.buttons["Refresh models"].firstMatch
    XCTAssertTrue(refresh.waitForExistence(timeout: 5))
    XCTAssertTrue(refresh.isHittable)
    recordAgentPage(app, name: "model-refresh-before")
    refresh.tap()
    let freshChoice = app.otherElements["scripted-next"].firstMatch
    XCTAssertTrue(freshChoice.waitForExistence(timeout: 8), "the packaged app must paint the newly discovered name")
    XCTAssertFalse(oldChoice.exists, "the removed model must leave the picker")
    XCTAssertEqual(freshChoice.value as? String, "0", "the new name must remain unselected rather than silently tuning this conversation")
    recordAgentPage(app, name: "model-refresh-fresh-catalog")
    app.buttons["Close"].firstMatch.tap()
    focusMessage(app)
    XCTAssertTrue(model.exists)
    XCTAssertTrue(app.textViews["Message"].exists)
    let selectedModel = XCTAttachment(string: model.debugDescription + "\nlabel=" + model.label + "\nvalue=" + String(describing: model.value))
    selectedModel.name = "model-refresh-retained-button-accessibility"
    selectedModel.lifetime = .keepAlways
    add(selectedModel)
    recordAgentPage(app, name: "model-refresh-selection-retained")
  }

  func testModelRefreshFailureKeepsChoicesAndCanRetryLocally() throws {
    let app = XCUIApplication()
    app.launch()
    focusMessage(app)
    let model = composerPickerControl(app, label: "Model")
    XCTAssertTrue(model.waitForExistence(timeout: 15), "requires catalog=retry")
    model.tap()
    let refresh = app.buttons["Refresh models"].firstMatch
    XCTAssertTrue(refresh.waitForExistence(timeout: 5))
    refresh.tap()
    let error = app.staticTexts["Could not refresh models. Try again."].firstMatch
    XCTAssertTrue(error.waitForExistence(timeout: 8))
    XCTAssertTrue(app.otherElements["scripted"].firstMatch.exists, "a failed provider discovery must retain the old list")
    XCTAssertTrue(refresh.isEnabled)
    recordAgentPage(app, name: "model-refresh-local-failure")
    refresh.tap()
    XCTAssertTrue(app.otherElements["scripted-next"].firstMatch.waitForExistence(timeout: 8))
    XCTAssertFalse(error.exists)
    recordAgentPage(app, name: "model-refresh-local-retry")
  }

  func testModelRefreshLegacyHostFeedbackDoesNotBlockConversation() throws {
    let app = XCUIApplication()
    app.launch()
    focusMessage(app)
    let model = composerPickerControl(app, label: "Model")
    XCTAssertTrue(model.waitForExistence(timeout: 15), "requires catalog=legacy")
    model.tap()
    let refresh = app.buttons["Refresh models"].firstMatch
    XCTAssertTrue(refresh.waitForExistence(timeout: 5))
    refresh.tap()
    let error = app.staticTexts["Update the PC app to refresh its models."].firstMatch
    XCTAssertTrue(error.waitForExistence(timeout: 8))
    XCTAssertTrue(app.otherElements["scripted"].firstMatch.exists)
    recordAgentPage(app, name: "model-refresh-legacy-local-feedback")
    app.buttons["Close"].firstMatch.tap()
    XCTAssertTrue(error.waitForNonExistence(timeout: 5), "optional old-host feedback belongs only to the picker")
    let message = app.textViews["Message"].firstMatch
    XCTAssertTrue(message.exists)
    XCTAssertTrue(message.isEnabled)
    recordAgentPage(app, name: "model-refresh-legacy-conversation-usable")
  }

  func testUnreadCompletionPersistsUntilExplicitVisit() throws {
    let app = XCUIApplication()
    app.launch()
    let back = app.buttons.matching(NSPredicate(format: "label IN %@", ["Back", "返回"])).firstMatch
    XCTAssertTrue(back.waitForExistence(timeout: 12), "requires history=unread-completion")
    let chinese = back.label == "返回"
    let stop = app.buttons.matching(NSPredicate(format: "label IN %@", ["Stop", "停止"])).firstMatch
    XCTAssertTrue(stop.waitForExistence(timeout: 5), "the walkthrough initially resumes its running task")
    recordAgentPage(app, name: "completion-auto-resume-live")
    back.tap()
    let heading = app.staticTexts.matching(NSPredicate(format: "label ==[c] %@", chinese ? "已完成未读" : "Completed unread")).firstMatch
    XCTAssertTrue(heading.waitForExistence(timeout: 8), "automatic live-task recovery must preserve the other completed task")
    let thread = app.buttons.matching(NSPredicate(format: "label CONTAINS 'Sweep the unused exports'")).firstMatch
    XCTAssertTrue(thread.waitForExistence(timeout: 5))
    XCTAssertTrue(thread.isHittable, "completed unread attention must remain at the top above project folders")
    recordAgentPage(app, name: "completion-unread-inbox")
    thread.tap()
    let message = app.textViews.matching(NSPredicate(format: "label IN %@", ["Message", "消息"])).firstMatch
    XCTAssertTrue(message.waitForExistence(timeout: 8), "the explicit visit must reach the packaged conversation UI")
    XCTAssertFalse(app.buttons.matching(NSPredicate(format: "label IN %@", ["Stop", "停止"])).firstMatch.exists)
    recordAgentPage(app, name: "completion-explicit-detail")
    back.tap()
    XCTAssertTrue(heading.waitForNonExistence(timeout: 8), "successful explicit reading must clear the completion attention")
    recordAgentPage(app, name: "completion-read-inbox")
  }

  func testUnreadCompletionPagesContinueAfterReadingTheCursorAnchor() throws {
    let app = XCUIApplication()
    app.launch()
    let back = app.buttons["Back"].firstMatch
    XCTAssertTrue(back.waitForExistence(timeout: 12), "requires history=unread-completion-pages")
    back.tap()
    let heading = app.staticTexts.matching(NSPredicate(format: "label ==[c] %@", "Completed unread")).firstMatch
    XCTAssertTrue(heading.waitForExistence(timeout: 8))
    XCTAssertTrue(app.buttons["Open Completed task 2"].exists)
    let anchorRows = app.buttons.matching(identifier: "Open Completed task 5")
    let lastRows = app.buttons.matching(identifier: "Open Completed task 7")
    let anchorOrdinaryCount = anchorRows.count
    let lastOrdinaryCount = lastRows.count
    recordAgentPage(app, name: "completion-page-one")
    app.buttons["More"].firstMatch.tap()
    let anchor = anchorRows.firstMatch
    XCTAssertTrue(waitForButtonCount(anchorRows, anchorOrdinaryCount + 1), "More must append the completion row above its ordinary entry")
    sleep(3)
    XCTAssertEqual(anchorRows.count, anchorOrdinaryCount + 1, "a first-page poll must retain loaded completion rows")
    if !anchor.isHittable { app.swipeUp() }
    recordAgentPage(app, name: "completion-page-two-after-poll")
    anchor.tap()
    XCTAssertTrue(app.textViews["Message"].waitForExistence(timeout: 8))
    recordAgentPage(app, name: "completion-page-anchor-detail")
    back.tap()
    XCTAssertTrue(waitForButtonCount(anchorRows, anchorOrdinaryCount), "only the explicitly read attention entry disappears; its ordinary conversation remains")
    app.buttons["More"].firstMatch.tap()
    XCTAssertTrue(waitForButtonCount(lastRows, lastOrdinaryCount + 1), "an already-read cursor anchor must not hide the last completion page")
    XCTAssertTrue(heading.exists, "other completions must remain unread")
    XCTAssertTrue(app.buttons["Open Completed task 6"].exists)
    recordAgentPage(app, name: "completion-page-final-after-anchor-read")
  }

  private func waitForButtonCount(_ query: XCUIElementQuery, _ count: Int) -> Bool {
    let reached = XCTNSPredicateExpectation(predicate: NSPredicate { _, _ in query.count == count }, object: nil)
    return XCTWaiter.wait(for: [reached], timeout: 8) == .completed
  }

  func testRightSwipeReturnsThroughAgentPages() throws {
    let app = XCUIApplication()
    app.launch()
    let agents = app.buttons["Agents (3)"]
    XCTAssertTrue(agents.waitForExistence(timeout: 20), "requires history=streamed-agents")
    agents.tap()
    let group = app.staticTexts["Active (3)"]
    XCTAssertTrue(group.waitForExistence(timeout: 8))
    let worker = app.buttons.matching(NSPredicate(format: "label CONTAINS 'worker-1'")).firstMatch
    XCTAssertTrue(worker.isHittable)
    worker.tap()
    XCTAssertTrue(app.staticTexts["Worker evidence"].waitForExistence(timeout: 8))
    recordAgentPage(app, name: "edge-back-worker-before")

    centerBack(app)
    let workerReturned = group.waitForExistence(timeout: 5)
    recordAgentPage(app, name: "edge-back-worker-to-roster")
    XCTAssertTrue(workerReturned, "one swipe from the center to the right edge must return from worker to the Agents list")
    guard workerReturned else { return }
    XCTAssertFalse(app.staticTexts["Worker evidence"].exists)
    assertNoManagerHistory(app)

    nearEdgeBack(app)
    XCTAssertTrue(agents.waitForExistence(timeout: 5), "one swipe from Agents must return to the manager, not skip to the inbox")
    XCTAssertTrue(app.textViews["Message"].exists)
    recordAgentPage(app, name: "edge-back-roster-to-manager")

    leftEdgeBack(app)
    let inboxThread = app.buttons.matching(NSPredicate(format: "label CONTAINS 'Trim the layout pass'")).firstMatch
    XCTAssertTrue(inboxThread.waitForExistence(timeout: 5), "the next swipe must return to the inbox")
    XCTAssertFalse(app.buttons["Back"].exists)
    recordAgentPage(app, name: "edge-back-manager-to-inbox")
    centerBack(app)
    XCTAssertTrue(inboxThread.isHittable, "a root swipe must leave the inbox open")
    XCTAssertFalse(app.buttons["Back"].exists)
    recordAgentPage(app, name: "edge-back-inbox-root-unchanged")
  }

  func testCenterSwipeDismissesModelPickerBeforeThread() throws {
    let app = XCUIApplication()
    app.launch()
    let agents = app.buttons["Agents (3)"]
    XCTAssertTrue(agents.waitForExistence(timeout: 20))
    focusMessage(app)
    let model = composerPickerControl(app, label: "Model")
    XCTAssertTrue(model.waitForExistence(timeout: 8))
    model.tap()
    let close = app.buttons["Close"].firstMatch
    XCTAssertTrue(close.waitForExistence(timeout: 5))
    recordAgentPage(app, name: "edge-back-model-picker-before")
    centerBack(app, y: 0.8)
    XCTAssertTrue(close.waitForNonExistence(timeout: 5), "the dynamically installed model-picker hook must own the first swipe")
    XCTAssertTrue(agents.exists, "dismissing the model picker must preserve the conversation")
    XCTAssertTrue(app.textViews["Message"].exists)
    recordAgentPage(app, name: "edge-back-model-picker-dismissed")
    leftEdgeBack(app)
    let inboxThread = app.buttons.matching(NSPredicate(format: "label CONTAINS 'Trim the layout pass'")).firstMatch
    XCTAssertTrue(inboxThread.waitForExistence(timeout: 5), "the restored conversation hook must own the next swipe")
    recordAgentPage(app, name: "edge-back-after-model-picker-to-inbox")
  }

  func testRightSwipeIgnoresShortVerticalAndUncommittedMotion() throws {
    let app = XCUIApplication()
    app.launch()
    let agents = app.buttons["Agents (3)"]
    XCTAssertTrue(agents.waitForExistence(timeout: 20))
    agents.tap()
    let group = app.staticTexts["Active (3)"]
    XCTAssertTrue(group.waitForExistence(timeout: 8))
    for (name, start, end) in [
      ("short", CGVector(dx: 0.01, dy: 0.45), CGVector(dx: 0.09, dy: 0.45)),
      ("vertical", CGVector(dx: 0.01, dy: 0.4), CGVector(dx: 0.01, dy: 0.7)),
      ("center-stops-early", CGVector(dx: 0.4, dy: 0.6), CGVector(dx: 0.8, dy: 0.6)),
      ("center-diagonal", CGVector(dx: 0.5, dy: 0.35), CGVector(dx: 0.97, dy: 0.7)),
      ("right-edge-left", CGVector(dx: 0.99, dy: 0.6), CGVector(dx: 0.2, dy: 0.6)),
    ] {
      app.coordinate(withNormalizedOffset: start).press(forDuration: 0.05,
        thenDragTo: app.coordinate(withNormalizedOffset: end))
      XCTAssertTrue(group.exists, "\(name) motion must not navigate")
      XCTAssertFalse(agents.exists, "\(name) motion must not leave the Agents page")
      recordAgentPage(app, name: "edge-back-ignored-" + name)
    }
    leftEdgeBack(app)
    XCTAssertTrue(agents.waitForExistence(timeout: 5), "a subsequent committed edge swipe must still work")
    recordAgentPage(app, name: "edge-back-valid-after-ignored-motion")
  }

  private func centerBack(_ app: XCUIApplication, y: CGFloat = 0.45) {
    let start = app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: y))
    let end = app.coordinate(withNormalizedOffset: CGVector(dx: 0.97, dy: y))
    start.press(forDuration: 0.05, thenDragTo: end)
  }

  private func leftEdgeBack(_ app: XCUIApplication) {
    let start = app.coordinate(withNormalizedOffset: CGVector(dx: 0.01, dy: 0.45))
    let end = app.coordinate(withNormalizedOffset: CGVector(dx: 0.75, dy: 0.45))
    start.press(forDuration: 0.05, thenDragTo: end)
  }

  private func nearEdgeBack(_ app: XCUIApplication) {
    let topLeft = app.coordinate(withNormalizedOffset: .zero)
    let start = topLeft.withOffset(CGVector(dx: 30, dy: app.frame.height * 0.45))
    let end = start.withOffset(CGVector(dx: 66, dy: 0))
    start.press(forDuration: 0.01, thenDragTo: end, withVelocity: .fast, thenHoldForDuration: 0)
  }

  func testModelResponseErrorIsLocalizedWithoutToolBlame() throws {
    let app = XCUIApplication()
    app.launch()
    let back = app.buttons.matching(NSPredicate(format: "label IN %@", ["Back", "返回"])).firstMatch
    XCTAssertTrue(back.waitForExistence(timeout: 12))
    let chinese = back.label == "返回"
    let expected = chinese ? "模型服务返回的响应无法解析。" : "the model service returned a response that could not be decoded"
    let retry = chinese ? "模型服务返回的响应无法解析，正在重试。" : "The model service returned a response that could not be decoded. Retrying."
    back.tap()
    let thread = app.buttons.matching(NSPredicate(format: "label CONTAINS 'Sweep the unused exports'")).firstMatch
    XCTAssertTrue(thread.waitForExistence(timeout: 8))
    for phase in ["first-open", "reopened"] {
      thread.tap()
      let error = app.staticTexts[expected]
      XCTAssertTrue(error.waitForExistence(timeout: 8), "requires history=model-response-error; model-response decoding is independent of tool arguments")
      XCTAssertEqual(error.label, expected)
      let retries = app.staticTexts.matching(NSPredicate(format: "label == %@", retry))
      XCTAssertEqual(retries.count, 2, "both bounded model-response retries must remain visible")
      for forbidden in ["tool call", "工具调用", "NodeRunError", "node path:"] {
        XCTAssertFalse(app.staticTexts.matching(NSPredicate(format: "label CONTAINS[cd] %@", forbidden)).firstMatch.exists)
      }
      XCTAssertFalse(app.buttons[chinese ? "停止" : "Stop"].exists)
      let send = app.buttons[chinese ? "发送" : "Send"]
      XCTAssertTrue(send.waitForExistence(timeout: 5))
      XCTAssertFalse(send.isEnabled, "the completed failed turn must be idle with an empty draft")
      XCTAssertEqual(app.buttons.matching(NSPredicate(format: "label MATCHES %@", "^[0-9]+ (tools?|个工具)$")).count, 0)
      let screenshot = XCTAttachment(screenshot: app.screenshot())
      screenshot.name = "model-response-error-" + phase
      screenshot.lifetime = .keepAlways
      add(screenshot)
      let nodes = XCTAttachment(string: app.debugDescription)
      nodes.name = "model-response-error-accessibility-" + phase
      nodes.lifetime = .keepAlways
      add(nodes)
      back.tap()
      XCTAssertTrue(thread.waitForExistence(timeout: 8))
    }
  }

  func testModelAPIErrorShowsHTTPStatusAndDecodeCause() throws {
    let app = XCUIApplication()
    app.launch()
    let back = app.buttons["Back"].firstMatch
    XCTAssertTrue(back.waitForExistence(timeout: 12))
    back.tap()
    let thread = app.buttons.matching(NSPredicate(format: "label CONTAINS 'Sweep the unused exports'")).firstMatch
    XCTAssertTrue(thread.waitForExistence(timeout: 8))
    let expected = "model API request failed: HTTP 502 Bad Gateway: unexpected end of JSON input"
    for phase in ["first-open", "reopened"] {
      thread.tap()
      let error = app.staticTexts[expected]
      XCTAssertTrue(error.waitForExistence(timeout: 8), "requires history=api-error; retain the actual HTTP status and decode cause")
      XCTAssertEqual(error.label, expected)
      for forbidden in ["a tool call", "NodeRunError", "node path:"] {
        XCTAssertFalse(app.staticTexts.matching(NSPredicate(format: "label CONTAINS[cd] %@", forbidden)).firstMatch.exists)
      }
      XCTAssertFalse(app.buttons["Stop"].exists, "a failed completed turn must be idle")
      let send = app.buttons["Send"]
      XCTAssertTrue(send.waitForExistence(timeout: 5))
      XCTAssertFalse(send.isEnabled, "the idle empty draft must not send")
      let screenshot = XCTAttachment(screenshot: app.screenshot())
      screenshot.name = "model-api-error-" + phase
      screenshot.lifetime = .keepAlways
      add(screenshot)
      let nodes = XCTAttachment(string: app.debugDescription)
      nodes.name = "model-api-error-accessibility-" + phase
      nodes.lifetime = .keepAlways
      add(nodes)
      back.tap()
      XCTAssertTrue(thread.waitForExistence(timeout: 8))
    }
  }

  func testAgentPagesExcludeStreamedManagerHistoryAfterEarlier() throws {
    let app = XCUIApplication()
    app.launch()
    let back = app.buttons["Back"].firstMatch
    XCTAssertTrue(back.waitForExistence(timeout: 12))
    let agents = app.buttons["Agents (3)"]
    XCTAssertTrue(agents.waitForExistence(timeout: 20), "requires the live three-worker agents fixture")
    let manager = app.staticTexts.matching(NSPredicate(format: "label CONTAINS 'Manager update'"))
    XCTAssertTrue(manager.firstMatch.exists, "the manager must render the live seq-zero updates first")
    XCTAssertGreaterThan(app.buttons.matching(identifier: "1 tool").count, 0, "the manager conversation must contain a real Work fold before switching pages")
    let earlier = app.buttons["Earlier"]
    XCTAssertTrue(earlier.isHittable)
    earlier.tap()
    XCTAssertTrue(earlier.waitForNonExistence(timeout: 8), "Earlier must complete the real older-history path")
    XCTAssertTrue(app.staticTexts["Older manager answer"].exists)
    recordAgentPage(app, name: "agents-manager-after-earlier")
    agents.tap()
    let group = app.staticTexts["Active (3)"]
    XCTAssertTrue(group.waitForExistence(timeout: 8))
    let rows = app.buttons.matching(NSPredicate(format: "label CONTAINS 'worker-'"))
    XCTAssertEqual(rows.count, 3)
    recordAgentPage(app, name: "agents-roster-after-earlier")
    assertNoManagerHistory(app)
    let reader = app.buttons.matching(NSPredicate(format: "label CONTAINS 'worker-1'")).firstMatch
    XCTAssertTrue(reader.isHittable)
    reader.tap()
    XCTAssertTrue(app.staticTexts["Worker evidence"].waitForExistence(timeout: 8))
    recordAgentPage(app, name: "agents-reader-detail")
    XCTAssertFalse(manager.firstMatch.exists, "worker detail must exclude manager paragraphs")
    back.tap()
    XCTAssertTrue(group.waitForExistence(timeout: 8))
    recordAgentPage(app, name: "agents-roster-after-worker-return")
    assertNoManagerHistory(app)
    back.tap()
    XCTAssertTrue(agents.waitForExistence(timeout: 8))
    XCTAssertTrue(manager.firstMatch.exists, "returning to the manager must restore its conversation")
    for index in 0..<3 {
      XCTAssertTrue(app.staticTexts["Manager update \(index)"].exists)
    }
    XCTAssertTrue(app.staticTexts["Older manager answer"].exists)
    XCTAssertFalse(app.staticTexts["Worker evidence"].exists)
    recordAgentPage(app, name: "agents-manager-after-return")
  }

  private func assertNoManagerHistory(_ app: XCUIApplication) {
    let body = app.staticTexts.matching(NSPredicate(format: "label CONTAINS[c] 'manager'"))
    XCTAssertEqual(body.count, 0, "the entire Agents page must exclude manager output, including offscreen accessibility nodes")
    let folds = app.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Thought' OR label MATCHES '[0-9]+ tools?'"))
    XCTAssertEqual(folds.count, 0, "the Agents roster must not retain the manager's Work fold")
  }

  private func recordAgentPage(_ app: XCUIApplication, name: String) {
    let shot = XCTAttachment(screenshot: app.screenshot())
    shot.name = name
    shot.lifetime = .keepAlways
    add(shot)
    let tree = XCTAttachment(string: app.debugDescription)
    tree.name = name + "-accessibility"
    tree.lifetime = .keepAlways
    add(tree)
  }

  func testWorkerTimeoutShowsPausedErrorInsteadOfRunning() throws {
    let app = XCUIApplication()
    app.launch()
    let back = app.buttons["Back"].firstMatch
    XCTAssertTrue(back.waitForExistence(timeout: 12))
    back.tap()
    let thread = app.buttons.matching(NSPredicate(format: "label CONTAINS 'Sweep the unused exports'")).firstMatch
    XCTAssertTrue(thread.waitForExistence(timeout: 8))
    thread.tap()
    let error = app.staticTexts.matching(NSPredicate(format: "label CONTAINS '3 consecutive watchdog timeouts'")).firstMatch
    XCTAssertTrue(error.waitForExistence(timeout: 8), "requires history=timeout; the terminal failure must be visible")
    XCTAssertFalse(app.buttons["Stop"].exists)
    let shot = XCTAttachment(screenshot: app.screenshot())
    shot.name = "worker-timeout-paused"
    shot.lifetime = .keepAlways
    add(shot)
  }

  func testIndependentTaskMessageHasPeerProvenance() throws {
    let app = XCUIApplication()
    app.launch()
    let back = app.buttons["Back"].firstMatch
    XCTAssertTrue(back.waitForExistence(timeout: 12))
    back.tap()
    let thread = app.buttons.matching(NSPredicate(format: "label CONTAINS 'Sweep the unused exports'")).firstMatch
    XCTAssertTrue(thread.waitForExistence(timeout: 8))
    thread.tap()
    let message = app.staticTexts["Peer task peer-task: Peer coordination request."]
    XCTAssertTrue(message.waitForExistence(timeout: 8), "requires history=peers; the source must be visible in the packaged app")
    XCTAssertFalse(app.buttons["Stop"].exists, "an inbox message must not start an idle task")
    let shot = XCTAttachment(screenshot: app.screenshot())
    shot.name = "peer-task-source"
    shot.lifetime = .keepAlways
    add(shot)
  }

  func testScheduledTurnBoundariesShowCompletionDates() throws {
    let app = XCUIApplication()
    app.launch()
    let back = app.buttons["Back"].firstMatch
    XCTAssertTrue(back.waitForExistence(timeout: 12))
    back.tap()
    let thread = app.buttons.matching(NSPredicate(format: "label CONTAINS 'Sweep the unused exports'")).firstMatch
    XCTAssertTrue(thread.waitForExistence(timeout: 8))
    thread.tap()
    let first = app.staticTexts["First completed run"]
    XCTAssertTrue(first.waitForExistence(timeout: 8), "scheduled history did not reach the packaged app")
    let second = app.staticTexts["Second completed run"]
    XCTAssertTrue(second.waitForExistence(timeout: 8))
    let dates = app.staticTexts.matching(NSPredicate(format: "label CONTAINS '2026'"))
    XCTAssertGreaterThanOrEqual(dates.count, 2, "both completed turns need a visible date")
    XCTAssertLessThan(first.frame.minY, second.frame.minY)
    let shot = XCTAttachment(screenshot: app.screenshot())
    shot.name = "scheduled-turn-boundaries"
    shot.lifetime = .keepAlways
    add(shot)
  }

  func testHiddenHistoryShowsEarlierAnswer() throws {
    continueAfterFailure = false
    let app = XCUIApplication()
    app.launch()
    for visit in 0...1 {
      XCTAssertTrue(app.staticTexts["Earlier answer"].waitForExistence(timeout: 15),
        "history=hidden must backfill its latest answer before any Earlier tap")
      XCTAssertTrue(app.staticTexts["Earlier answer"].isHittable)
      XCTAssertFalse(app.staticTexts["No visible messages in this turn yet. Open earlier history."].exists)
      XCTAssertTrue(app.buttons.matching(identifier: "Stop").allElementsBoundByIndex.contains { $0.isHittable }, "The live turn must remain running")
      recordAgentPage(app, name: "hidden-history-automatic-answer-\(visit)")
      if visit == 0 { reopenHiddenHistoryFromPlatform(app) }
    }
  }

  private func reopenHiddenHistoryFromPlatform(_ app: XCUIApplication) {
    let back = app.buttons["Back"]
    XCTAssertTrue(back.isHittable)
    back.tap()
    let platform = app.buttons.matching(NSPredicate(format: "label ==[c] %@", "Platform"))
    let following = app.buttons.matching(NSPredicate(format: "label ==[c] %@", "Field notes"))
    XCTAssertTrue(platform.element(boundBy: 0).waitForExistence(timeout: 8))
    XCTAssertEqual(platform.count, 1)
    XCTAssertEqual(following.count, 1)
    guard platform.count == 1 && following.count == 1 else { return }
    let start = platform.element(boundBy: 0).frame.maxY
    let end = following.element(boundBy: 0).frame.minY
    let allRows = app.buttons.matching(identifier: "Open Trim the layout pass").allElementsBoundByIndex
    // This source thread is also in In progress; choose only its Platform section.
    let rows = allRows.filter { $0.frame.midY > start && $0.frame.midY < end }
    let scope = XCTAttachment(string: "Platform=\(platform.element(boundBy: 0).frame), Field notes=\(following.element(boundBy: 0).frame), all Open frames=\(allRows.map { $0.frame }), scoped Open frames=\(rows.map { $0.frame })")
    scope.name = "conversation-open-native-project-scope"
    scope.lifetime = .keepAlways
    add(scope)
    XCTAssertEqual(rows.count, 1, "The same source host/project/title must identify exactly one native Open row")
    guard rows.count == 1 else { return }
    XCTAssertTrue(rows[0].isHittable)
    rows[0].tap()
  }

  func testPhoneOutputPreviewControls() throws {
    continueAfterFailure = false
    let app = XCUIApplication()
    app.launch()
    defer { app.terminate() }
    let fitWidth = "Fit to width"
    let fitWindow = "Fit to window"
    func press(_ name: String, timeout: TimeInterval = 8) {
      // WebKit exposes aria-pressed as a native Switch, including when false.
      let query = [fitWidth, fitWindow].contains(name) ? app.switches.matching(identifier: name) : app.buttons.matching(identifier: name)
      XCTAssertTrue(query.firstMatch.waitForExistence(timeout: timeout))
      XCTAssertEqual(query.count, 1, "Preview controls must identify one native action")
      let button = query.element(boundBy: 0)
      XCTAssertTrue(button.isEnabled && button.isHittable, name)
      XCTAssertGreaterThanOrEqual(button.frame.minX, app.frame.minX)
      XCTAssertLessThanOrEqual(button.frame.maxX, app.frame.maxX)
      button.tap()
    }
    func fitSelected(_ selected: String, _ other: String) -> Bool {
      (app.switches[selected].value as? String) == "1" && (app.switches[other].value as? String) == "0"
    }
    func observe(_ name: String, _ predicate: @escaping () -> Bool) {
      let end = ProcessInfo.processInfo.systemUptime + 5
      while !predicate() && ProcessInfo.processInfo.systemUptime < end {
        RunLoop.current.run(until: Date().addingTimeInterval(0.05))
      }
      recordAgentPage(app, name: name)
      XCTAssertTrue(predicate(), name)
    }
    do {
      // A fresh simulator can finish its first WKWebView navigation after app launch.
      press("Back", timeout: 30)
      let thread = app.buttons.matching(NSPredicate(format: "label CONTAINS 'Sweep the unused exports'"))
      XCTAssertTrue(thread.firstMatch.waitForExistence(timeout: 8))
      XCTAssertEqual(thread.count, 1)
      XCTAssertTrue(thread.element(boundBy: 0).isHittable)
      thread.element(boundBy: 0).tap()
      press("Outputs")
      press("outputs")
      press("inspection.md")
      let heading = app.staticTexts["Inspection document"]
      XCTAssertTrue(heading.waitForExistence(timeout: 8))
      XCTAssertTrue(heading.isHittable)
      let initialHeadingHeight = heading.frame.height
      XCTAssertGreaterThan(initialHeadingHeight, 0)
      XCTAssertFalse(app.buttons["Reset text size"].isEnabled)
      recordAgentPage(app, name: "preview-controls-markdown-default")
      press("Increase text size")
      press("Increase text size")
      observe("preview-controls-markdown-larger") { heading.frame.height > initialHeadingHeight + 2 }
      let enlargedHeight = heading.frame.height
      press("Decrease text size")
      observe("preview-controls-markdown-smaller") { heading.frame.height < enlargedHeight }
      press("Reset text size")
      observe("preview-controls-markdown-reset") { abs(heading.frame.height - initialHeadingHeight) < 1 }
      press("Increase text size")
      press("Back to list")
      press("inspection.md")
      observe("preview-controls-markdown-reopened-default") {
        heading.isHittable && abs(heading.frame.height - initialHeadingHeight) < 1 && !app.buttons["Reset text size"].isEnabled
      }
      press("Back to list")
      press("sample.go")
      let source = app.staticTexts.matching(NSPredicate(format: "label CONTAINS 'hello'")).firstMatch
      XCTAssertTrue(source.waitForExistence(timeout: 8))
      let initialSourceHeight = source.frame.height
      press("Increase text size")
      observe("preview-controls-source-larger") { source.frame.height > initialSourceHeight }
      press("Back to list")
      press("landscape.png")
      let image = app.images["landscape.png"]
      XCTAssertTrue(image.waitForExistence(timeout: 8))
      observe("preview-controls-image-fit-width") {
        image.isHittable && app.buttons["Zoom in"].isEnabled && fitSelected(fitWidth, fitWindow)
      }
      let initialImageWidth = image.frame.width
      XCTAssertGreaterThan(initialImageWidth, 0)
      let viewport = app.otherElements["Image preview, region"]
      let chrome = [app.buttons["Back to list"], app.otherElements["Image controls"], app.buttons["Download"]]
      XCTAssertTrue(viewport.isHittable)
      XCTAssertTrue(chrome.allSatisfy(\.exists))
      let initialChromeFrames = chrome.map(\.frame)
      viewport.pinch(withScale: 1.6, velocity: 1)
      observe("preview-controls-image-pinch-out") {
        image.frame.width > initialImageWidth + 10
          && (app.switches[fitWidth].value as? String) == "0"
          && (app.switches[fitWindow].value as? String) == "0"
      }
      XCTAssertEqual(chrome.map(\.frame), initialChromeFrames, "Pinching the image must leave the surrounding controls in place")
      let pinchedImageWidth = image.frame.width
      viewport.pinch(withScale: 0.7, velocity: -1)
      observe("preview-controls-image-pinch-in") { image.frame.width < pinchedImageWidth - 10 }
      XCTAssertEqual(chrome.map(\.frame), initialChromeFrames, "The page itself must stay at its original scale")
      press(fitWidth)
      observe("preview-controls-image-pinch-reset") {
        abs(image.frame.width - initialImageWidth) < 1 && fitSelected(fitWidth, fitWindow)
      }
      press("Actual size (100%)")
      observe("preview-controls-image-actual-size") { image.frame.width > initialImageWidth * 2 }
      let actualImageWidth = image.frame.width
      press("Zoom in")
      observe("preview-controls-image-larger") { image.frame.width > actualImageWidth }
      let enlargedImageWidth = image.frame.width
      press("Zoom out")
      observe("preview-controls-image-smaller") { image.frame.width < enlargedImageWidth }
      press(fitWindow)
      observe("preview-controls-image-fit-window") {
        abs(image.frame.width - initialImageWidth) < 1 && fitSelected(fitWindow, fitWidth)
      }
      press(fitWidth)
      observe("preview-controls-image-refitted-width") { fitSelected(fitWidth, fitWindow) }
      press(fitWindow)
      press("Back to list")
      press("landscape.png")
      observe("preview-controls-image-reopened-width") {
        image.isHittable && abs(image.frame.width - initialImageWidth) < 1 && fitSelected(fitWidth, fitWindow)
      }
    }
  }

  private func exportFilename(_ app: XCUIApplication) throws -> String {
    let fields: XCUIElementQuery
    if #available(iOS 26, *) {
      fields = app.textFields.matching(identifier: "DOCPicker.filenameTextField")
    } else {
      fields = app.otherElements.matching(identifier: "Browse View (Picker)").textFields
    }
    guard fields.count == 1, let value = fields.element.value as? String else {
      recordAgentPage(app, name: "file-export-filename-refusal")
      throw NSError(domain: "NativeFileExport", code: 3)
    }
    return value
  }

  private func exportParent(_ navigation: XCUIElementQuery) -> XCUIElementQuery {
    if #available(iOS 26, *) { return navigation.buttons.matching(identifier: "BackButton") }
    return navigation.buttons.matching(NSPredicate(format: "label == 'Browse'"))
  }

  func testPhoneLargeImageShowsProgressThenDecodes() throws {
    continueAfterFailure = false
    let app = XCUIApplication()
    app.launch()
    defer { app.terminate() }

    let back = app.buttons["Back"].firstMatch
    XCTAssertTrue(back.waitForExistence(timeout: 15))
    back.tap()
    let thread = app.buttons.matching(NSPredicate(format: "label CONTAINS 'Sweep the unused exports'")).firstMatch
    XCTAssertTrue(thread.waitForExistence(timeout: 8))
    thread.tap()
    let outputs = app.buttons["Outputs"]
    XCTAssertTrue(outputs.waitForExistence(timeout: 8))
    outputs.tap()
    let folder = app.buttons["outputs"]
    XCTAssertTrue(folder.waitForExistence(timeout: 8))
    folder.tap()
    let name = "large-landscape.png"
    let file = app.buttons[name]
    XCTAssertTrue(file.waitForExistence(timeout: 8), "requires file-preview=large-image&file-preview-delay=8000")
    file.tap()

    let image = app.images[name]
    let first = app.staticTexts.matching(NSPredicate(format: "label CONTAINS %@", "576.0 KB / 9.0 MB")).firstMatch
    XCTAssertTrue(first.waitForExistence(timeout: 6), "show bytes received while a sealed-file read is in progress")
    XCTAssertTrue(first.isHittable)
    XCTAssertFalse(image.exists)
    let download = app.buttons["Download"]
    XCTAssertTrue(download.isHittable && download.isEnabled, "Download must be actionable while bytes are still arriving")
    recordAgentPage(app, name: "large-image-first-progress")
    download.tap()
    let queued = app.staticTexts["The file will download when loading finishes."]
    XCTAssertTrue(queued.waitForExistence(timeout: 5), "acknowledge the early download before the transfer completes")
    let next = app.staticTexts.matching(NSPredicate(format: "label CONTAINS %@", "4.5 MB / 9.0 MB")).firstMatch
    XCTAssertTrue(next.waitForExistence(timeout: 12), "advance the visible progress before all bytes arrive")
    XCTAssertTrue(next.isHittable)
    XCTAssertFalse(image.exists)
    recordAgentPage(app, name: "large-image-advanced-progress")

    let navigation = app.navigationBars["FullDocumentManagerViewControllerNavigationBar"]
    let save = navigation.buttons["Save"]
    XCTAssertTrue(save.waitForExistence(timeout: 20) && save.isHittable, "the early tap must open the system export once loading completes")
    XCTAssertEqual(try exportFilename(app), "large-landscape")
    recordAgentPage(app, name: "large-image-queued-download-native-export")
    let browse = exportParent(app.navigationBars.matching(identifier: "FullDocumentManagerViewControllerNavigationBar")).element
    XCTAssertTrue(browse.isHittable)
    browse.tap()
    let cancel = navigation.buttons["Cancel"]
    XCTAssertTrue(cancel.waitForExistence(timeout: 8) && cancel.isHittable)
    cancel.tap()

    XCTAssertTrue(image.waitForExistence(timeout: 8), "cancel must return to the same decoded image preview")
    let zoom = app.buttons["Zoom in"]
    let decoded = XCTNSPredicateExpectation(predicate: NSPredicate { _, _ in image.isHittable && zoom.isEnabled }, object: nil)
    XCTAssertEqual(XCTWaiter.wait(for: [decoded], timeout: 8), .completed, "the native WebView must finish decoding before zoom is enabled")
    XCTAssertGreaterThan(image.frame.width, 0)
    XCTAssertFalse(next.exists)
    XCTAssertFalse(app.staticTexts["File saved."].exists)
    XCTAssertTrue(download.isEnabled, "the user can still download after cancelling the export")
    recordAgentPage(app, name: "large-image-decoded")
  }

  func testTranscriptFileLinkOpensTaskPreview() {
    continueAfterFailure = false
    let app = XCUIApplication()
    app.launch()
    let result = app.buttons["the task result"]
    XCTAssertTrue(result.waitForExistence(timeout: 12))
    result.tap()
    XCTAssertTrue(app.staticTexts["Current task deliverable"].waitForExistence(timeout: 8))
    recordAgentPage(app, name: "transcript-file-link-preview")
    app.buttons["Back"].firstMatch.tap()
    XCTAssertTrue(result.waitForExistence(timeout: 8))
    let report = app.buttons["report.txt"]
    report.tap()
    let workingCopy = app.buttons["work/report.txt"]
    XCTAssertTrue(workingCopy.waitForExistence(timeout: 8))
    workingCopy.tap()
    XCTAssertTrue(app.staticTexts["Working copy of report"].waitForExistence(timeout: 8))
    let start = app.coordinate(withNormalizedOffset: CGVector(dx: 0.03, dy: 0.5))
    let end = app.coordinate(withNormalizedOffset: CGVector(dx: 0.91, dy: 0.5))
    start.press(forDuration: 0.05, thenDragTo: end)
    XCTAssertTrue(result.waitForExistence(timeout: 8))
    XCTAssertFalse(app.staticTexts["Working copy of report"].exists)
    result.tap()
    XCTAssertTrue(app.staticTexts["Current task deliverable"].waitForExistence(timeout: 8))
    let center = app.coordinate(withNormalizedOffset: CGVector(dx: 0.45, dy: 0.5))
    let right = app.coordinate(withNormalizedOffset: CGVector(dx: 0.98, dy: 0.5))
    center.press(forDuration: 0.05, thenDragTo: right)
    XCTAssertTrue(result.waitForExistence(timeout: 8))
    XCTAssertFalse(app.staticTexts["Current task deliverable"].exists)
    recordAgentPage(app, name: "transcript-file-link-return")
  }

  func testPhoneOutputMediaStreamsInThePackagedApp() throws {
    continueAfterFailure = false
    let app = XCUIApplication()
    app.launch()
    defer { app.terminate() }
    func tap(_ name: String, timeout: TimeInterval = 10) {
      let button = app.buttons[name].firstMatch
      XCTAssertTrue(button.waitForExistence(timeout: timeout), app.debugDescription)
      button.tap()
    }
    tap("Back", timeout: 30)
    let thread = app.buttons.matching(NSPredicate(format: "label CONTAINS 'Sweep the unused exports'")).firstMatch
    XCTAssertTrue(thread.waitForExistence(timeout: 8))
    thread.tap()
    tap("Outputs")
    tap("outputs")
    tap("中文朗读.m4a")
    XCTAssertTrue(app.buttons["Play"].firstMatch.waitForExistence(timeout: 8))
    recordAgentPage(app, name: "phone-media-m4a-before-play")
    tap("Play")
    let pause = app.buttons.matching(NSPredicate(format: "label BEGINSWITH[c] 'Pause'")).firstMatch
    let hasAudioControls = pause.waitForExistence(timeout: 8)
    let elapsed = app.staticTexts.matching(NSPredicate(format: "label MATCHES 'Elapsed: [1-9][0-9]* seconds?'")).firstMatch
    let audioAdvanced = elapsed.waitForExistence(timeout: 5)
    recordAgentPage(app, name: "phone-media-m4a-playing")
    XCTAssertTrue(hasAudioControls && audioAdvanced, app.debugDescription)
    tap("Back to list")
    tap("clip.mp4")
    tap("Play")
    let player = app.otherElements["clip.mp4, 3 seconds"].firstMatch
    if player.exists && !pause.exists {
      XCTAssertEqual(player.value as? String, "0 seconds", app.debugDescription)
      let advancing = XCTNSPredicateExpectation(predicate: NSPredicate(format: "value MATCHES '[12] seconds?'"), object: player)
      wait(for: [advancing], timeout: 5)
      recordAgentPage(app, name: "phone-media-mp4-playing")
      let ended = XCTNSPredicateExpectation(predicate: NSPredicate(format: "value == '3 seconds'"), object: player)
      wait(for: [ended], timeout: 5)
      recordAgentPage(app, name: "phone-media-mp4-ended")
      return
    }
    let hasVideoControls = pause.waitForExistence(timeout: 8)
    let videoAdvanced = elapsed.waitForExistence(timeout: 5)
    recordAgentPage(app, name: "phone-media-mp4-playing")
    XCTAssertTrue(hasVideoControls && videoAdvanced, app.debugDescription)
  }

  func testPhoneOutputPreview() throws {
    continueAfterFailure = false
    let app = XCUIApplication()
    app.launch()
    let back = app.buttons["Back"].firstMatch
    XCTAssertTrue(back.waitForExistence(timeout: 12))
    back.tap()
    let thread = app.buttons.matching(NSPredicate(format: "label CONTAINS 'Sweep the unused exports'")).firstMatch
    XCTAssertTrue(thread.waitForExistence(timeout: 8))
    thread.tap()
    let outputs = app.buttons["Outputs"]
    XCTAssertTrue(outputs.waitForExistence(timeout: 8))
    outputs.tap()
    let folder = app.buttons["outputs"]
    XCTAssertTrue(folder.waitForExistence(timeout: 8))
    XCTAssertFalse(app.buttons["report.md"].exists)
    folder.tap()
    let file = app.buttons["report.md"]
    XCTAssertTrue(file.waitForExistence(timeout: 8))
    file.tap()
    XCTAssertTrue(app.staticTexts["Verified output"].waitForExistence(timeout: 8))
    XCTAssertTrue(app.staticTexts["A finding"].exists)
    XCTAssertFalse(app.staticTexts["# Verified output"].exists)
    let shot = XCTAttachment(screenshot: app.screenshot())
    shot.name = "phone-output-preview"
    shot.lifetime = .keepAlways
    add(shot)
    try exportPhoneOutputThroughFiles(app)
    app.buttons["Back to list"].tap()
    XCTAssertTrue(file.waitForExistence(timeout: 5))
    app.buttons["sample.go"].tap()
    XCTAssertTrue(app.staticTexts.matching(NSPredicate(format: "label CONTAINS 'hello'")).firstMatch.waitForExistence(timeout: 8))
    let codeShot = XCTAttachment(screenshot: app.screenshot())
    codeShot.name = "phone-output-code-highlight"
    codeShot.lifetime = .keepAlways
    add(codeShot)
  }

  // A fresh owned Simulator gives the Files provider unique provenance. The
  // runner independently reads/hashes its actual root report.md after Save;
  // this method never writes expected bytes or accepts the staging copy.
  private func exportPhoneOutputThroughFiles(_ app: XCUIApplication) throws {
    let end = ProcessInfo.processInfo.systemUptime + 40
    func remaining() throws -> TimeInterval {
      let left = end - ProcessInfo.processInfo.systemUptime
      guard left > 0 else { throw NSError(domain: "NativeFileExport", code: 1) }
      return min(8, left)
    }
    func unique(_ query: XCUIElementQuery, _ name: String) throws -> XCUIElement {
      let until = ProcessInfo.processInfo.systemUptime + (try remaining())
      while ProcessInfo.processInfo.systemUptime < until {
        if query.count == 1 && query.element(boundBy: 0).isHittable && query.element(boundBy: 0).isEnabled { return query.element(boundBy: 0) }
        RunLoop.current.run(until: Date().addingTimeInterval(0.05))
      }
      recordAgentPage(app, name: "file-export-native-control-refusal-" + name)
      throw NSError(domain: "NativeFileExport", code: 2, userInfo: [NSLocalizedDescriptionKey: "Missing/ambiguous/unhittable " + name])
    }
    func press(_ query: XCUIElementQuery, _ name: String) throws { let element = try unique(query, name); _ = try remaining(); element.tap() }
    let navigation = app.navigationBars.matching(identifier: "FullDocumentManagerViewControllerNavigationBar")
    try press(app.buttons.matching(identifier: "Download"), "Download")
    _ = try unique(navigation.buttons.matching(identifier: "Save"), "initial native Save page")
    try press(exportParent(navigation), "native Browse parent")
    _ = try unique(navigation.buttons.matching(identifier: "Cancel"), "native Cancel")
    recordAgentPage(app, name: "file-export-native-before-cancel")
    try press(navigation.buttons.matching(identifier: "Cancel"), "fresh native Cancel")
    _ = try unique(app.buttons.matching(identifier: "Download"), "Download after cancel")
    XCTAssertFalse(app.staticTexts["File saved."].exists)
    recordAgentPage(app, name: "file-export-native-cancelled-preview-intact")
    try press(app.buttons.matching(identifier: "Download"), "second Download")
    _ = try unique(navigation.buttons.matching(identifier: "Save"), "native Save")
    XCTAssertEqual(try exportFilename(app), "report")
    let localRoot = app.otherElements.matching(identifier: "DOC.browsingRoot Source: com.apple.FileProvider.LocalStorage, Title: On My iPhone")
    XCTAssertTrue(localRoot.element(boundBy: 0).waitForExistence(timeout: try remaining()))
    XCTAssertEqual(localRoot.count, 1, "Save must target the actual local Files provider root")
    recordAgentPage(app, name: "file-export-native-local-root-before-Save")
    try press(navigation.buttons.matching(identifier: "Save"), "actual native Save")
    _ = try unique(app.buttons.matching(identifier: "Download"), "Download after completed Save")
    recordAgentPage(app, name: "file-export-native-after-Save-host-byte-readback-required")
    _ = try remaining()
  }

  func testOlderPCClientTasksStayHidden() {
    let app = XCUIApplication()
    app.launch()
    let back = app.buttons["Back"].firstMatch
    XCTAssertTrue(back.waitForExistence(timeout: 12))
    back.tap()
    let conversation = app.buttons["Open Trim the layout pass"].firstMatch
    XCTAssertTrue(conversation.waitForExistence(timeout: 8))
    XCTAssertFalse(app.staticTexts["Clients"].exists)
    XCTAssertFalse(app.buttons["open session"].exists)
    recordAgentPage(app, name: "inbox-without-local-client-tasks")
    conversation.tap()
    XCTAssertTrue(back.waitForExistence(timeout: 8))
  }

  func testQuoteActionBesideNativeSelectionMenu() throws {
    let app = XCUIApplication()
    app.launch()
    let back = app.buttons["Back"]
    XCTAssertTrue(back.waitForExistence(timeout: 12))
    back.tap()
    let thread = app.buttons.matching(NSPredicate(format: "label CONTAINS 'Sweep the unused exports'")).firstMatch
    XCTAssertTrue(thread.waitForExistence(timeout: 8))
    thread.tap()
    let answer = app.staticTexts["Here is what changed:"].firstMatch
    XCTAssertTrue(answer.waitForExistence(timeout: 8))
    answer.press(forDuration: 1.2)
    let action = app.buttons["Add to chat"]
    XCTAssertTrue(action.waitForExistence(timeout: 5), "the selected answer must expose Add to chat")
    let shot = XCTAttachment(screenshot: app.screenshot())
    shot.name = "selected-answer-native-menu"
    shot.lifetime = .keepAlways
    add(shot)
    XCTAssertTrue(action.isHittable, "the native selection menu must not cover Add to chat")
    action.tap()
    XCTAssertTrue(app.textViews["Edit quote 1"].firstMatch.waitForExistence(timeout: 5),
                  "tapping Add to chat must create a quote")
  }

  func testWorkerQuoteActionReturnsToParentDraft() throws {
    continueAfterFailure = false
    let app = XCUIApplication()
    app.launch()
    let agents = app.buttons["Agents (3)"]
    XCTAssertTrue(agents.waitForExistence(timeout: 20), "requires history=streamed-agents")
    agents.tap()
    let worker = app.buttons.matching(NSPredicate(format: "label CONTAINS 'worker-1'")).firstMatch
    XCTAssertTrue(worker.waitForExistence(timeout: 8))
    worker.tap()
    let answer = app.staticTexts["Worker evidence"]
    XCTAssertTrue(answer.waitForExistence(timeout: 8))
    XCTAssertTrue(answer.isHittable)
    answer.coordinate(withNormalizedOffset: CGVector(dx: 0.2, dy: 0.5)).press(forDuration: 1.2)
    let action = app.buttons["Add to chat"]
    let visible = action.waitForExistence(timeout: 5)
    recordAgentPage(app, name: "worker-selection-native-menu")
    XCTAssertTrue(visible && action.isHittable, "the worker selection action must be reachable without covering the system menu")
    action.tap()
    XCTAssertTrue(agents.waitForExistence(timeout: 8))
    let quote = app.textViews["Edit quote 1"].firstMatch
    XCTAssertTrue(quote.waitForExistence(timeout: 5))
    let selected = try XCTUnwrap(quote.value as? String)
    XCTAssertFalse(selected.isEmpty)
    XCTAssertTrue("Worker evidence".contains(selected))
    XCTAssertFalse(action.exists, "the selection toolbar must close after returning to the parent draft")
    recordAgentPage(app, name: "worker-selection-in-parent-draft")
  }

  // iOS can expose a button that opens a dialog as a pop-up control.
  private func composerPickerControl(_ app: XCUIApplication, label: String) -> XCUIElement {
    app.descendants(matching: .any).matching(NSPredicate(format: "label == %@", label)).firstMatch
  }

  private func focusMessage(_ app: XCUIApplication) {
    let message = app.textViews["Message"].firstMatch
    XCTAssertTrue(message.waitForExistence(timeout: 10))
    message.tap()
  }

  private func tapPickerAboveKeyboard(_ app: XCUIApplication, _ control: XCUIElement) {
    let keyboard = app.keyboards.firstMatch
    var rect = CGRect.zero
    let visiblyAboveKeyboard = XCTNSPredicateExpectation(predicate: NSPredicate { _, _ in
      guard keyboard.exists, control.isHittable else { return false }
      rect = control.frame
      return rect.width > 0 && rect.maxY < keyboard.frame.minY
    }, object: nil)
    XCTAssertEqual(XCTWaiter.wait(for: [visiblyAboveKeyboard], timeout: 8), .completed)
    let bounds = app.frame
    // Accessibility taps can scroll the WebView to its pre-keyboard position.
    app.coordinate(withNormalizedOffset: CGVector(
      dx: (rect.midX - bounds.minX) / bounds.width,
      dy: (rect.midY - bounds.minY) / bounds.height
    )).tap()
  }

  private func assertComposerAboveKeyboard(_ app: XCUIApplication) {
    let message = app.textViews["Message"].firstMatch
    let stop = app.buttons["Stop"].firstMatch
    let keyboard = app.keyboards.firstMatch
    let visible = XCTNSPredicateExpectation(predicate: NSPredicate { _, _ in
      guard keyboard.exists, message.isHittable, stop.isHittable else { return false }
      let keyboardTop = keyboard.frame.minY
      return message.frame.maxY <= keyboardTop && stop.frame.maxY <= keyboardTop
    }, object: nil)
    XCTAssertEqual(XCTWaiter.wait(for: [visible], timeout: 8), .completed,
      "the editor and composer actions must fit above the software keyboard")
  }

  func testComposerFocusRevealsSettingsAndMovesThreadLinks() throws {
    continueAfterFailure = false
    let app = XCUIApplication()
    app.launch()
    let message = app.textViews["Message"].firstMatch
    let agents = app.buttons["Agents (3)"].firstMatch
    let outputs = app.buttons["Outputs"].firstMatch
    let model = composerPickerControl(app, label: "Model")
    let thinking = composerPickerControl(app, label: "Thinking level")
    let stop = app.buttons["Stop"].firstMatch
    let mic = app.buttons["Start voice input"].firstMatch
    XCTAssertTrue(agents.waitForExistence(timeout: 15))
    XCTAssertTrue(mic.waitForExistence(timeout: 8))
    XCTAssertFalse(model.exists)
    XCTAssertFalse(thinking.exists)
    XCTAssertGreaterThan(agents.frame.midY, app.frame.midY)
    XCTAssertGreaterThan(outputs.frame.midY, app.frame.midY)
    XCTAssertGreaterThanOrEqual(stop.frame.minX - mic.frame.maxX, 11)
    XCTAssertEqual(app.buttons.matching(identifier: "Stop").count, 1)
    recordAgentPage(app, name: "composer-compact")

    focusMessage(app)
    XCTAssertTrue(app.keyboards.firstMatch.waitForExistence(timeout: 5))
    XCTAssertTrue(thinking.waitForExistence(timeout: 5))
    XCTAssertGreaterThan(thinking.frame.midY, message.frame.midY)
    XCTAssertTrue(model.isHittable)
    recordAgentPage(app, name: "composer-focused")

    tapPickerAboveKeyboard(app, model)
    XCTAssertTrue(app.otherElements["scripted"].firstMatch.waitForExistence(timeout: 5))
    recordAgentPage(app, name: "composer-model-picker")
    let closePicker = app.buttons["Close"].firstMatch
    closePicker.tap()
    XCTAssertTrue(closePicker.waitForNonExistence(timeout: 5))
    XCTAssertTrue(app.keyboards.firstMatch.waitForExistence(timeout: 5))
    XCTAssertTrue(model.isHittable)
    assertComposerAboveKeyboard(app)
    recordAgentPage(app, name: "composer-restored-after-model-picker")

    app.terminate()
    app.launch()
    XCTAssertTrue(agents.waitForExistence(timeout: 15))
    agents.tap()
    XCTAssertTrue(app.buttons.matching(NSPredicate(format: "label CONTAINS 'worker-1'")).firstMatch.waitForExistence(timeout: 5))
    app.buttons["Back"].firstMatch.tap()
    XCTAssertTrue(outputs.waitForExistence(timeout: 5))
    outputs.tap()
    XCTAssertTrue(app.staticTexts["Outputs"].firstMatch.waitForExistence(timeout: 5))
    app.buttons["Back"].firstMatch.tap()

    focusMessage(app)
    message.typeText("Keep this draft")
    XCTAssertTrue(app.buttons["Follow-up"].firstMatch.isHittable)
    stop.tap()
    XCTAssertTrue(stop.waitForNonExistence(timeout: 8))
    XCTAssertEqual(message.value as? String, "Keep this draft")
    XCTAssertTrue(app.buttons["Send"].firstMatch.isEnabled)
    recordAgentPage(app, name: "composer-stop-retains-draft")
  }

  func testModelPickerOpensFromKeyboardAfterFailedTurn() throws {
    continueAfterFailure = false
    let app = XCUIApplication()
    app.launch()
    let back = app.buttons["Back"].firstMatch
    XCTAssertTrue(back.waitForExistence(timeout: 12))
    back.tap()
    let thread = app.buttons.matching(NSPredicate(format: "label CONTAINS 'Sweep the unused exports'")).firstMatch
    XCTAssertTrue(thread.waitForExistence(timeout: 8))
    thread.tap()
    XCTAssertTrue(app.staticTexts["the model service returned a response that could not be decoded"].waitForExistence(timeout: 8))
    XCTAssertFalse(app.buttons["Send"].firstMatch.isEnabled)

    let model = composerPickerControl(app, label: "Model")
    XCTAssertFalse(model.exists)
    focusMessage(app)
    tapPickerAboveKeyboard(app, model)
    XCTAssertTrue(app.otherElements["scripted"].firstMatch.waitForExistence(timeout: 5), "one tap must open the model list with the keyboard up")
    app.buttons["Refresh models"].firstMatch.tap()
    let replacement = app.otherElements["scripted-next"].firstMatch
    XCTAssertTrue(replacement.waitForExistence(timeout: 8))
    recordAgentPage(app, name: "failed-turn-model-picker")
    replacement.tap()

    XCTAssertTrue(app.buttons["Close"].firstMatch.waitForNonExistence(timeout: 5))
    XCTAssertTrue(app.keyboards.firstMatch.waitForExistence(timeout: 5))
    app.typeText("Keep editing")
    XCTAssertEqual(app.textViews["Message"].firstMatch.value as? String, "Keep editing")
    tapPickerAboveKeyboard(app, model)
    XCTAssertTrue(replacement.waitForExistence(timeout: 5))
    XCTAssertEqual(replacement.value as? String, "1", "the chosen model must remain selected")
    recordAgentPage(app, name: "failed-turn-model-selected")
  }

  func testManagedModelDetailsOpenFromKeyboard() throws {
    continueAfterFailure = false
    let app = XCUIApplication()
    app.launch()
    let back = app.buttons["Back"].firstMatch
    XCTAssertTrue(back.waitForExistence(timeout: 12))
    back.tap()
    let thread = app.buttons.matching(NSPredicate(format: "label CONTAINS 'Sweep the unused exports'")).firstMatch
    XCTAssertTrue(thread.waitForExistence(timeout: 8))
    thread.tap()
    XCTAssertTrue(app.staticTexts["the model service returned a response that could not be decoded"].waitForExistence(timeout: 8))

    let model = composerPickerControl(app, label: "Managed model")
    focusMessage(app)
    tapPickerAboveKeyboard(app, model)
    XCTAssertTrue(app.staticTexts["This mode uses a gateway-managed conversation model."].waitForExistence(timeout: 5))
    XCTAssertTrue(app.staticTexts["shared-model"].exists)
    XCTAssertFalse(app.buttons["Refresh models"].exists)
    recordAgentPage(app, name: "failed-turn-managed-model")
    app.buttons["Close"].firstMatch.tap()
    XCTAssertTrue(app.keyboards.firstMatch.waitForExistence(timeout: 5))
    app.typeText("Keep editing")
    XCTAssertEqual(app.textViews["Message"].firstMatch.value as? String, "Keep editing")
  }

  func testThinkingPickerReturnsToEditing() throws {
    continueAfterFailure = false
    let app = XCUIApplication()
    app.launch()
    focusMessage(app)
    let thinking = composerPickerControl(app, label: "Thinking level")
    let closePicker = app.buttons["Close"].firstMatch
    let keyboard = app.keyboards.firstMatch
    XCTAssertTrue(keyboard.waitForExistence(timeout: 5))
    XCTAssertTrue(thinking.waitForExistence(timeout: 5))
    thinking.tap()
    XCTAssertTrue(app.otherElements["High thinking"].firstMatch.waitForExistence(timeout: 5))
    closePicker.tap()
    XCTAssertTrue(closePicker.waitForNonExistence(timeout: 5))
    XCTAssertTrue(keyboard.waitForExistence(timeout: 5))
    XCTAssertTrue(thinking.isHittable)
    assertComposerAboveKeyboard(app)
    app.typeText("Still editing")
    XCTAssertEqual(app.textViews["Message"].firstMatch.value as? String, "Still editing")
    recordAgentPage(app, name: "composer-restored-after-thinking-picker")
  }

  func testComposerStopsLiveTurn() throws {
    let app = XCUIApplication()
    app.launch()
    let back = app.buttons["Back"].firstMatch
    XCTAssertTrue(back.waitForExistence(timeout: 10))
    back.tap()
    let live = app.buttons.matching(NSPredicate(format: "label CONTAINS 'Trim the layout pass'")).firstMatch
    XCTAssertTrue(live.waitForExistence(timeout: 5))
    live.tap()
    let message = app.textViews["Message"]
    XCTAssertTrue(message.waitForExistence(timeout: 10))
    let stops = app.buttons.matching(NSPredicate(format: "label == 'Stop'"))
    XCTAssertTrue(stops.firstMatch.waitForExistence(timeout: 5))
    let controls = stops.allElementsBoundByIndex
    XCTAssertEqual(controls.count, 1, "the conversation has a single Stop control")
    let stop = try XCTUnwrap(controls.first)
    XCTAssertGreaterThan(stop.frame.minY, app.frame.midY, "Stop must be the bottom composer control")
    XCTAssertEqual(stop.frame.width, stop.frame.height, accuracy: 1, "the primary control must remain an icon button")
    XCTAssertTrue(stop.isEnabled)
    XCTAssertTrue(stop.isHittable)
    let before = XCTAttachment(screenshot: app.screenshot())
    before.name = "composer-stop-square-before"
    before.lifetime = .keepAlways
    add(before)
    stop.tap()
    XCTAssertTrue(stops.firstMatch.waitForNonExistence(timeout: 8), "stopping must clear the running control")
    let send = app.buttons["Send"]
    XCTAssertTrue(send.waitForExistence(timeout: 5), "the idle composer must return to Send")
    XCTAssertFalse(send.isEnabled, "stopping an empty draft must not send a message")
    XCTAssertTrue(message.exists)
    let value = try XCTUnwrap(message.value as? String)
    XCTAssertTrue(["", "Message"].contains(value))
    let after = XCTAttachment(screenshot: app.screenshot())
    after.name = "composer-stop-idle-send-after"
    after.lifetime = .keepAlways
    add(after)
  }

  func testQueueSteerAfterStopStartsNewTurn() throws {
    let app = XCUIApplication()
    app.launch()
    let back = app.buttons["Back"].firstMatch
    XCTAssertTrue(back.waitForExistence(timeout: 10))
    back.tap()
    let live = app.buttons.matching(NSPredicate(format: "label CONTAINS 'Trim the layout pass'")).firstMatch
    XCTAssertTrue(live.waitForExistence(timeout: 5))
    live.tap()
    let stops = app.buttons.matching(NSPredicate(format: "label == 'Stop'"))
    XCTAssertTrue(stops.firstMatch.waitForExistence(timeout: 5))
    let stop = try XCTUnwrap(stops.allElementsBoundByIndex.max { $0.frame.midY < $1.frame.midY })
    XCTAssertGreaterThan(stop.frame.minY, app.frame.midY)
    XCTAssertTrue(stop.isHittable)
    stop.tap()
    XCTAssertTrue(stops.firstMatch.waitForNonExistence(timeout: 8))
    let send = app.buttons["Send"]
    XCTAssertTrue(send.waitForExistence(timeout: 5))
    XCTAssertFalse(send.isEnabled)
    let steers = app.buttons.matching(NSPredicate(format: "label == 'Steer'"))
    XCTAssertEqual(steers.count, 2, "Stop must leave both waiting rows, without a composer Steer")
    XCTAssertTrue(app.staticTexts["first waiting message"].exists)
    XCTAssertTrue(app.staticTexts["second waiting message"].exists)
    recordAgentPage(app, name: "queued-steer-after-stop-idle")

    XCTAssertTrue(steers.firstMatch.isHittable)
    steers.firstMatch.tap()
    XCTAssertTrue(stops.firstMatch.waitForExistence(timeout: 5), "the queued click must start a new turn")
    XCTAssertTrue(app.staticTexts["first waiting message"].waitForExistence(timeout: 5), "the selected text must be a new main user message")
    XCTAssertTrue(app.staticTexts["second waiting message"].exists, "the other row must remain queued")
    XCTAssertEqual(steers.allElementsBoundByIndex.filter { $0.isEnabled }.count, 1,
                   "only the remaining queue row is enabled; the empty composer Steer is disabled")
    recordAgentPage(app, name: "queued-steer-after-stop-running")

    let restartedStop = try XCTUnwrap(stops.allElementsBoundByIndex.max { $0.frame.midY < $1.frame.midY })
    XCTAssertTrue(restartedStop.isHittable)
    restartedStop.tap()
    XCTAssertTrue(stops.firstMatch.waitForNonExistence(timeout: 8))
    XCTAssertTrue(send.exists)
    XCTAssertFalse(send.isEnabled)
    XCTAssertEqual(steers.count, 1, "stopping again keeps the remaining row waiting")
    XCTAssertTrue(app.staticTexts["second waiting message"].exists)
    recordAgentPage(app, name: "queued-steer-after-stop-stopped-again")
  }

  func testComposerSubmissionAfterTyping() throws {
    let app = XCUIApplication()
    app.launch()
    let back = app.buttons["Back"].firstMatch
    XCTAssertTrue(back.waitForExistence(timeout: 10))
    back.tap()
    let live = app.buttons.matching(NSPredicate(format: "label CONTAINS 'Trim the layout pass'")).firstMatch
    XCTAssertTrue(live.waitForExistence(timeout: 5))
    live.tap()
    let message = app.textViews["Message"]
    XCTAssertTrue(message.waitForExistence(timeout: 10))
    message.tap()
    message.typeText("long input " + String(repeating: "words ", count: 15))
    let submit = app.buttons["Follow-up"]
    XCTAssertTrue(submit.waitForExistence(timeout: 5))
    let done = app.toolbars.buttons.allElementsBoundByIndex.last
    if let done, done.exists {
      done.tap()
    } else {
      app.coordinate(withNormalizedOffset: CGVector(dx: 0.9, dy: 0.55)).tap()
    }
    XCTAssertTrue(app.keyboards.firstMatch.waitForNonExistence(timeout: 3))
    let shot = XCTAttachment(screenshot: app.screenshot())
    shot.lifetime = .keepAlways
    add(shot)
    XCTAssertGreaterThan(submit.frame.width, 0)
    XCTAssertLessThanOrEqual(submit.frame.maxX, app.frame.maxX, "submission clips outside the iPhone")
    XCTAssertTrue(submit.isHittable, "submission requires horizontal scrolling")
    submit.tap()
    XCTAssertTrue(message.exists)
    let value = try XCTUnwrap(message.value as? String)
    XCTAssertTrue(["", "Message"].contains(value), "the visible submission button must send the draft")
  }

  func testWaitLayoutAfterTyping() throws {
    let app = XCUIApplication()
    app.launch()
    let back = app.buttons["Back"].firstMatch
    XCTAssertTrue(back.waitForExistence(timeout: 10))
    back.tap()
    let wait = app.buttons.matching(NSPredicate(format: "label CONTAINS 'Watch the nightly export'")).firstMatch
    XCTAssertTrue(wait.waitForExistence(timeout: 5))
    wait.tap()
    let message = app.textViews["Message"]
    XCTAssertTrue(message.waitForExistence(timeout: 5))
    let headerY = back.frame.minY
    message.tap()
    message.typeText("layout")
    let done = app.toolbars.buttons.allElementsBoundByIndex.last
    if let done, done.exists {
      done.tap()
    } else {
      // iOS 26's WebView accessory checkmark has no accessible label. This
      // coordinate is the observed checkmark on the documented iPhone 17.
      app.coordinate(withNormalizedOffset: CGVector(dx: 0.9, dy: 0.55)).tap()
    }
    XCTAssertTrue(app.keyboards.firstMatch.waitForNonExistence(timeout: 3), "keyboard was not dismissed")
    let shot = XCTAttachment(screenshot: app.screenshot())
    shot.lifetime = .keepAlways
    add(shot)
    let run = app.buttons["Run now"]
    XCTAssertTrue(run.waitForExistence(timeout: 3))
    XCTAssertLessThanOrEqual(run.frame.maxX, app.frame.maxX, "Run now clips outside the iPhone")
    XCTAssertTrue(back.isHittable, "Back header moved under the status bar")
    XCTAssertEqual(back.frame.minY, headerY, accuracy: 1, "typing left the header under the status bar")
  }
}

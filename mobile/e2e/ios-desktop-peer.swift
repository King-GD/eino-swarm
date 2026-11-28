import XCTest

// The private project uses the shipped WebKit bundle and actual native
// Browser/Pairlink controls. The evidence endpoint exposes counts and digests
// for the isolated engines, without supplying credentials to the phone.
final class BindFlowTests: XCTestCase {
  func testNativePhoneAsksAForBHistoryAndConfirmsDelegation() throws {
    continueAfterFailure = false
    let env = ProcessInfo.processInfo.environment
    let sourceConversation = env["ZWAI_PEER_A_TITLE"] ?? "Phone-directed work"
    let question = env["ZWAI_PEER_PROMPT"] ?? "Use the other computer's archived task and its report. Prepare the next remote work request."
    let answer = env["ZWAI_PEER_ANSWER"] ?? "The historical material is ready, and I saved a proposal for review."
    let originalFile = env["ZWAI_PEER_ORIGINAL_FILE"] ?? "This report belongs to the previous desktop session."
    let fileName = env["ZWAI_PEER_FILE_NAME"] ?? "baseline.txt"
    let proposal = env["ZWAI_PEER_DELEGATION_TITLE"] ?? "Review earlier evidence"
    let instructions = env["ZWAI_PEER_DELEGATION_TEXT"] ?? "Review the previously retrieved material."
    let deviceA = env["ZWAI_PEER_DEVICE_A"] ?? "Fixture A"
    let deviceB = env["ZWAI_PEER_DEVICE_B"] ?? "Fixture B"
    let app = XCUIApplication()
    app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
    app.launch()

    tap(app.buttons["Sign in"].firstMatch, "fresh app opens signed out", timeout: 20)
    tap(app.buttons["允许连接"].firstMatch, "actual Gateway approval opens after CAS", timeout: 25)
    assertVisible(text("Mobile 已授权", in: app), "Gateway authorizes the new device", timeout: 20)
    record(app, "gateway-authorized")
    closeAuthorizationBrowser(app)

    let connectedThread = text(sourceConversation, in: app)
    let connect = app.buttons["Connect \(deviceA)"].firstMatch
    let threadRow = app.buttons["Open \(sourceConversation)"].firstMatch
    let composer = app.textViews["Message"].firstMatch
    let authorizationSettled = XCTNSPredicateExpectation(predicate: NSPredicate { _, _ in
      connect.exists || threadRow.exists || composer.exists
    }, object: nil)
    XCTAssertEqual(XCTWaiter.wait(for: [authorizationSettled], timeout: 30), .completed)
    if connect.exists { tap(connect, "choose desktop A") }
    let opened = XCTNSPredicateExpectation(predicate: NSPredicate { _, _ in
      threadRow.exists || composer.exists
    }, object: nil)
    XCTAssertEqual(XCTWaiter.wait(for: [opened], timeout: 25), .completed)
    if threadRow.exists { tap(threadRow, "open the seeded conversation on A") }
    assertVisible(connectedThread, "the conversation belongs to A")
    tap(composer, "focus the native-accessible composer")
    composer.typeText(question)
    tap(app.buttons["Send"].firstMatch, "submit a real paired phone turn")
    assertVisible(text(answer, in: app), "A answers after retrieving B's archived evidence", timeout: 45)
    record(app, "real-paired-turn")

    tap(app.buttons["Outputs"].firstMatch, "browse A's materialized files")
    tap(app.buttons["Uploads"].firstMatch, "open the task uploads folder")
    tap(app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", fileName)).firstMatch, "open the file delivered from B")
    assertVisible(text(originalFile, in: app), "original file contents render on iOS")
    record(app, "original-file-on-ios")
    tap(app.buttons["Back to list"].firstMatch, "return to A's file list")
    tap(app.buttons["Back"].firstMatch, "return to A's conversation")

    let delegations = app.buttons["Desktop delegations"].firstMatch
    tap(delegations, "open persisted proposals from A")
    XCTAssertFalse(app.buttons["Confirm and delegate"].exists, "the proposal must be opened first")
    tap(app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", proposal)).firstMatch, "review A's exact proposal")
    assertVisible(text("Destination: \(deviceB)", in: app), "review shows the exact destination")
    assertVisible(text(instructions, in: app), "review shows the unmodified task body")
    try assertFixture(approved: false)
    record(app, "proposal-before-approval")
    tap(app.buttons["Confirm and delegate"].firstMatch, "explicitly approve A to B")
    assertVisible(text("Delegated", in: app), "real approval returns a receipt", timeout: 25)
    try assertFixture(approved: true)
    record(app, "approved-on-ios")
    tap(delegations, "close the review panel")
    tap(delegations, "reload the proposal from A")
    tap(app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", proposal)).firstMatch, "reopen sent proposal")
    assertVisible(text("Delegated", in: app), "A's sent state survives reopening")
    XCTAssertFalse(app.buttons["Confirm and delegate"].exists)
    try assertFixture(approved: true)
    record(app, "approved-proposal-reopened")
  }

  private func text(_ value: String, in app: XCUIApplication) -> XCUIElement {
    app.staticTexts.matching(NSPredicate(format: "label CONTAINS %@", value)).firstMatch
  }

  private func assertVisible(_ element: XCUIElement, _ message: String, timeout: TimeInterval = 12) {
    XCTAssertTrue(element.waitForExistence(timeout: timeout), message)
  }

  private func tap(_ element: XCUIElement, _ message: String, timeout: TimeInterval = 12) {
    let hit = XCTNSPredicateExpectation(predicate: NSPredicate(format: "exists == true AND hittable == true AND enabled == true"), object: element)
    XCTAssertEqual(XCTWaiter.wait(for: [hit], timeout: timeout), .completed, message)
    element.tap()
  }

  private func closeAuthorizationBrowser(_ app: XCUIApplication) {
    let browserClose = app.otherElements["TopBrowserBar"].buttons.matching(identifier: "Close")
    let done = app.buttons.matching(identifier: "Done")
    let deadline = ProcessInfo.processInfo.systemUptime + 10
    repeat {
      let available = (browserClose.allElementsBoundByIndex + done.allElementsBoundByIndex).filter { $0.exists && $0.isHittable }
      XCTAssertLessThanOrEqual(available.count, 1, "the native browser return must be unambiguous")
      if let button = available.first { button.tap(); return }
      RunLoop.current.run(until: Date().addingTimeInterval(0.1))
    } while ProcessInfo.processInfo.systemUptime < deadline
    XCTFail("the native account browser did not offer a visible return")
  }

  private struct EngineEvidence: Codable {
    let file_sha256: String
    let history_read: Bool
    let archive_found: Bool
    let draft_count: Int
    let draft_sent: Bool
    let delegation_count: Int
    let turn_id: String
    let turn_status: String
  }

  private func assertFixture(approved: Bool) throws {
    let env = ProcessInfo.processInfo.environment
    let raw = try XCTUnwrap(env["ZWAI_PEER_EVIDENCE_URL"])
    let expectedSHA = try XCTUnwrap(env["ZWAI_PEER_EXPECTED_FILE_SHA256"])
    let url = try XCTUnwrap(URL(string: raw))
    let deadline = ProcessInfo.processInfo.systemUptime + 15
    var current: EngineEvidence
    repeat {
      current = try readFixture(url)
      let importedSource = current.archive_found && current.history_read &&
        current.file_sha256 == expectedSHA && current.draft_count == 1
      if importedSource && current.draft_sent == approved && current.delegation_count == (approved ? 1 : 0) &&
          (approved ? !current.turn_id.isEmpty && current.turn_status == "done" : current.turn_id.isEmpty) {
        let evidence = XCTAttachment(data: try JSONEncoder().encode(current), uniformTypeIdentifier: "public.json")
        evidence.name = approved ? "engines-after-approval" : "engines-before-approval"
        evidence.lifetime = .keepAlways
        add(evidence)
        return
      }
      RunLoop.current.run(until: Date().addingTimeInterval(0.2))
    } while ProcessInfo.processInfo.systemUptime < deadline
    let observed = String(decoding: try JSONEncoder().encode(current), as: UTF8.self)
    XCTFail("Engine receipts did not match the reviewed stage: " + observed)
  }

  private func readFixture(_ url: URL) throws -> EngineEvidence {
    let reply = expectation(description: "read-only engine evidence")
    var payload: Data?
    let task = URLSession.shared.dataTask(with: url) { data, response, error in
      defer { reply.fulfill() }
      if error == nil, (response as? HTTPURLResponse)?.statusCode == 200 {
        payload = data
      }
    }
    task.resume()
    if XCTWaiter.wait(for: [reply], timeout: 3) != .completed {
      task.cancel()
    }
    return try JSONDecoder().decode(EngineEvidence.self, from: XCTUnwrap(payload))
  }

  private func record(_ app: XCUIApplication, _ name: String) {
    let image = XCTAttachment(screenshot: app.screenshot())
    image.name = name
    image.lifetime = .keepAlways
    add(image)
    let tree = XCTAttachment(string: app.debugDescription)
    tree.name = name + "-accessibility"
    tree.lifetime = .keepAlways
    add(tree)
  }

  override func tearDownWithError() throws {
    let app = XCUIApplication()
    if (testRun?.failureCount ?? 0) > 0 && app.state == .runningForeground {
      record(app, "native-desktop-peer-failure")
    }
    app.terminate()
  }
}

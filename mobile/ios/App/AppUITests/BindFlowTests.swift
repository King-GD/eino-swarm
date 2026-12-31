import XCTest

/// Drives the packaged Capacitor app on a simulator. Put the mint from
/// POST /api/remote/offer on the simulator pasteboard first:
/// `xcrun simctl pbcopy booted < offer.txt`
final class BindFlowTests: XCTestCase {
  /// Use an isolated, English simulator with the scripted device grant,
  /// no paired PCs, and microphone permission denied before the test.
  func testLiveCallFromWaitingPageWithoutMicrophoneAccess() throws {
    continueAfterFailure = false
    let app = XCUIApplication()
    app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
    app.launch()
    let waiting = app.staticTexts["Waiting for a computer"].firstMatch
    XCTAssertTrue(waiting.waitForExistence(timeout: 12))
    let entry = app.buttons["Live call"].firstMatch
    XCTAssertTrue(entry.waitForExistence(timeout: 8))
    entry.tap()
    let start = app.buttons["Start call"].firstMatch
    XCTAssertTrue(start.waitForExistence(timeout: 5))
    let ready = XCTAttachment(screenshot: app.screenshot())
    ready.name = "Live call before microphone consent"
    ready.lifetime = .keepAlways
    add(ready)
    start.tap()
    let denied = app.staticTexts.matching(NSPredicate(format: "label CONTAINS 'Allow microphone access'")).firstMatch
    XCTAssertTrue(denied.waitForExistence(timeout: 8))
    XCTAssertTrue(app.buttons["Try again"].firstMatch.exists)
    XCTAssertFalse(app.buttons["Share screen"].firstMatch.exists)
    let shot = XCTAttachment(screenshot: app.screenshot())
    shot.name = "Live call microphone permission denied"
    shot.lifetime = .keepAlways
    add(shot)
    app.buttons["Close"].firstMatch.tap()
    XCTAssertTrue(waiting.waitForExistence(timeout: 5))
    XCTAssertTrue(entry.exists)
  }
  func testNativeIOSMenuHidesAndroidUpdateCheck() throws {
    let app = XCUIApplication()
    app.launch()

    let menu = app.buttons["Menu"]
    if !menu.waitForExistence(timeout: 3) {
      if app.buttons["Sign in"].waitForExistence(timeout: 10) && !app.buttons["Other ways"].exists {
        app.buttons["User center"].firstMatch.tap(withNumberOfTaps: 3, numberOfTouches: 1)
        XCTAssertTrue(app.buttons["Close"].firstMatch.waitForExistence(timeout: 5))
        app.buttons["Close"].firstMatch.tap()
      }
      let otherWays = app.buttons["Other ways"]
      if otherWays.exists { otherWays.tap() }
      let connect = app.buttons["Connect a model"]
      XCTAssertTrue(connect.waitForExistence(timeout: 12), "fresh iOS install did not reach the scan screen")
      connect.tap()

      let baseURL = app.textFields["Base URL"]
      XCTAssertTrue(baseURL.waitForExistence(timeout: 5), "model form did not open")
      baseURL.tap()
      baseURL.typeText("http://127.0.0.1:1/v1")
      XCTAssertEqual(baseURL.value as? String, "http://127.0.0.1:1/v1")
      // iOS 26 exposes the accessory checkmark as "selected", rather than "Done".
      let dismissKeyboard = try XCTUnwrap(app.toolbars.buttons.allElementsBoundByIndex.last)
      XCTAssertTrue(dismissKeyboard.isHittable)
      dismissKeyboard.tap()
      XCTAssertTrue(app.keyboards.firstMatch.waitForNonExistence(timeout: 3), "the accessory must dismiss the keyboard")
      // The provider visibility fields can put Save below a small phone viewport.
      app.webViews.firstMatch.swipeUp()
      app.webViews.buttons["Save"].tap()
      let settings = app.buttons["Device settings"]
      XCTAssertTrue(settings.waitForExistence(timeout: 5))
      XCTAssertFalse(app.buttons["Chat"].exists)
      settings.tap()
      let toggle = app.descendants(matching: .any)["Show Chat tab"].firstMatch
      XCTAssertTrue(toggle.waitForExistence(timeout: 5))
      XCTAssertTrue(app.buttons["Models"].waitForExistence(timeout: 5))
      XCTAssertTrue(app.descendants(matching: .any)["Personal speech"].firstMatch.exists)
      let shot = XCTAttachment(screenshot: app.screenshot())
      shot.name = "Device settings with Chat off"
      shot.lifetime = .keepAlways
      add(shot)
      toggle.tap()
      app.buttons["Close"].firstMatch.tap()
      XCTAssertTrue(app.buttons["Chat"].firstMatch.waitForExistence(timeout: 5))
    }
    XCTAssertTrue(menu.waitForExistence(timeout: 8), "local chat did not open")
    menu.tap()
    XCTAssertTrue(app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH 'Version '")).firstMatch.waitForExistence(timeout: 5), "menu did not open")
    XCTAssertTrue(app.menuItems["Device settings"].exists)
    XCTAssertFalse(app.menuItems["Models"].exists)
    XCTAssertFalse(app.descendants(matching: .any).matching(NSPredicate(format: "label == 'Check for updates'")).firstMatch.exists, "iOS menu offered the Android installer")
    let menuScreenshot = XCTAttachment(screenshot: app.screenshot())
    menuScreenshot.name = "iOS menu without Android update check"
    menuScreenshot.lifetime = .keepAlways
    add(menuScreenshot)
  }

  func testPairedLinuxHostUpdateSurvivesReconnect() throws {
    try checkHostUpdate(manual: false)
  }

  func testPairedMacHostUpdateFromMenu() throws {
    try checkHostUpdate(manual: true)
  }

  func testPairedWindowsHostUpdateFromMenu() throws {
    try checkHostUpdate(manual: true, versions: "1.2.3 → 1.3.0")
  }

  private func checkHostUpdate(manual: Bool, versions: String = "1.2.3 → 1.2.4") throws {
    continueAfterFailure = false
    let app = XCUIApplication()
    app.launch()
    if manual { XCTAssertTrue(app.buttons["Stop"].waitForExistence(timeout: 12)) }
    let back = app.buttons["Back"]
    if back.waitForExistence(timeout: 5) { back.tap() }
    let notice = app.staticTexts["Update available on Walkthrough PC · " + versions]
    if !manual { XCTAssertTrue(notice.waitForExistence(timeout: 12)) }
    XCTAssertTrue(app.buttons["Menu"].waitForExistence(timeout: 8))
    if manual { XCTAssertFalse(notice.exists) }
    app.buttons["Menu"].tap()
    let check = app.descendants(matching: .any)["Check this host for updates"].firstMatch
    XCTAssertTrue(check.waitForExistence(timeout: 5))
    XCTAssertFalse(app.descendants(matching: .any)["Check for updates"].firstMatch.exists)
    if manual { check.tap() } else { app.buttons["Close"].tap() }
    XCTAssertTrue(notice.waitForExistence(timeout: 12), "the packaged app must show the selected host's version offer")

    app.buttons["Update this host"].tap()
    XCTAssertTrue(app.staticTexts["Update Walkthrough PC?"].waitForExistence(timeout: 5))
    XCTAssertTrue(app.staticTexts[versions].exists)
    addHostUpdateScreenshot(app, "Confirmed host and version")
    app.buttons["Confirm update"].tap()

    let restoring = app.staticTexts["Waiting for the host to finish restoring…"]
    let completed = app.staticTexts["Host update complete"]
    XCTAssertTrue(restoring.waitForExistence(timeout: 12), "the replacement must be observed before reporting completion")
    XCTAssertFalse(completed.exists)
    addHostUpdateScreenshot(app, "Host restoring after reconnect")
    XCTAssertTrue(completed.waitForExistence(timeout: 12))
    addHostUpdateScreenshot(app, "Host update complete")
  }

  private func addHostUpdateScreenshot(_ app: XCUIApplication, _ title: String) {
    let attachment = XCTAttachment(screenshot: app.screenshot())
    attachment.name = title
    attachment.lifetime = .keepAlways
    add(attachment)
  }

  func testPasteBindListsTheSeedConversation() throws {
    let app = XCUIApplication()
    app.launch()

    let field = app.textViews["Pairing URI"]
    if field.waitForExistence(timeout: 4) {
      field.tap()
      field.press(forDuration: 1.2)
      let paste = app.menuItems["Paste"].firstMatch
      try XCTSkipIf(!paste.waitForExistence(timeout: 4), "simulator pasteboard empty — pbcopy a pairlink URI")
      paste.tap()
      app.buttons["Paste and bind"].tap()
    }

    // A live or last thread opens immediately; the inbox is behind Back.
    let path = app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH 'path='")).firstMatch
    let back = app.buttons["Back"]
    let deadline = Date().addingTimeInterval(25)
    var landed = false
    while Date() < deadline {
      if path.exists || back.exists {
        landed = true
        break
      }
      RunLoop.current.run(until: Date().addingTimeInterval(0.2))
    }
    XCTAssertTrue(landed, "bind did not reach the home screen or a thread")
    if back.exists {
      back.tap()
    }
    XCTAssertTrue(path.waitForExistence(timeout: 8), "bind did not reach the home screen")
    // WKWebView exposes the Recent row as a Button, not a StaticText.
    let seed = app.buttons.matching(NSPredicate(format: "label CONTAINS 'sim-flow'")).firstMatch
    XCTAssertTrue(seed.waitForExistence(timeout: 8), "seed conversation missing after bind")

    // Starting is its own screen now: the inbox only reads and finds.
    let newChat = app.buttons["New chat"].firstMatch
    XCTAssertTrue(newChat.waitForExistence(timeout: 4), "New chat missing on the inbox")
    newChat.tap()
    let compose = app.textFields["New message"]
    XCTAssertTrue(compose.waitForExistence(timeout: 4), "compose field missing")
    compose.tap()
    compose.typeText("sim-ios")
    app.buttons["Start"].tap()
    XCTAssertTrue(app.buttons["Back"].waitForExistence(timeout: 15), "start did not open a thread")
    let action = app.buttons.matching(
      NSPredicate(format: "label == 'Stop' OR label == 'Follow-up' OR label == 'Send'")
    ).firstMatch
    XCTAssertTrue(action.waitForExistence(timeout: 12), "thread actions missing after start")
  }
}

// Disposable English simulator with the packaged walkthrough host and a
// test page open in Safari. Exercise the real system sheet and shared group.
extension BindFlowTests {
  func testShareFromSafari() throws {
    continueAfterFailure = false
    let app = XCUIApplication()
    app.launch()
    XCTAssertTrue(app.buttons["Back"].waitForExistence(timeout: 15))
    let safari = XCUIApplication(bundleIdentifier: "com.apple.mobilesafari")
    func chooseZwai() {
      safari.activate()
      let share = safari.buttons["Share"].firstMatch
      XCTAssertTrue(share.waitForExistence(timeout: 10))
      share.tap()
      let target = safari.descendants(matching: .any)["zwai"].firstMatch
      if !target.waitForExistence(timeout: 3) {
        let more = safari.buttons["More"].firstMatch
        XCTAssertTrue(more.waitForExistence(timeout: 4), safari.debugDescription)
        more.tap()
      }
      XCTAssertTrue(target.waitForExistence(timeout: 5), safari.debugDescription)
      target.tap()
    }
    chooseZwai()
    let save = safari.buttons["Save draft"].firstMatch
    XCTAssertTrue(save.waitForExistence(timeout: 8), safari.debugDescription)
    let project = safari.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Project,'")).firstMatch
    XCTAssertTrue(project.waitForExistence(timeout: 5), safari.debugDescription)
    let choice = project.label.contains("Field notes") ? "Platform" : "Field notes"
    project.tap()
    safari.descendants(matching: .any)[choice].firstMatch.tap()
    if !save.isHittable { safari.navigationBars.buttons.firstMatch.tap() }
    XCTAssertTrue(save.isEnabled)
    let url = try XCTUnwrap(safari.textViews["Message"].value as? String)
    XCTAssertTrue(url.hasPrefix("http"))
    let sheet = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
    sheet.name = "Share destination"
    sheet.lifetime = .keepAlways
    add(sheet)
    save.tap()
    XCTAssertTrue(save.waitForNonExistence(timeout: 5))
    app.activate()
    XCTAssertTrue(app.buttons["Discard"].waitForExistence(timeout: 8), app.debugDescription)
    let draft = XCTAttachment(screenshot: app.screenshot())
    draft.name = "Received draft"
    draft.lifetime = .keepAlways
    add(draft)
    app.buttons["Send"].firstMatch.tap()
    XCTAssertTrue(app.buttons["Open conversation"].waitForExistence(timeout: 8))
    let result = app.descendants(matching: .any)
    XCTAssertTrue(result.matching(NSPredicate(format: "label CONTAINS %@", choice)).firstMatch.exists, app.debugDescription)
    app.buttons["Open conversation"].tap()
    XCTAssertTrue(app.staticTexts[url].firstMatch.waitForExistence(timeout: 5), app.debugDescription)
    chooseZwai()
    XCTAssertTrue(safari.buttons["Project, " + choice].waitForExistence(timeout: 5))
    safari.buttons["Cancel"].firstMatch.tap()
  }
}

#!/usr/bin/env python3
"""Copy the current native app into a disposable offline layout test fixture."""
from pathlib import Path
import json
import os
import shutil
import tempfile
from urllib.parse import urlsplit

mobile = Path(__file__).resolve().parents[1]
scenario = os.environ.get("IOS_LAYOUT_SCENARIO", "ios-wait-layout.swift")
scenario_file = mobile / "e2e" / scenario
if Path(scenario).name != scenario or not scenario.endswith(".swift") or not scenario_file.is_file():
    raise SystemExit("IOS_LAYOUT_SCENARIO must name a reviewed e2e Swift file")
gateway = os.environ.get("IOS_LAYOUT_GATEWAY_ORIGIN", "")
if gateway:
    try:
        origin = urlsplit(gateway)
        valid = (origin.scheme == "http" and origin.hostname in ("127.0.0.1", "localhost", "::1")
                 and origin.path in ("", "/") and not origin.query and not origin.fragment
                 and not origin.username and not origin.password and origin.port is not None and origin.port > 0)
    except ValueError:
        valid = False
    if not valid:
        raise SystemExit("IOS_LAYOUT_GATEWAY_ORIGIN must be a loopback origin with an explicit port")
    if os.environ.get("IOS_LAYOUT_PRESERVE_PUBLIC") != "1":
        raise SystemExit("Account fixtures must preserve packaged public bytes")
    gateway = gateway.rstrip("/")
scenario_source = scenario_file.read_text()
phone_mode = os.environ.get("IOS_LAYOUT_PHONE_MODE", "")
if phone_mode not in ("", "account", "local"):
    raise SystemExit("IOS_LAYOUT_PHONE_MODE must be account or local")
if "__ZWAI_GATEWAY_FIXTURE_ORIGIN__" in scenario_source:
    if not gateway:
        raise SystemExit("The account scenario needs a loopback origin")
    scenario_source = scenario_source.replace("__ZWAI_GATEWAY_FIXTURE_ORIGIN__", gateway)
speech_observer = os.environ.get("IOS_LAYOUT_SPEECH_OBSERVER", "")
if speech_observer not in ("", "1"):
    raise SystemExit("IOS_LAYOUT_SPEECH_OBSERVER must be 1 when enabled")
if speech_observer and (not gateway or os.environ.get("IOS_LAYOUT_PRESERVE_PUBLIC") != "1"):
    raise SystemExit("The passive speech observer requires a loopback gateway and preserved public bytes")
observer_source = ""
if speech_observer:
    observer_file = mobile / "e2e/account-fixture/speech-observer.js"
    observer_source = observer_file.read_text().replace("__ZWAI_SPEECH_FIXTURE_ORIGIN__", gateway)
public = Path(os.environ.get("IOS_LAYOUT_PUBLIC", str(mobile / "ios/App/App/public")))
if not (public / "index.html").is_file():
    raise SystemExit("Run npm run build and npx cap copy ios first")
fixture = Path(tempfile.mkdtemp(prefix="zwai-ios-layout-"))
shutil.copytree(mobile / "ios", fixture / "mobile/ios")
(fixture / "mobile/node_modules").symlink_to(mobile / "node_modules", target_is_directory=True)
index = fixture / "mobile/ios/App/App/public/index.html"
if "IOS_LAYOUT_PUBLIC" in os.environ:
    shutil.rmtree(index.parent)
    shutil.copytree(public, index.parent)
query = os.environ.get("IOS_LAYOUT_QUERY", "/?mock=1&tick=0")
locale = os.environ.get("IOS_LAYOUT_LOCALE", "en")
if locale not in ("en", "zh"):
    raise SystemExit("IOS_LAYOUT_LOCALE must be en or zh")
bootstrap = ('history.replaceState(null,"",' + json.dumps(query) + ');'
             'localStorage.setItem("zwai.phone.locale",' + json.dumps(locale) + ');')
if phone_mode:
    bootstrap += 'localStorage.setItem("zwai.phone.mode",' + json.dumps(phone_mode) + ');'
if gateway:
    bootstrap += 'localStorage.setItem("zwai.phone.gateway.origin",' + json.dumps(gateway) + ');'
if observer_source:
    bootstrap += "\n" + observer_source
if os.environ.get("IOS_LAYOUT_PRESERVE_PUBLIC") == "1":
    # A signed IPA's web bytes can be used unchanged in the simulator. Only
    # this private native wrapper selects offline input before the first page.
    bridge = fixture / "mobile/ios/App/App/BridgeViewController.swift"
    body = bridge.read_text()
    marker = "        super.capacitorDidLoad()"
    if body.count(marker) != 1:
        raise SystemExit("The private bridge needs exactly one bootstrap boundary")
    body = body.replace("import UIKit", "import UIKit\nimport WebKit", 1)
    body = body.replace(marker, marker + '\n        webView?.configuration.userContentController.addUserScript(WKUserScript(source: '
                        + json.dumps(bootstrap) + ', injectionTime: .atDocumentStart, forMainFrameOnly: true))', 1)
    bridge.write_text(body)
else:
    index.write_text(index.read_text().replace("<head>", "<head><script>" + bootstrap + "</script>", 1))
if scenario == "ios-resume-broken-pipe.swift":
    # Inject into the private packaged app so the kernel delivers SIGPIPE at
    # the same foreground boundary as the reported exit.
    bridge = fixture / "mobile/ios/App/App/BridgeViewController.swift"
    body = bridge.read_text()
    marker = "        super.viewDidLoad()"
    if body.count(marker) != 1:
        raise SystemExit("The private broken pipe probe needs exactly one view load boundary")
    probe = '''
        NotificationCenter.default.addObserver(self, selector: #selector(armBrokenPipeProbe),
            name: UIApplication.didEnterBackgroundNotification, object: nil)
'''
    bridge.write_text(body.replace("import UIKit", "import UIKit\nimport Darwin", 1)
                      .replace(marker, marker + probe, 1) + '''
extension BridgeViewController {
    @objc private func armBrokenPipeProbe() {
        NotificationCenter.default.removeObserver(self,
            name: UIApplication.didEnterBackgroundNotification, object: nil)
        NotificationCenter.default.addObserver(self, selector: #selector(probeBrokenPipe),
            name: UIApplication.willEnterForegroundNotification, object: nil)
    }

    @objc private func probeBrokenPipe() {
        var descriptors: [Int32] = [-1, -1]
        precondition(pipe(&descriptors) == 0)
        precondition(close(descriptors[0]) == 0)
        defer { _ = close(descriptors[1]) }
        var byte: UInt8 = 0
        let written = write(descriptors[1], &byte, 1)
        precondition(written == -1 && errno == EPIPE)
        webView?.evaluateJavaScript("""
            document.body.insertAdjacentHTML('afterbegin', '<p>Foreground write returned EPIPE</p>')
            """)
    }
}
''')
(fixture / "mobile/ios/App/AppUITests/BindFlowTests.swift").write_text(scenario_source)
print(fixture)

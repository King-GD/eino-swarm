import { createHash } from "node:crypto"
import { existsSync, readFileSync } from "node:fs"
import path from "node:path"
import { fileURLToPath } from "node:url"
import { describe, expect, it } from "vitest"

const root = path.dirname(fileURLToPath(import.meta.url))
const leakedHost = /aigateway|example\.test|127\.0\.0\.1|localhost:\d+/

function read(rel: string): string {
  return readFileSync(path.join(root, rel), "utf8")
}

describe("native phone apps", () => {
  it("ships both realtime bridges with explicit background screen sharing", () => {
    expect(read("capacitor.config.ts")).toContain('loggingBehavior: "none"')
    const android = "android/app/src/main/"
    const manifest = read(android + "AndroidManifest.xml")
    expect(manifest).toMatch(/RealtimeShareService"[^>]*android:exported="false"[^>]*android:foregroundServiceType="mediaProjection\|microphone"/)
    for (const permission of ["FOREGROUND_SERVICE", "FOREGROUND_SERVICE_MEDIA_PROJECTION", "FOREGROUND_SERVICE_MICROPHONE", "POST_NOTIFICATIONS"]) {
      expect(manifest).toContain('android.permission.' + permission + '"')
    }
    expect(read(android + "java/com/lubyruffy/zwai/MainActivity.java")).toContain("registerPlugin(RealtimePlugin.class)")
    const realtime = read(android + "java/com/lubyruffy/zwai/RealtimePlugin.java")
    const share = realtime.slice(realtime.indexOf("void startScreen("), realtime.indexOf("void screenGrant("))
    expect(share).toContain('requestPermissionForAlias("notice"')
    expect(share).toContain('getPermissionState("notice") == PermissionState.PROMPT')
    expect(share).toContain('manager.createScreenCaptureIntent()')
    const app = "ios/App/App/"
    const info = read(app + "Info.plist")
    expect(info).toMatch(/UIBackgroundModes<\/key>\s*<array>\s*<string>audio<\/string>/)
    for (const usage of ["Camera", "Microphone"]) {
      expect(info).toMatch(new RegExp("NS" + usage + "UsageDescription</key>\\s*<string>[^<]*live calls"))
    }
    expect(read(app + "BridgeViewController.swift")).toContain("registerPluginInstance(realtimePlugin)")
    expect(read("ios/App/App.xcodeproj/project.pbxproj")).toContain("RealtimePlugin.swift in Sources")
  })

  it("ships an iOS app that asks for the camera to scan a pairing QR", () => {
    const plistPath = path.join(root, "ios/App/App/Info.plist")
    expect(existsSync(plistPath), "ios project missing — cap add ios").toBe(true)
    const plist = read("ios/App/App/Info.plist")
    expect(plist).toMatch(/NSCameraUsageDescription/)
    expect(plist).toMatch(/NSMicrophoneUsageDescription/)
    // The camera component links the photo library. App Store processing
    // rejects the binary when those purpose strings are absent, even though
    // this app only requests the camera.
    expect(plist).toMatch(/NSPhotoLibraryUsageDescription/)
    expect(plist).toMatch(/NSPhotoLibraryAddUsageDescription/)
    expect(plist).toMatch(/NSAllowsArbitraryLoads/)
    expect(plist).not.toMatch(leakedHost)
    const pbx = read("ios/App/App.xcodeproj/project.pbxproj")
    expect(pbx).toMatch(/PRODUCT_BUNDLE_IDENTIFIER = com\.lubyruffy\.zwai/)
    expect(pbx).toMatch(/IPHONEOS_DEPLOYMENT_TARGET = 15\.0/)
    expect(pbx).not.toMatch(/IPHONEOS_DEPLOYMENT_TARGET = 14\.0/)
    const spm = read("ios/App/CapApp-SPM/Package.swift")
    expect(spm).toMatch(/CapacitorCamera/)
    expect(spm).toMatch(/CapacitorApp/)
    expect(spm).toMatch(/CapacitorBrowser/)
    expect(spm).toMatch(/\.iOS\(\.v15\)/)
    expect(spm).not.toMatch(leakedHost)
  })

  it("explains the iOS local network permission needed for paired direct connections", () => {
    const plist = read("ios/App/App/Info.plist")
    expect(plist).toMatch(/<key>NSLocalNetworkUsageDescription<\/key>\s*<string>[^<]*paired computer[^<]*<\/string>/)
  })

  it("ships an Android app that asks for the camera to scan a pairing QR", () => {
    const manifestPath = path.join(root, "android/app/src/main/AndroidManifest.xml")
    expect(existsSync(manifestPath), "android project missing — cap add android").toBe(true)
    const manifest = read("android/app/src/main/AndroidManifest.xml")
    expect(manifest).toMatch(/android\.permission\.CAMERA/)
    expect(manifest).toMatch(/android\.permission\.RECORD_AUDIO/)
    expect(manifest).toMatch(/android\.permission\.MODIFY_AUDIO_SETTINGS/)
    expect(manifest).toMatch(/android\.hardware\.microphone" android:required="false"/)
    expect(manifest).toMatch(/android\.permission\.REQUEST_INSTALL_PACKAGES/)
    expect(manifest).toMatch(/usesCleartextTraffic="true"/)
    expect(manifest).toMatch(/enableOnBackInvokedCallback="true"/)
    expect(manifest).not.toMatch(leakedHost)
    const gradle = read("android/app/build.gradle")
    expect(gradle).toMatch(/applicationId ["']com\.lubyruffy\.zwai["']/)
    expect(gradle).not.toMatch(leakedHost)
  })

  it("ships an Android release build that reads version and signing from outside the tree", () => {
    // A password or version baked into build.gradle would ship in git and
    // freeze Play versionCode at 1. CLI injects both; the file only reads.
    const gradle = read("android/app/build.gradle")
    expect(gradle).toMatch(/zwaiVersionName/)
    expect(gradle).toMatch(/zwaiVersionCode/)
    expect(gradle).toMatch(/ANDROID_VERSION/)
    expect(gradle).toMatch(/ANDROID_VERSION_CODE/)
    expect(gradle).toMatch(/signingConfigs/)
    expect(gradle).toMatch(/ANDROID_KEYSTORE/)
    expect(gradle).toMatch(/keystore\.properties/)
    expect(gradle).toMatch(/signingConfigs\.debug/)
    expect(gradle).not.toMatch(/storePassword\s+["'][^"']+["']/)
    expect(gradle).not.toMatch(/keyPassword\s+["'][^"']+["']/)
    expect(gradle).not.toMatch(/storeFile\s+file\(["'][^"']+["']\)/)
    expect(gradle).not.toMatch(leakedHost)

    const ignore = read("android/.gitignore") + "\n" + readFileSync(path.join(root, "../.gitignore"), "utf8")
    expect(ignore).toMatch(/keystore\.properties/)
    expect(ignore).toMatch(/\*\.jks/)
    expect(ignore).toMatch(/\*\.keystore/)

    const makefile = readFileSync(path.join(root, "../Makefile"), "utf8")
    expect(makefile).toMatch(/mobile-android-release/)
    const pkg = JSON.parse(read("package.json"))
    expect(pkg.scripts["cap:android-release"]).toMatch(/android-release/)
  })

  it("never reports root for an unavailable or throwing Back hook", () => {
    const java = read("android/app/src/main/java/com/lubyruffy/zwai/MainActivity.java")
    const source = java.match(/evaluateJavascript\(\s*"([^"]+)"/)?.[1]
    expect(source).toBeTruthy()
    const evaluate = new Function("window", `return ${source}`)
    expect(evaluate({ __zwaiAndroidBack: () => false })).toBe(false)
    expect(evaluate({ __zwaiAndroidBack: () => true })).toBe(true)
    for (const hook of [undefined, () => undefined, () => 0, () => { throw Error() }]) {
      expect(evaluate({ __zwaiAndroidBack: hook })).not.toBe(false)
    }
  })

  it("asks the page before Android back finishes the activity", () => {
    // A conversation is React state. WebView history stays empty, so the
    // activity back dispatcher must not finish until the page says it is
    // on the inbox or the unbound scan screen.
    const java = read("android/app/src/main/java/com/lubyruffy/zwai/MainActivity.java")
    const hook = read("src/lib/android-back.ts").match(/ANDROID_BACK_HOOK = "([^"]+)"/)?.[1]
    expect(hook).toBeTruthy()
    expect(java).toContain(hook)
    expect(java).toMatch(/OnBackPressedCallback/)
    expect(java).toMatch(/evaluateJavascript/)
    expect(java).toMatch(/setEnabled\(false\)/)
    expect(java).toMatch(/postDelayed/)
    expect(java).toMatch(/removeCallbacks/)
    const finishes = java.split("finish()").length - 1
    expect(finishes).toBe(1)
    expect(java).toMatch(/private void leaveApp[\s\S]*finish\(\)/)
    const registered = java.indexOf("registerPlugin(AppUpdatePlugin.class)")
    const streaming = java.indexOf("registerPlugin(StreamBodyPlugin.class)")
    const bridge = java.indexOf("super.onCreate")
    expect(registered).toBeGreaterThan(-1)
    expect(streaming).toBeGreaterThan(registered)
    expect(bridge).toBeGreaterThan(streaming)
    const plugin = read("android/app/src/main/java/com/lubyruffy/zwai/AppUpdatePlugin.java")
    expect(plugin).toMatch(/setInstanceFollowRedirects\(false\)/)
    expect(plugin).toMatch(/LubyRuffy\/eino-swarm/)
    expect(plugin).toMatch(/release-assets\.githubusercontent\.com/)
    expect(plugin).toMatch(/\.fileprovider/)
    expect(plugin).toMatch(/ClipData/)
    expect(plugin).toMatch(/allowed\(current, hop == 0\)/)
    expect(plugin).toMatch(/REQUEST_INSTALL_PACKAGES|install_permission|ACTION_MANAGE_UNKNOWN_APP_SOURCES/)
    const gradle = read("android/app/capacitor.build.gradle")
    expect(gradle).toMatch(/capacitor-app/)
    expect(gradle).toMatch(/capacitor-browser/)
  })

  it("streams a model completion instead of waiting for the whole POST", () => {
    // CapacitorHttp's data task returns the body in one piece. The completion
    // has its own reader so the transcript moves while the model is still talking.
    const swift = read("ios/App/App/StreamBodyPlugin.swift")
    expect(swift).toMatch(/URLSessionDataDelegate/)
    expect(swift).toMatch(/didReceive data: Data/)
    expect(swift).toMatch(/timeoutIntervalForRequest/)
    expect(swift).toMatch(/httpMethod = "POST"/)
    expect(swift).toMatch(/willPerformHTTPRedirection/)
    expect(swift).toMatch(/completionHandler\(nil\)/)
    const bridge = read("ios/App/App/BridgeViewController.swift")
    expect(bridge).toMatch(/registerPluginInstance\(StreamBodyPlugin\(\)\)/)
    const storyboard = read("ios/App/App/Base.lproj/Main.storyboard")
    expect(storyboard).toMatch(/customClass="BridgeViewController"/)
    expect(storyboard).toMatch(/customModule="App"/)
    const pbx = read("ios/App/App.xcodeproj/project.pbxproj")
    expect(pbx).toMatch(/StreamBodyPlugin\.swift in Sources/)
    expect(pbx).toMatch(/BridgeViewController\.swift in Sources/)
    const java = read("android/app/src/main/java/com/lubyruffy/zwai/StreamBodyPlugin.java")
    expect(java).toMatch(/HttpURLConnection/)
    expect(java).toMatch(/setReadTimeout/)
    expect(java).toMatch(/setRequestMethod\("POST"\)/)
    expect(java).toMatch(/setInstanceFollowRedirects\(false\)/)
    expect(java).toMatch(/notifyListeners\("chunk"/)
    expect(java).toMatch(/"https"\.equals\(protocol\)/)
  })

  it("registers the Wi-Fi TLS bridge before either native webview starts", () => {
    const bridge = read("ios/App/App/BridgeViewController.swift")
    expect(bridge).toContain("registerPluginInstance(pairlinkLANPlugin)")
    expect(read("ios/App/App.xcodeproj/project.pbxproj")).toContain("PairlinkLANPlugin.swift in Sources")
    const main = read("android/app/src/main/java/com/lubyruffy/zwai/MainActivity.java")
    expect(main).toMatch(/registerPlugin\(PairlinkLANPlugin\.class\)[\s\S]*super\.onCreate/)
    expect(read("android/app/src/main/AndroidManifest.xml")).toContain("android.permission.ACCESS_NETWORK_STATE")
  })

  it("does not compile a hub URL into the Capacitor config", () => {
    const cfg = read("capacitor.config.ts")
    expect(cfg).toMatch(/cleartext:\s*true/)
    expect(cfg).not.toMatch(/https?:\/\//)
    expect(cfg).not.toMatch(leakedHost)
  })

  it("ships the zwai mark as the launcher, not Capacitor's cyan lattice", () => {
    const ios = readBin("ios/App/App/Assets.xcassets/AppIcon.appiconset/AppIcon-512@2x.png")
    expect(pngSize(ios)).toEqual([1024, 1024])
    const android = readBin("android/app/src/main/res/mipmap-xxxhdpi/ic_launcher.png")
    expect(pngSize(android)).toEqual([192, 192])
    const splash = readBin("ios/App/App/Assets.xcassets/Splash.imageset/splash-2732x2732.png")
    expect(pngSize(splash)).toEqual([2732, 2732])
    // Hashes of the cap add defaults. A re-add that restores those files
    // is a product bug: the home screen would show someone else's logo.
    expect(sha256(ios)).not.toBe(
      "29e4777e319de3ee5a52c3a8004ec19d0568414004257e36d7c94a077d71c93b",
    )
    expect(sha256(android)).not.toBe(
      "87cb2f2ffe992652bb4fa768c73719a37b5852ab17fbf8e170e888f7a42b0761",
    )
    expect(sha256(splash)).not.toBe(
      "1b5002b74a5500e697298ced06ca2811ac33f2771f236f3c720ff23243890530",
    )
  })
})

function readBin(rel: string): Buffer {
  return readFileSync(path.join(root, rel))
}

function pngSize(buf: Buffer): [number, number] {
  if (buf[0] !== 0x89 || buf[1] !== 0x50) {
    throw new Error("not a png")
  }
  return [buf.readUInt32BE(16), buf.readUInt32BE(20)]
}

function sha256(buf: Buffer): string {
  return createHash("sha256").update(buf).digest("hex")
}

// Minimal status-bar helper for the Claude Bed daemon.
//
// Talks to the daemon over a Unix domain socket (ctl.sock) for status and
// pairing. No network access, no login item installation — just a menu.
import Cocoa
import Foundation

let SOCK = (NSString("~/.config/iphone-cli-bridge/ctl.sock") as String as NSString).expandingTildeInPath

func ctlCall(op: String) -> [String: Any]? {
  let fd = socket(AF_UNIX, SOCK_STREAM, 0)
  guard fd >= 0 else { return nil }
  defer { close(fd) }
  var addr = sockaddr_un()
  addr.sun_family = sa_family_t(AF_UNIX)
  SOCK.withCString { p in
    withUnsafeMutableBytes(of: &addr.sun_path) { dst in
      let n = min(strlen(p), dst.count - 1)
      memcpy(dst.baseAddress, p, n)
    }
  }
  let sz = socklen_t(MemoryLayout<sockaddr_un>.size)
  let r = withUnsafePointer(to: &addr) {
    $0.withMemoryRebound(to: sockaddr.self, capacity: 1) { connect(fd, $0, sz) }
  }
  guard r >= 0 else { return nil }
  let msg = "{\"op\":\"\(op)\"}\n"
  _ = msg.withCString { write(fd, $0, strlen($0)) }
  var buf = [UInt8](repeating: 0, count: 16384)
  let n = read(fd, &buf, buf.count)
  guard n > 0 else { return nil }
  let data = Data(bytes: buf, count: n)
  return try? JSONSerialization.jsonObject(with: data) as? [String: Any]
}

class AppDelegate: NSObject, NSApplicationDelegate {
  var statusItem: NSStatusItem!
  var timer: Timer?

  func applicationDidFinishLaunching(_ note: Notification) {
    NSApp.setActivationPolicy(.accessory)
    statusItem = NSStatusBar.system.statusItem(withLength: NSStatusItem.variableLength)
    statusItem.button?.title = "🛏"
    rebuildMenu(enabled: false, listen: "loading…", sessions: 0)
    refresh()
    timer = Timer.scheduledTimer(withTimeInterval: 5, repeats: true) { _ in self.refresh() }
  }

  func refresh() {
    guard let r = ctlCall(op: "status") else {
      rebuildMenu(enabled: false, listen: "daemon not running", sessions: 0)
      statusItem.button?.title = "🛏‼️"
      return
    }
    let enabled = r["enabled"] as? Bool ?? false
    let listen  = r["listen_addr"] as? String ?? "?"
    let sessions = r["sessions"] as? Int ?? 0
    statusItem.button?.title = enabled ? "🛏" : "🛏(off)"
    rebuildMenu(enabled: enabled, listen: listen, sessions: sessions)
  }

  func rebuildMenu(enabled: Bool, listen: String, sessions: Int) {
    let menu = NSMenu()
    menu.addItem(NSMenuItem(title: enabled ? "Bridge running" : "Bridge off", action: nil, keyEquivalent: ""))
    menu.addItem(NSMenuItem(title: "\(listen) · \(sessions) sessions", action: nil, keyEquivalent: ""))
    menu.addItem(NSMenuItem.separator())
    let pairItem = NSMenuItem(title: "Pair new device…", action: #selector(pair), keyEquivalent: "p")
    pairItem.target = self
    menu.addItem(pairItem)
    menu.addItem(NSMenuItem.separator())
    let quitItem = NSMenuItem(title: "Quit menubar", action: #selector(NSApp.terminate(_:)), keyEquivalent: "q")
    menu.addItem(quitItem)
    statusItem.menu = menu
  }

  @objc func pair() {
    guard let r = ctlCall(op: "pair") else {
      let a = NSAlert()
      a.messageText = "daemon not running"
      a.informativeText = "Start the Claude Bed daemon first."
      a.runModal()
      return
    }
    guard let nonce = r["nonce"] as? String,
          let host = r["pair_host"] as? String,
          let port = r["pair_port"] as? Int,
          let fp = r["pair_fp"] as? String else { return }
    let payload: [String: Any] = [
      "host": host, "port": port, "nonce": nonce, "fp": fp,
    ]
    let data = try? JSONSerialization.data(withJSONObject: payload, options: [.sortedKeys])
    let jsonStr = data.flatMap { String(data: $0, encoding: .utf8) } ?? "{}"

    let alert = NSAlert()
    alert.messageText = "Pair a device"
    alert.informativeText =
      "1. On your iPhone Safari: https://\(host):\(port)/\n" +
      "   (accept the cert warning once)\n\n" +
      "2. Copy the JSON below, paste into the PWA's Pair page:\n\n" +
      jsonStr +
      "\n\n3. Verify the fp prefix matches what the daemon logged."
    alert.addButton(withTitle: "Copy JSON to clipboard")
    alert.addButton(withTitle: "Close")
    let r2 = alert.runModal()
    if r2 == .alertFirstButtonReturn {
      NSPasteboard.general.clearContents()
      NSPasteboard.general.setString(jsonStr, forType: .string)
    }
  }
}

let app = NSApplication.shared
let del = AppDelegate()
app.delegate = del
app.run()

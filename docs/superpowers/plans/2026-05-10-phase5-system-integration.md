# Phase 5 — System Integration Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Ship as a polished, installable tool — Launch Agent auto-start, mDNS so the Mac's IP changing doesn't break pairing, Swift menubar helper, Service Worker for Add-to-Home-Screen, and a working `install.sh`.

**Architecture:** The daemon gains mDNS broadcast (`bridge.local`) and network-change awareness. A separate small Swift app provides the menubar UI, talking to the daemon over a Unix domain socket. The PWA grows a Service Worker so the icon on the iPhone home screen launches a standalone app-like UI.

**Tech Stack:** adds `github.com/grandcat/zeroconf` (mDNS), `github.com/keybase/go-keychain` (macOS Keychain). Swift 5.9 / AppKit for menubar.

**Prerequisites:** Phases 1–4 complete.

---

## File Structure

```
internal/
├── mdns/
│   ├── mdns.go
│   └── mdns_test.go          (integration, conditional on env)
├── netwatch/
│   └── netwatch.go           macOS network-change callback
└── keychain/
    └── keychain.go           wrap go-keychain; fallback to file

cmd/bridge-daemon/
├── main.go                   MODIFY: start mdns + netwatch, Keychain for tokens
└── ctl.go                    NEW: Unix domain socket for menubar

menubar/                      NEW Swift project
├── Package.swift
└── Sources/
    └── BridgeMenubar/
        └── main.swift

pwa/
├── sw.js                     NEW service worker
├── manifest.webmanifest      NEW PWA manifest
└── index.html                MODIFY: register SW, link manifest

scripts/
├── install.sh                NEW
├── uninstall.sh              NEW
└── com.mjm.iphone-cli-bridge.plist   NEW launch agent template
```

---

### Task 1: mDNS broadcast

**Files:**
- Create: `internal/mdns/mdns.go`
- Modify: `cmd/bridge-daemon/main.go`
- Modify: `go.mod`

- [ ] **Step 1: Add dep**

```bash
go get github.com/grandcat/zeroconf@v1.0.0
go mod tidy
```

- [ ] **Step 2: mdns.go**

```go
// internal/mdns/mdns.go
package mdns

import (
	"context"

	"github.com/grandcat/zeroconf"
)

// Announce starts an mDNS announcement for `bridge.local` on the given port.
// The returned cancel func shuts it down. Callers should call it on exit and
// re-call Announce when network interfaces change.
func Announce(ctx context.Context, port int, name string) (func(), error) {
	server, err := zeroconf.Register(
		name,                    // instance name
		"_bridge._tcp",          // service
		"local.",                // domain
		port,
		[]string{"version=0.1.0"}, // TXT records
		nil,                       // interfaces — nil = all
	)
	if err != nil {
		return nil, err
	}
	go func() { <-ctx.Done(); server.Shutdown() }()
	return server.Shutdown, nil
}
```

- [ ] **Step 3: Call from main.go**

In `cmd/bridge-daemon/main.go`, after reading state:

```go
	mctx, mcancel := context.WithCancel(context.Background())
	defer mcancel()
	if stop, err := mdns.Announce(mctx, st.Port, "iphone-cli-bridge"); err == nil {
		defer stop()
		log.Println("mDNS announced as bridge.local")
	} else {
		log.Printf("mDNS announce failed (non-fatal): %v", err)
	}
```

- [ ] **Step 4: Build**

```bash
go build -o bin/bridge-daemon ./cmd/bridge-daemon
```

- [ ] **Step 5: Verify on Mac**

```bash
./bin/bridge-daemon &
dns-sd -B _bridge._tcp local.
# should list "iphone-cli-bridge"
```

Press Ctrl-C, kill daemon.

- [ ] **Step 6: Commit**

```bash
git add go.mod go.sum internal/mdns/ cmd/bridge-daemon/ && git commit -q -m "feat(daemon): mDNS announce as bridge.local"
```

---

### Task 2: Network-change watcher (rebroadcast on Wi-Fi switch)

**Files:**
- Create: `internal/netwatch/netwatch.go`
- Modify: `cmd/bridge-daemon/main.go`

- [ ] **Step 1: Poll-based fallback implementation**

macOS has `SCDynamicStore` in SystemConfiguration framework, but a Go binding adds cgo complexity. For v1 we use a polling check of interface addresses every 5s. Good enough for the bedroom use case.

```go
// internal/netwatch/netwatch.go
package netwatch

import (
	"context"
	"net"
	"sort"
	"strings"
	"time"
)

// Watch polls the set of non-loopback IPv4 addresses every 5s. When the set
// changes, it calls onChange with the new slice. Stops when ctx is done.
func Watch(ctx context.Context, onChange func([]string)) {
	last := snapshot()
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cur := snapshot()
			if !eq(last, cur) {
				last = cur
				onChange(cur)
			}
		}
	}
}

func snapshot() []string {
	var out []string
	ifaces, _ := net.Interfaces()
	for _, i := range ifaces {
		if i.Flags&(net.FlagLoopback|net.FlagUp) != net.FlagUp {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok {
				if v4 := ipn.IP.To4(); v4 != nil {
					out = append(out, v4.String())
				}
			}
		}
	}
	sort.Strings(out)
	return out
}

func eq(a, b []string) bool { return strings.Join(a, ",") == strings.Join(b, ",") }
```

- [ ] **Step 2: Wire into main.go**

After the mDNS section:

```go
	go netwatch.Watch(ctx, func(ips []string) {
		log.Printf("network changed: LAN IPs now %v", ips)
		// Trigger re-announce: cancel the existing mDNS ctx and start new.
		mcancel()
		mctx, mcancel = context.WithCancel(context.Background())
		if stop, err := mdns.Announce(mctx, st.Port, "iphone-cli-bridge"); err == nil {
			defer stop()
		}
	})
```

Refactor variable scoping accordingly — the mDNS cancel needs to live in an outer scope. Clean implementation:

```go
type announcer struct {
	cancel context.CancelFunc
}

func (a *announcer) restart(port int) {
	if a.cancel != nil {
		a.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.cancel = cancel
	if _, err := mdns.Announce(ctx, port, "iphone-cli-bridge"); err != nil {
		log.Printf("mDNS restart failed: %v", err)
	}
}
```

Use `ann := &announcer{}; ann.restart(st.Port)` once, then `ann.restart(st.Port)` from the netwatch callback.

- [ ] **Step 3: Build + smoke**

```bash
go build -o bin/bridge-daemon ./cmd/bridge-daemon
./bin/bridge-daemon &
# Toggle Wi-Fi off/on — daemon should log network changes and re-announce.
kill %1
```

- [ ] **Step 4: Commit**

```bash
git add internal/netwatch/ cmd/bridge-daemon/ && git commit -q -m "feat(daemon): re-announce mDNS on network changes"
```

---

### Task 3: Keychain-backed token storage + file fallback

**Files:**
- Create: `internal/keychain/keychain.go`
- Modify: `internal/auth/tokens.go` (make registry persistable)
- Modify: `go.mod`

- [ ] **Step 1: Add dep**

```bash
go get github.com/keybase/go-keychain
go mod tidy
```

- [ ] **Step 2: keychain.go**

```go
// internal/keychain/keychain.go
package keychain

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"

	kc "github.com/keybase/go-keychain"
)

// Service name for all items.
const service = "com.mjm.iphone-cli-bridge"

type Store struct {
	// filePath is used when Keychain access fails or we're not on macOS.
	filePath string
	// useFile is set true after first failure; sticky for this process.
	useFile bool
}

func NewStore(configDir string) *Store {
	return &Store{filePath: filepath.Join(configDir, "tokens.json.insecure")}
}

// Put stores name→value. On macOS tries Keychain first; on failure falls back
// to a 0600 file (less secure, clearly named).
func (s *Store) Put(name, value string) error {
	if runtime.GOOS == "darwin" && !s.useFile {
		item := kc.NewItem()
		item.SetSecClass(kc.SecClassGenericPassword)
		item.SetService(service)
		item.SetAccount(name)
		item.SetData([]byte(value))
		item.SetAccessible(kc.AccessibleWhenUnlocked)
		// Replace if exists.
		_ = kc.DeleteItem(item)
		err := kc.AddItem(item)
		if err == nil {
			return nil
		}
		s.useFile = true
	}
	return s.putFile(name, value)
}

func (s *Store) Get(name string) (string, error) {
	if runtime.GOOS == "darwin" && !s.useFile {
		q := kc.NewItem()
		q.SetSecClass(kc.SecClassGenericPassword)
		q.SetService(service)
		q.SetAccount(name)
		q.SetMatchLimit(kc.MatchLimitOne)
		q.SetReturnData(true)
		results, err := kc.QueryItem(q)
		if err == nil && len(results) == 1 {
			return string(results[0].Data), nil
		}
		if err != nil {
			s.useFile = true
		}
	}
	return s.getFile(name)
}

func (s *Store) Delete(name string) error {
	if runtime.GOOS == "darwin" && !s.useFile {
		q := kc.NewItem()
		q.SetSecClass(kc.SecClassGenericPassword)
		q.SetService(service)
		q.SetAccount(name)
		_ = kc.DeleteItem(q) // best-effort
	}
	return s.deleteFile(name)
}

// --- file fallback ---

func (s *Store) readAll() (map[string]string, error) {
	m := map[string]string{}
	data, err := os.ReadFile(s.filePath)
	if errors.Is(err, os.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal(data, &m)
	return m, nil
}

func (s *Store) writeAll(m map[string]string) error {
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return os.WriteFile(s.filePath, data, 0600)
}

func (s *Store) putFile(name, value string) error {
	m, err := s.readAll()
	if err != nil {
		return err
	}
	m[name] = value
	return s.writeAll(m)
}

func (s *Store) getFile(name string) (string, error) {
	m, err := s.readAll()
	if err != nil {
		return "", err
	}
	v, ok := m[name]
	if !ok {
		return "", errors.New("not found")
	}
	return v, nil
}

func (s *Store) deleteFile(name string) error {
	m, err := s.readAll()
	if err != nil {
		return err
	}
	delete(m, name)
	return s.writeAll(m)
}
```

- [ ] **Step 3: Persist registry on boot/pair/revoke**

In `cmd/bridge-daemon/main.go` add startup persistence:

```go
	store := keychain.NewStore(cdir)
	// Load existing devices into registry.
	if raw, err := store.Get("registry"); err == nil && raw != "" {
		reg.LoadJSON([]byte(raw))
	}
	// Register save hook.
	reg.OnChange(func() {
		data, _ := reg.MarshalJSON()
		_ = store.Put("registry", string(data))
	})
```

This requires `auth.Registry` to support JSON round-trip + change callback:

```go
// internal/auth/tokens.go — additions
import "encoding/json"

func (r *Registry) MarshalJSON() ([]byte, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return json.Marshal(r.byHash)
}

func (r *Registry) LoadJSON(data []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	m := map[string]*Device{}
	if err := json.Unmarshal(data, &m); err != nil {
		return err
	}
	r.byHash = m
	return nil
}

var onChange func()

func (r *Registry) OnChange(fn func()) { onChange = fn }

// Fire onChange from Issue and Revoke:
// (append at end of each mutation)
//   if onChange != nil { go onChange() }
```

- [ ] **Step 4: Build and verify**

```bash
go build -o bin/bridge-daemon ./cmd/bridge-daemon
./bin/bridge-daemon &
sleep 1
# On first run macOS will prompt for Keychain access — approve.
# Pair a device, then restart daemon — device should persist.
kill %1
./bin/bridge-daemon &
# list stored devices:
sqlite3 ~/Library/Keychains/login.keychain-db "SELECT * FROM genp" 2>/dev/null || security find-generic-password -s com.mjm.iphone-cli-bridge -a registry -g
kill %1
```

- [ ] **Step 5: Commit**

```bash
git add go.mod go.sum internal/keychain/ internal/auth/ cmd/bridge-daemon/ && git commit -q -m "feat(auth): persist token registry to Keychain (file fallback)"
```

---

### Task 4: Launch Agent + install script

**Files:**
- Create: `scripts/com.mjm.iphone-cli-bridge.plist`, `scripts/install.sh`, `scripts/uninstall.sh`

- [ ] **Step 1: plist template**

```xml
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>com.mjm.iphone-cli-bridge</string>
  <key>ProgramArguments</key>
  <array>
    <string>__DAEMON_PATH__</string>
  </array>
  <key>KeepAlive</key>
  <true/>
  <key>RunAtLoad</key>
  <true/>
  <key>StandardOutPath</key>
  <string>__LOG_PATH__</string>
  <key>StandardErrorPath</key>
  <string>__LOG_PATH__</string>
  <key>EnvironmentVariables</key>
  <dict>
    <key>PATH</key>
    <string>/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin</string>
  </dict>
</dict>
</plist>
```

- [ ] **Step 2: install.sh**

```bash
#!/usr/bin/env bash
set -eu

REPO="$(cd "$(dirname "$0")/.." && pwd)"
LABEL=com.mjm.iphone-cli-bridge
LAUNCH_DIR="$HOME/Library/LaunchAgents"
BIN_DST="$HOME/.local/bin"
LOG_PATH="$HOME/Library/Logs/${LABEL}.log"
PLIST="$LAUNCH_DIR/${LABEL}.plist"

echo "==> pre-checks"
command -v go   >/dev/null || { echo "need go";   exit 1; }
command -v tmux >/dev/null || { echo "need tmux (brew install tmux)"; exit 1; }

echo "==> build"
mkdir -p "$REPO/bin" "$BIN_DST" "$LAUNCH_DIR" "$(dirname "$LOG_PATH")"
(cd "$REPO" && go build -o bin/bridge-daemon ./cmd/bridge-daemon)

echo "==> install bed and daemon into $BIN_DST"
install -m 0755 "$REPO/scripts/bed"          "$BIN_DST/bed"
install -m 0755 "$REPO/bin/bridge-daemon"    "$BIN_DST/bridge-daemon"

echo "==> install launch agent"
sed -e "s|__DAEMON_PATH__|$BIN_DST/bridge-daemon|g" \
    -e "s|__LOG_PATH__|$LOG_PATH|g" \
    "$REPO/scripts/${LABEL}.plist" > "$PLIST"

launchctl unload "$PLIST" 2>/dev/null || true
launchctl load   "$PLIST"

echo ""
echo "Installed."
echo "  bed            → $BIN_DST/bed         (make sure $BIN_DST is in your PATH)"
echo "  bridge-daemon  → $BIN_DST/bridge-daemon"
echo "  launch agent   → $PLIST"
echo "  logs           → $LOG_PATH"
echo ""
echo "Next: generate a pairing QR by running"
echo "  curl -sk https://localhost:7823/pair/qr -o ~/Desktop/pair.png && open ~/Desktop/pair.png"
echo "Then scan from iPhone Safari at https://bridge.local:7823/"
```

- [ ] **Step 3: uninstall.sh**

```bash
#!/usr/bin/env bash
set -eu
LABEL=com.mjm.iphone-cli-bridge
PLIST="$HOME/Library/LaunchAgents/${LABEL}.plist"
BIN_DST="$HOME/.local/bin"
launchctl unload "$PLIST" 2>/dev/null || true
rm -f "$PLIST"
rm -f "$BIN_DST/bridge-daemon" "$BIN_DST/bed"
echo "Uninstalled. Config in ~/.config/iphone-cli-bridge and Keychain entries left intact."
```

- [ ] **Step 4: Make executable and commit**

```bash
chmod +x scripts/install.sh scripts/uninstall.sh
git add scripts/ && git commit -q -m "feat(install): launch agent + install/uninstall scripts"
```

---

### Task 5: PWA manifest + Service Worker

**Files:**
- Create: `pwa/manifest.webmanifest`, `pwa/sw.js`, `pwa/icons/icon-192.png`, `pwa/icons/icon-512.png`
- Modify: `pwa/index.html`

- [ ] **Step 1: Manifest**

```json
{
  "name": "Bridge",
  "short_name": "Bridge",
  "description": "iPhone ↔ MacBook CLI bridge",
  "start_url": "/",
  "display": "standalone",
  "background_color": "#0a0a0a",
  "theme_color": "#0a0a0a",
  "orientation": "portrait",
  "icons": [
    { "src": "icons/icon-192.png", "sizes": "192x192", "type": "image/png" },
    { "src": "icons/icon-512.png", "sizes": "512x512", "type": "image/png" }
  ]
}
```

- [ ] **Step 2: Placeholder icons**

Generate two flat-color PNGs so that Safari accepts the manifest. A minimal approach:

```bash
mkdir -p pwa/icons
# Use any 192x192 and 512x512 PNG you have, or generate one:
python3 -c "
from PIL import Image, ImageDraw
for size in (192, 512):
    img = Image.new('RGB', (size, size), (37, 99, 235))
    d = ImageDraw.Draw(img)
    d.text((size//2 - 20, size//2 - 30), 'B', fill='white')
    img.save(f'pwa/icons/icon-{size}.png')
" 2>/dev/null || {
  # Fallback: download a solid PNG from a free service or commit a pre-made one.
  echo "Generate icons by hand and put them in pwa/icons/"
  exit 1
}
```

- [ ] **Step 3: Service Worker**

```javascript
// pwa/sw.js
const CACHE = 'bridge-v1';
const ASSETS = [
  '/',
  '/index.html',
  '/app.js',
  '/pair.js',
  '/ws-client.js',
  '/terminal.js',
  '/chat.js',
  '/ansi.js',
  '/quickactions.js',
  '/voice.js',
  '/style.css',
  '/vendor/xterm.min.js',
  '/vendor/xterm.min.css',
  '/vendor/marked.min.js',
  '/vendor/highlight.min.js',
  '/vendor/highlight.min.css',
  '/manifest.webmanifest',
];

self.addEventListener('install', (e) => {
  e.waitUntil(caches.open(CACHE).then(c => c.addAll(ASSETS)));
  self.skipWaiting();
});

self.addEventListener('activate', (e) => {
  e.waitUntil(self.clients.claim());
});

self.addEventListener('fetch', (e) => {
  const url = new URL(e.request.url);
  // Never cache API endpoints or WS
  if (url.pathname.startsWith('/ws') || url.pathname.startsWith('/pair')) return;
  e.respondWith(
    caches.match(e.request).then(hit => hit || fetch(e.request).then(res => {
      if (e.request.method === 'GET' && res.ok) {
        const clone = res.clone();
        caches.open(CACHE).then(c => c.put(e.request, clone));
      }
      return res;
    }))
  );
});
```

- [ ] **Step 4: Register in index.html**

```html
<!-- pwa/index.html <head> additions -->
<link rel="manifest" href="manifest.webmanifest">
<link rel="apple-touch-icon" href="icons/icon-192.png">
<script>
  if ('serviceWorker' in navigator) {
    window.addEventListener('load', () => navigator.serviceWorker.register('/sw.js'));
  }
</script>
```

- [ ] **Step 5: Commit**

```bash
git add pwa/ && git commit -q -m "feat(pwa): manifest + service worker for Add to Home Screen"
```

---

### Task 6: Swift menubar helper

**Files:**
- Create: `menubar/Package.swift`, `menubar/Sources/BridgeMenubar/main.swift`, `cmd/bridge-daemon/ctl.go`

This is the largest net-new piece. Keeping it minimal: status item + dropdown + three menu items.

- [ ] **Step 1: Daemon control socket**

```go
// cmd/bridge-daemon/ctl.go
package main

import (
	"encoding/json"
	"log"
	"net"
	"os"
	"path/filepath"
	"time"
)

type ctlRequest struct {
	Op string `json:"op"`
}

type ctlResponse struct {
	Enabled      bool     `json:"enabled"`
	ListenAddr   string   `json:"listen_addr"`
	Sessions     int      `json:"sessions"`
	NonceForPair string   `json:"nonce,omitempty"`
	Devices      []string `json:"devices,omitempty"`
}

func serveCtl(sockPath string, handler func(req ctlRequest) ctlResponse) {
	_ = os.Remove(sockPath)
	l, err := net.Listen("unix", sockPath)
	if err != nil {
		log.Printf("ctl socket: %v", err)
		return
	}
	_ = os.Chmod(sockPath, 0600)
	for {
		c, err := l.Accept()
		if err != nil {
			continue
		}
		go func(c net.Conn) {
			defer c.Close()
			_ = c.SetDeadline(time.Now().Add(2 * time.Second))
			var req ctlRequest
			if err := json.NewDecoder(c).Decode(&req); err != nil {
				return
			}
			_ = json.NewEncoder(c).Encode(handler(req))
		}(c)
	}
}

func ctlSockPath() string {
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".config", "iphone-cli-bridge", "ctl.sock")
}
```

Call it from `main.go`:

```go
	go serveCtl(ctlSockPath(), func(req ctlRequest) ctlResponse {
		resp := ctlResponse{
			Enabled:    st.Enabled,
			ListenAddr: addr,
			Sessions:   len(sm.List()),
		}
		if req.Op == "pair" {
			resp.NonceForPair = pm.IssueNonce(120 * time.Second)
		}
		return resp
	})
```

- [ ] **Step 2: Swift Package.swift**

```swift
// menubar/Package.swift
// swift-tools-version:5.9
import PackageDescription

let package = Package(
  name: "BridgeMenubar",
  platforms: [.macOS(.v12)],
  targets: [
    .executableTarget(name: "BridgeMenubar", path: "Sources/BridgeMenubar")
  ]
)
```

- [ ] **Step 3: Minimal AppKit menubar**

```swift
// menubar/Sources/BridgeMenubar/main.swift
import Cocoa
import Foundation

let SOCK = ("~/.config/iphone-cli-bridge/ctl.sock" as NSString).expandingTildeInPath

func ctlCall(op: String) -> [String: Any]? {
  let fd = socket(AF_UNIX, SOCK_STREAM, 0)
  guard fd >= 0 else { return nil }
  defer { close(fd) }
  var addr = sockaddr_un()
  addr.sun_family = sa_family_t(AF_UNIX)
  SOCK.withCString { p in
    withUnsafeMutableBytes(of: &addr.sun_path) { dst in
      memcpy(dst.baseAddress, p, min(strlen(p), dst.count - 1))
    }
  }
  let sz = socklen_t(MemoryLayout<sockaddr_un>.size)
  let r = withUnsafePointer(to: &addr) { $0.withMemoryRebound(to: sockaddr.self, capacity: 1) { connect(fd, $0, sz) } }
  guard r >= 0 else { return nil }
  let msg = "{\"op\":\"\(op)\"}\n"
  _ = msg.withCString { write(fd, $0, strlen($0)) }
  var buf = [UInt8](repeating: 0, count: 4096)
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
    rebuildMenu(enabled: true, listen: "", sessions: 0)
    refresh()
    timer = Timer.scheduledTimer(withTimeInterval: 5, repeats: true) { _ in self.refresh() }
  }

  func refresh() {
    guard let r = ctlCall(op: "status") else {
      self.rebuildMenu(enabled: false, listen: "daemon not running", sessions: 0); return
    }
    let enabled = r["enabled"] as? Bool ?? false
    let listen  = r["listen_addr"] as? String ?? "?"
    let sessions = r["sessions"] as? Int ?? 0
    rebuildMenu(enabled: enabled, listen: listen, sessions: sessions)
  }

  func rebuildMenu(enabled: Bool, listen: String, sessions: Int) {
    let menu = NSMenu()
    let header = NSMenuItem(title: enabled ? "Bridge running" : "Bridge off", action: nil, keyEquivalent: "")
    menu.addItem(header)
    let info = NSMenuItem(title: "\(listen) · \(sessions) sessions", action: nil, keyEquivalent: "")
    menu.addItem(info)
    menu.addItem(NSMenuItem.separator())
    menu.addItem(NSMenuItem(title: "Pair new device…", action: #selector(pair), keyEquivalent: "p"))
    menu.addItem(NSMenuItem.separator())
    menu.addItem(NSMenuItem(title: "Quit", action: #selector(NSApp.terminate(_:)), keyEquivalent: "q"))
    for item in menu.items { if item.action != nil { item.target = self } }
    statusItem.menu = menu
  }

  @objc func pair() {
    guard let r = ctlCall(op: "pair"), let nonce = r["nonce"] as? String else { return }
    guard let listen = r["listen_addr"] as? String else { return }
    let json = "{\"host\":\"\(hostFromAddr(listen))\",\"port\":\(portFromAddr(listen)),\"nonce\":\"\(nonce)\"}"
    let alert = NSAlert()
    alert.messageText = "Pair a device"
    alert.informativeText = "Copy this into your iPhone PWA:\n\n\(json)"
    alert.addButton(withTitle: "Copy to clipboard")
    alert.addButton(withTitle: "Close")
    if alert.runModal() == .alertFirstButtonReturn {
      NSPasteboard.general.clearContents()
      NSPasteboard.general.setString(json, forType: .string)
    }
  }

  func hostFromAddr(_ s: String) -> String {
    if let r = s.range(of: ":") { return String(s[..<r.lowerBound]) } else { return s }
  }
  func portFromAddr(_ s: String) -> Int {
    if let r = s.range(of: ":") { return Int(s[r.upperBound...]) ?? 0 } else { return 0 }
  }
}

let app = NSApplication.shared
let del = AppDelegate()
app.delegate = del
app.run()
```

- [ ] **Step 4: Build menubar binary**

```bash
cd menubar
swift build -c release
# produces .build/release/BridgeMenubar
```

- [ ] **Step 5: Update install.sh to copy + launch menubar**

Append to `scripts/install.sh`:

```bash
if [[ -d "$REPO/menubar" ]]; then
  echo "==> build menubar"
  (cd "$REPO/menubar" && swift build -c release)
  install -m 0755 "$REPO/menubar/.build/release/BridgeMenubar" "$BIN_DST/bridge-menubar"
  echo "Launch the menubar with: open \"$BIN_DST/bridge-menubar\""
fi
```

- [ ] **Step 6: Commit**

```bash
git add menubar/ cmd/bridge-daemon/ctl.go scripts/install.sh
git commit -q -m "feat(menubar): Swift status item with pairing action"
```

---

### Task 7: Final README update

**Files:**
- Modify: `README.md`

- [ ] **Step 1: Write user-facing README**

```markdown
# iphone-cli-bridge

Lets an iPhone on the same Wi-Fi attach to a `claude` or `codex` CLI session
running on a Mac. Chat and raw terminal views, voice input, a Quick Actions
bar, and reconnect-on-drop. LAN only; no cloud in the data path.

## Install

```bash
git clone <this repo> && cd iphone-cli-bridge
./scripts/install.sh
```

This builds the daemon and menubar, installs a Launch Agent, and puts `bed`
and `bridge-daemon` in `~/.local/bin` (make sure that's in your PATH).

`brew install tmux` first if you don't have it.

## First-time pair

1. Click the menubar icon → **Pair new device** → click **Copy to clipboard**.
2. On your iPhone (same Wi-Fi), open Safari and visit
   `https://bridge.local:7823/`. It'll warn about an untrusted certificate
   — this is expected, compare the fingerprint the daemon logged to stdout
   with the one Safari shows, then tap **Visit Website**.
3. On the PWA's Pair page, paste the JSON and tap **Pair**.
4. Tap **Share** → **Add to Home Screen** to treat Bridge as an app.

## Daily use

On your Mac, start anything you want to remote-control with `bed`:

```bash
bed claude
bed codex
bed npm test        # yes, works for any command
```

Leaving off `bed` keeps the session invisible to your iPhone.

## Uninstall

```bash
./scripts/uninstall.sh
```
```

- [ ] **Step 2: Commit**

```bash
git add README.md && git commit -q -m "docs: README for install, pair, daily use"
```

---

### Task 8: MANUAL E2E — Full install flow from clean slate

- [ ] **Step 1: Clean up**

```bash
launchctl unload "$HOME/Library/LaunchAgents/com.mjm.iphone-cli-bridge.plist" 2>/dev/null || true
rm -rf ~/.local/bin/bed ~/.local/bin/bridge-daemon ~/.local/bin/bridge-menubar
rm -rf ~/.config/iphone-cli-bridge
```

- [ ] **Step 2: Fresh install**

```bash
./scripts/install.sh
open "$HOME/.local/bin/bridge-menubar"   # starts menubar
```

Expected: menubar icon (🛏) appears, shows "Bridge running" with listen addr.

- [ ] **Step 3: Pair on iPhone from scratch**

Safari on iPhone → `https://bridge.local:7823/` → accept cert → Pair page → menubar Pair → Copy → paste in Safari → Pair. Done.

- [ ] **Step 4: Add to Home Screen**

iPhone Safari → Share → Add to Home Screen. Tap the Bridge icon on home screen — should open standalone without Safari chrome.

- [ ] **Step 5: bed workflow**

```bash
bed claude
```

On iPhone Home Screen → Bridge → session appears → tap → chat view active.

- [ ] **Step 6: Reboot Mac test**

```bash
sudo reboot
```

After reboot, log in. Launch Agent should start daemon. `mdns` should advertise. Open Bridge on iPhone — it should reconnect without any manual step.

- [ ] **Step 7: Commit**

```bash
git commit -q --allow-empty -m "test(e2e): phase 5 full-stack install E2E passed"
```

---

## Self-Review Checklist

- [ ] Spec 3.3 Swift menubar — Task 6
- [ ] Spec 5.3 Keychain + file fallback — Task 3
- [ ] Spec 8 edge case #1 (Wi-Fi IP change) — Tasks 1, 2
- [ ] Spec 8 edge case #4 (network up/down at boot) — Task 2
- [ ] Spec 8 edge case #7 (daemon crashed) — Launch Agent KeepAlive (Task 4)
- [ ] Spec 8 edge case #8 (Keychain denied) — Task 3 file fallback
- [ ] Spec 10 install flow — Tasks 4, 7, 8
- [ ] PWA Add to Home Screen — Task 5

# Phase 4 — Reconnect Polish Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Make disconnect/reconnect cycles feel invisible. iPhone locks screen for 5 minutes, Wi-Fi blinks, daemon restarts — in all these cases the chat/raw view fills back in with the missing output and reconnects silently.

**Architecture:** On attach, daemon replays `capture-pane -S -<N>` scrollback first, then switches to live stream. Client uses exponential backoff reconnect. Daemon subscribes to tmux `%session-closed` and pushes `closed` frames so the PWA can return to the list instead of hanging on a dead view.

**Tech Stack:** All Go + JS. No new deps.

**Prerequisites:** Phases 1–3 complete.

---

## File Structure

```
internal/tmuxctl/
├── client.go                  MODIFY: parse %session-closed events
└── session.go                 MODIFY: CapturePane already exists; verify format

internal/ws/
├── frame.go                   MODIFY: add "replay" flag on stream frames
└── server.go                  MODIFY: attach sends capture first, then live

cmd/bridge-daemon/
└── sessionmgr.go              MODIFY: Subscribe takes replay option

pwa/
├── ws-client.js               MODIFY: expose replay boundary
├── chat.js                    MODIFY: handle replay bytes differently
└── terminal.js                MODIFY: on reconnect, clear vs. append logic
```

---

### Task 1: tmux %session-closed event parsing

**Files:**
- Modify: `internal/tmuxctl/client.go`

- [ ] **Step 1: Failing test**

Add to `internal/tmuxctl/client_test.go`:

```go
func TestSessionClosedEvent(t *testing.T) {
	requireTmux(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	socket := t.TempDir() + "/tmux.sock"
	_ = exec.Command("tmux", "-S", socket, "new-session", "-d", "-s", "victim", "sleep 30").Run()
	t.Cleanup(func() { _ = exec.Command("tmux", "-S", socket, "kill-server").Run() })

	c, err := Dial(ctx, socket)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	events := c.Events()

	// Let the control client settle.
	time.Sleep(200 * time.Millisecond)
	_ = exec.Command("tmux", "-S", socket, "kill-session", "-t", "victim").Run()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case ev := <-events:
			if ev.Type == "session-closed" && ev.Session == "victim" {
				return
			}
		case <-time.After(100 * time.Millisecond):
		}
	}
	t.Fatal("no session-closed event")
}
```

- [ ] **Step 2: Implement Events channel**

In `internal/tmuxctl/client.go`, add:

```go
type Event struct {
	Type    string // "session-closed" | "sessions-changed" | "exit"
	Session string
}

// In Client struct:
//   events chan Event

// In Dial, add to constructor:
//   events: make(chan Event, 32),

func (c *Client) Events() <-chan Event { return c.events }
```

In `readLoop`, add two more cases:

```go
		case strings.HasPrefix(line, "%session-closed"):
			// Format: %session-closed $N  (N = session id) — newer tmux includes name.
			parts := strings.Fields(line)
			sess := ""
			if len(parts) >= 2 {
				sess = strings.TrimPrefix(parts[1], "$")
			}
			select {
			case c.events <- Event{Type: "session-closed", Session: sess}:
			default:
			}
		case strings.HasPrefix(line, "%sessions-changed"):
			select {
			case c.events <- Event{Type: "sessions-changed"}:
			default:
			}
		case strings.HasPrefix(line, "%exit"):
			select {
			case c.events <- Event{Type: "exit"}:
			default:
			}
```

Note: tmux's `%session-closed` format varies. If your tmux gives session IDs (`$0`) instead of names, the test above will fail on the name comparison. Extend the detector to either translate ID→name via a cached list-sessions call, OR rename the captured field to `ID`. Update the test accordingly.

- [ ] **Step 3: Tests pass**

```bash
go test ./internal/tmuxctl/... -count=1
```

- [ ] **Step 4: Commit**

```bash
git add internal/tmuxctl/ && git commit -q -m "feat(tmuxctl): expose async events channel (session-closed)"
```

---

### Task 2: Replay on attach

**Files:**
- Modify: `cmd/bridge-daemon/sessionmgr.go`, `internal/ws/server.go`, `internal/ws/frame.go`

- [ ] **Step 1: Frame flag for replay**

In `internal/ws/frame.go`, add:

```go
type Frame struct {
	// ...existing fields...
	Replay  bool `json:"replay,omitempty"`
}
```

- [ ] **Step 2: Server sends capture first on attach**

In `internal/ws/server.go` `handleConn`, replace the FrameAttach case:

```go
		case FrameAttach:
			ch, sigs, cancel, err := sm.Subscribe(f.Session)
			if err != nil {
				_ = write(Frame{T: FrameError, Code: "no_session", Detail: err.Error()})
				continue
			}
			subs[f.Session] = cancel
			name := f.Session

			// Send scrollback replay first, then live bytes.
			if replayer, ok := sm.(Replayer); ok {
				if snap, err := replayer.Capture(name, 3000); err == nil && len(snap) > 0 {
					_ = write(Frame{
						T:       FrameStream,
						Session: name,
						Bytes:   base64.StdEncoding.EncodeToString(snap),
						Replay:  true,
					})
				}
			}

			go func() {
				for data := range ch {
					_ = write(Frame{T: FrameStream, Session: name, Bytes: base64.StdEncoding.EncodeToString(data)})
				}
			}()
			go func() {
				for sg := range sigs {
					meta, _ := json.Marshal(sg.Meta)
					_ = write(Frame{T: FrameSignal, Session: name, Kind: sg.Kind, Meta: meta})
				}
			}()
```

Define the interface in the same file:

```go
type Replayer interface {
	Capture(name string, lines int) ([]byte, error)
}
```

- [ ] **Step 3: TmuxSM implements Replayer**

In `cmd/bridge-daemon/sessionmgr.go`:

```go
func (s *TmuxSM) Capture(name string, lines int) ([]byte, error) {
	return s.client.CapturePane(fmt.Sprintf("%s:", name), lines)
}
```

- [ ] **Step 4: Build + test**

```bash
go test ./...
go build -o bin/bridge-daemon ./cmd/bridge-daemon
```

- [ ] **Step 5: Commit**

```bash
git add internal/ws/ cmd/bridge-daemon/ && git commit -q -m "feat(daemon): replay scrollback on attach"
```

---

### Task 3: Client handles replay boundary

**Files:**
- Modify: `pwa/ws-client.js`, `pwa/terminal.js`, `pwa/chat.js`

- [ ] **Step 1: Pass replay flag**

In `pwa/ws-client.js` AttachConn's message handler:

```javascript
      } else if (f.t === 'stream') {
        const bin = Uint8Array.from(atob(f.bytes), c => c.charCodeAt(0));
        this.onStream?.(bin, { replay: !!f.replay });
      }
```

- [ ] **Step 2: terminal.js — on attach, clear views before replay**

In `initSessionView`, replace onStream handler:

```javascript
  let receivedFirstLive = false;
  const conn = new AttachConn(wsURL, token, name, {
    onStream: (bytes, { replay } = {}) => {
      if (replay) {
        // replay always arrives at start of (re)attach — clear first
        term.reset();
        chat.clear();
      }
      term.write(bytes);
      if (!replay) receivedFirstLive = true;
      chat.push(bytes);
    },
    onSignal: (sig) => chat.signal(sig, (pick) => conn.sendKeys(String(pick) + '\r')),
    onClosed: () => { term.writeln('\r\n[session closed]'); setTimeout(() => (location.hash = '#/'), 1500); },
    onConn: (state) => { /* optional: show banner */ },
  });
```

- [ ] **Step 3: Reconnect is already handled**

`AttachConn.connect()` in Phase 1 already retries via `onclose → setTimeout(connect, backoff)`. Verify: break connection by killing daemon, phone should reconnect when daemon comes back up.

- [ ] **Step 4: Commit**

```bash
git add pwa/ && git commit -q -m "feat(pwa): handle replay frame on (re)attach"
```

---

### Task 4: Propagate session-closed to connected clients

**Files:**
- Modify: `cmd/bridge-daemon/sessionmgr.go`, `internal/ws/server.go`

- [ ] **Step 1: Events multiplex**

In `cmd/bridge-daemon/sessionmgr.go`, add:

```go
// Closed returns a channel fired when a session is externally closed.
// The string is the session name. Subscribers receive nothing until then.
func (s *TmuxSM) Closed() <-chan string {
	ch := make(chan string, 4)
	go func() {
		for ev := range s.client.Events() {
			if ev.Type == "session-closed" {
				// ev.Session is ID or name depending on tmux version;
				// do a best-effort list-sessions to translate.
				// For now, pass through raw value; client will match or show "unknown".
				ch <- ev.Session
			}
		}
	}()
	return ch
}
```

- [ ] **Step 2: Server fan-out**

Extend `ws.SessionManager`:

```go
type SessionManager interface {
	List() []string
	Attach(name string) error
	Subscribe(name string) (<-chan []byte, <-chan SignalPayload, func(), error)
	SendKeys(name string, data []byte) error
	Closed() <-chan string
}
```

In `NewHandler`, before returning, launch a single goroutine that distributes close events to all connections. Simplest: the connection itself in `handleConn` subscribes at attach time and listens for names matching `f.Session`:

Actually cleaner: the daemon-level connectionManager listens to `Closed()`, maintains a map of session-name → list-of-write-funcs, and fans out. But for v1 with ~1 iPhone this complexity is unneeded. Minimal acceptable approach:

In `handleConn`, after successful attach, start another goroutine:

```go
			closedCh := sm.Closed() // shared channel, all conns will see all closed events
			go func() {
				for got := range closedCh {
					if got == name {
						_ = write(Frame{T: FrameClosed, Session: name, Reason: "killed_externally"})
					}
				}
			}()
```

Note: `Closed()` returns a fresh channel each time. That's OK for multi-subscription but wasteful. A cleaner refactor is to make it a fan-out source — deferred to later cleanup.

- [ ] **Step 3: Build + test**

```bash
go test ./...
go build -o bin/bridge-daemon ./cmd/bridge-daemon
```

- [ ] **Step 4: Commit**

```bash
git add cmd/bridge-daemon/ internal/ws/ && git commit -q -m "feat(daemon): push closed frames when tmux kills a session"
```

---

### Task 5: MANUAL E2E — simulate reconnect and external kill

- [ ] **Step 1: Start daemon + bed claude + attach from iPhone**

```bash
./bin/bridge-daemon &
./scripts/bed claude
```

Open session on iPhone, type a few messages so scrollback has content.

- [ ] **Step 2: Simulate network drop**

Turn iPhone Airplane Mode on for 30 seconds, then off. Reopen PWA.

Expected: view auto-reconnects, terminal and chat refill with the full scrollback, continues streaming.

- [ ] **Step 3: Simulate daemon restart**

```bash
kill %1    # kill daemon
sleep 5
./bin/bridge-daemon &
```

Expected: iPhone shows "disconnected, retrying" for ~5s, then reconnects and refills.

- [ ] **Step 4: Simulate external session kill**

```bash
tmux kill-session -t bed-iphone-cli-bridge-claude
```

Expected: iPhone shows "[session closed]" and returns to list after 1.5s.

- [ ] **Step 5: Commit**

```bash
git commit -q --allow-empty -m "test(e2e): phase 4 reconnect E2E passed"
```

---

## Self-Review Checklist

- [ ] Spec 6.1 "ring buffer = tmux scrollback, replay on reconnect" — Tasks 2, 3
- [ ] Spec 6.2 session externally killed, client returns to list — Tasks 1, 4
- [ ] Exponential backoff reconnect — Phase 1 AttachConn already has it; Phase 4 Task 3 verifies end-to-end
- [ ] Replay bytes go through both term.reset + chat.clear — Task 3 terminal.js

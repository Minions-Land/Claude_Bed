# Phase 3 — Pattern Spotter Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Make the chat view understand two claude/codex-specific signals — code blocks and permission prompts — and render them as structured cards the user can interact with (copy button, allow/deny buttons). Until this phase, chat view shows markdown best-effort; after it, the critical interactions are polished.

**Architecture:** The daemon grows an `internal/tmux/spotter` component that taps the byte stream (without mutating it) and emits `signal` frames. The PWA chat renderer grows a handler for these frames, rendering structured cards that sit inline with the markdown flow.

**Tech Stack:** Pure Go for spotter, pure JS for renderer. No new deps.

**Prerequisites:** Phases 1–2 complete.

**Reconnaissance required before starting:** The literal ANSI/text patterns claude and codex use for permission prompts are version-dependent. Task 1 does a live capture before we commit to regexes.

---

## File Structure

```
internal/
└── tmux/
    └── spotter/
        ├── spotter.go
        ├── codeblock.go
        ├── permission.go
        └── spotter_test.go        (unit tests for regexes)

cmd/bridge-daemon/
└── sessionmgr.go                  MODIFY: attach spotter to stream

pwa/
├── chat.js                        MODIFY: handle signal frames
└── style.css                      MODIFY: permission card styles
```

---

### Task 1: Reconnaissance — capture live claude/codex permission output

**Files:** none (human-assisted capture; produce `notes/permission-shapes.md`)

- [ ] **Step 1: Start a clean tmux session**

```bash
tmux kill-server 2>/dev/null
tmux new -d -s probe 'bash -l'
```

- [ ] **Step 2: Open a recording**

```bash
tmux pipe-pane -o -t probe: 'cat >> /tmp/probe.raw'
tmux send-keys -t probe 'cd /tmp && claude' Enter
```

- [ ] **Step 3: In Mac Terminal, attach and try to trigger a permission prompt**

```bash
tmux attach -t probe
# Ask claude to do something that requires permission:
# "Run `pytest`" or "Read ~/.ssh/config" or "Delete /tmp/x.txt"
# When the permission prompt appears, just detach with Ctrl-B d
```

- [ ] **Step 4: Inspect the captured bytes**

```bash
head -c 20000 /tmp/probe.raw | cat -v | less
```

Look for:
- Code block markers: how does claude demarcate start/end of code blocks in its streaming output? (Might be fenced ` ``` ` in the raw text, or special spinner/framing sequences.)
- Permission prompt structure: what literal text appears? Is it "Do you want to proceed?", is it a numbered menu, a bordered box, a bullet list with `❯`?

- [ ] **Step 5: Write `notes/permission-shapes.md` with examples**

Based on what you see, document 1-3 shape variants per type, with byte offsets or screenshots of the relevant portions. Example:

```markdown
# Observed TUI shapes

## Code block (claude streaming)
Fenced markdown. Starts with `\`\`\`<lang>\n`, ends with `\n\`\`\`\n`.
No special ANSI around the fences themselves.

## Permission prompt (claude Bash tool, 2026-05 version)
A bordered box, content roughly:
```
╭─ Bash ─────────────────────────╮
│ pytest                         │
│                                │
│ Do you want to run this?       │
│ ❯ 1. Yes                       │
│   2. No, and tell Claude what  │
│      to do differently         │
╰────────────────────────────────╯
```
Detector hook: literal substring "Do you want to run this?" is stable.
Answer mapping: selection is driven by arrow keys + Enter, OR digits 1/2
directly select.
```

- [ ] **Step 6: Commit**

```bash
mkdir -p notes
# (hand-edited) write the file
git add notes/permission-shapes.md && git commit -q -m "docs: reconnaissance of claude/codex TUI prompt shapes"
```

---

### Task 2: Spotter scaffold

**Files:**
- Create: `internal/tmux/spotter/spotter.go`

- [ ] **Step 1: Define the signal type and interface**

```go
// internal/tmux/spotter/spotter.go
package spotter

type Signal struct {
	Kind string            // "code_block" | "permission"
	Meta map[string]string // "lang", "code", "prompt", "options_csv", ...
}

// Spotter consumes a stream of PTY bytes and emits Signal messages
// when it identifies patterns. It does NOT mutate or consume the byte stream.
type Spotter interface {
	// Feed pushes bytes through the spotter. Returns any signals detected.
	Feed(chunk []byte) []Signal
	// Reset clears internal buffers (call when detaching or after a session kill).
	Reset()
}

// New returns a composite spotter that runs all registered detectors.
func New() Spotter {
	return &composite{
		detectors: []detector{
			newCodeBlockDetector(),
			newPermissionDetector(),
		},
	}
}

type detector interface {
	feed(chunk []byte) []Signal
	reset()
}

type composite struct{ detectors []detector }

func (c *composite) Feed(chunk []byte) []Signal {
	var out []Signal
	for _, d := range c.detectors {
		out = append(out, d.feed(chunk)...)
	}
	return out
}

func (c *composite) Reset() {
	for _, d := range c.detectors {
		d.reset()
	}
}
```

- [ ] **Step 2: Commit**

```bash
git add internal/tmux/spotter/ && git commit -q -m "feat(spotter): scaffold with detector interface"
```

---

### Task 3: Code block detector

**Files:**
- Create: `internal/tmux/spotter/codeblock.go`, `internal/tmux/spotter/spotter_test.go`

- [ ] **Step 1: Failing test**

```go
// internal/tmux/spotter/spotter_test.go
package spotter

import (
	"strings"
	"testing"
)

func TestCodeBlockBasic(t *testing.T) {
	s := New()
	text := "Here is a snippet:\n```python\ndef hi():\n    return 1\n```\nDone.\n"
	// Simulate streaming: send in chunks
	var sigs []Signal
	for _, chunk := range strings.SplitAfter(text, "\n") {
		sigs = append(sigs, s.Feed([]byte(chunk))...)
	}
	var blocks []Signal
	for _, sg := range sigs {
		if sg.Kind == "code_block" {
			blocks = append(blocks, sg)
		}
	}
	if len(blocks) != 1 {
		t.Fatalf("expected 1 code_block, got %d: %+v", len(blocks), blocks)
	}
	if blocks[0].Meta["lang"] != "python" {
		t.Errorf("lang = %q", blocks[0].Meta["lang"])
	}
	if !strings.Contains(blocks[0].Meta["code"], "def hi()") {
		t.Errorf("code = %q", blocks[0].Meta["code"])
	}
}

func TestCodeBlockNoLang(t *testing.T) {
	s := New()
	sigs := s.Feed([]byte("```\nraw\ntext\n```\n"))
	if len(sigs) != 1 || sigs[0].Meta["lang"] != "" {
		t.Errorf("expected empty lang, got %+v", sigs)
	}
}

func TestNoCodeBlock(t *testing.T) {
	s := New()
	sigs := s.Feed([]byte("just some text\nno fences here\n"))
	for _, sg := range sigs {
		if sg.Kind == "code_block" {
			t.Errorf("false positive: %+v", sg)
		}
	}
}
```

- [ ] **Step 2: Run, expect failure**

```bash
go test ./internal/tmux/spotter/...
```

- [ ] **Step 3: Implement**

```go
// internal/tmux/spotter/codeblock.go
package spotter

import (
	"regexp"
	"strings"
)

// Simple ANSI stripper: good enough for detection.
var ansiRE = regexp.MustCompile(`\x1b\[[0-?]*[ -\/]*[@-~]|\x1b\][^\x07\x1b]*(\x07|\x1b\\)|\x1b[@-Z\\-_]`)

type codeBlockDetector struct {
	buf    strings.Builder
	inside bool
	lang   string
	body   strings.Builder
}

func newCodeBlockDetector() *codeBlockDetector { return &codeBlockDetector{} }

func (d *codeBlockDetector) reset() {
	d.buf.Reset()
	d.inside = false
	d.lang = ""
	d.body.Reset()
}

func (d *codeBlockDetector) feed(chunk []byte) []Signal {
	stripped := ansiRE.ReplaceAllString(string(chunk), "")
	d.buf.WriteString(stripped)

	var out []Signal
	for {
		s := d.buf.String()
		idx := strings.IndexByte(s, '\n')
		if idx < 0 {
			break
		}
		line := s[:idx]
		d.buf.Reset()
		d.buf.WriteString(s[idx+1:])

		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			if d.inside {
				out = append(out, Signal{
					Kind: "code_block",
					Meta: map[string]string{"lang": d.lang, "code": d.body.String()},
				})
				d.inside = false
				d.lang = ""
				d.body.Reset()
			} else {
				d.inside = true
				d.lang = strings.TrimPrefix(trimmed, "```")
				d.body.Reset()
			}
		} else if d.inside {
			d.body.WriteString(line)
			d.body.WriteByte('\n')
		}
	}
	return out
}
```

- [ ] **Step 4: Tests pass**

```bash
go test ./internal/tmux/spotter/...
```

- [ ] **Step 5: Commit**

```bash
git add internal/tmux/spotter/ && git commit -q -m "feat(spotter): detect fenced markdown code blocks"
```

---

### Task 4: Permission prompt detector

**Files:**
- Create: `internal/tmux/spotter/permission.go`
- Modify: `internal/tmux/spotter/spotter_test.go`

This task is driven by whatever you documented in Task 1's `notes/permission-shapes.md`. The test below assumes the recon found "Do you want to proceed?" as the stable trigger phrase. Adjust if your recon found different markers.

- [ ] **Step 1: Failing test**

Append to `spotter_test.go`:

```go
func TestPermissionPrompt(t *testing.T) {
	s := New()
	sample := "" +
		"╭─ Bash ─╮\n" +
		"│ pytest │\n" +
		"│        │\n" +
		"│ Do you want to run this?\n" +
		"│ ❯ 1. Yes\n" +
		"│   2. No, and tell Claude what to do differently\n" +
		"╰────────╯\n"
	sigs := s.Feed([]byte(sample))

	var perms []Signal
	for _, sg := range sigs {
		if sg.Kind == "permission" {
			perms = append(perms, sg)
		}
	}
	if len(perms) != 1 {
		t.Fatalf("expected 1 permission, got %d", len(perms))
	}
	if perms[0].Meta["prompt"] == "" {
		t.Error("empty prompt")
	}
	if perms[0].Meta["options_csv"] == "" {
		t.Error("empty options")
	}
}
```

- [ ] **Step 2: Run, expect failure**

```bash
go test ./internal/tmux/spotter/... -run TestPermissionPrompt
```

- [ ] **Step 3: Implement**

```go
// internal/tmux/spotter/permission.go
package spotter

import (
	"regexp"
	"strings"
)

// Based on notes/permission-shapes.md recon.
// Trigger phrases (any one of these appearing in a line is a signal).
var permissionTriggers = []*regexp.Regexp{
	regexp.MustCompile(`Do you want to (run|allow|proceed)`),
	regexp.MustCompile(`\bAllow this\b`),
}

// Option extractor: lines like "❯ 1. Yes" or "  2. No, ..." become { "Yes", "No, ..." }
var optionRE = regexp.MustCompile(`^[│\s❯]*([0-9]+)\.\s*(.+?)\s*│?\s*$`)

type permissionDetector struct {
	buf        strings.Builder
	armed      bool
	promptLine string
	options    []string
	trailing   int // lines remaining to collect after trigger fires
}

func newPermissionDetector() *permissionDetector { return &permissionDetector{} }

func (d *permissionDetector) reset() {
	d.buf.Reset()
	d.armed = false
	d.promptLine = ""
	d.options = nil
	d.trailing = 0
}

func (d *permissionDetector) feed(chunk []byte) []Signal {
	stripped := ansiRE.ReplaceAllString(string(chunk), "")
	d.buf.WriteString(stripped)

	var out []Signal
	for {
		s := d.buf.String()
		idx := strings.IndexByte(s, '\n')
		if idx < 0 {
			break
		}
		line := s[:idx]
		d.buf.Reset()
		d.buf.WriteString(s[idx+1:])

		// arm on trigger
		if !d.armed {
			for _, re := range permissionTriggers {
				if re.MatchString(line) {
					d.armed = true
					d.promptLine = strings.TrimSpace(trimBoxChars(line))
					d.trailing = 8 // collect up to 8 lines of options then fire
					d.options = nil
					break
				}
			}
			continue
		}

		// collecting options
		if m := optionRE.FindStringSubmatch(line); m != nil {
			d.options = append(d.options, m[2])
		}
		d.trailing--
		if d.trailing <= 0 || strings.Contains(line, "╰") {
			if len(d.options) > 0 {
				out = append(out, Signal{
					Kind: "permission",
					Meta: map[string]string{
						"prompt":      d.promptLine,
						"options_csv": strings.Join(d.options, "|"),
					},
				})
			}
			d.armed = false
			d.promptLine = ""
			d.options = nil
			d.trailing = 0
		}
	}
	return out
}

func trimBoxChars(s string) string {
	return strings.Trim(s, " \t│╭╮╰╯─❯")
}
```

- [ ] **Step 4: Tests pass**

```bash
go test ./internal/tmux/spotter/...
```

- [ ] **Step 5: Commit**

```bash
git add internal/tmux/spotter/ && git commit -q -m "feat(spotter): detect permission prompts with option extraction"
```

---

### Task 5: Wire spotter into the session stream

**Files:**
- Modify: `cmd/bridge-daemon/sessionmgr.go`

- [ ] **Step 1: Extend SessionManager to emit signals**

The WS SessionManager interface currently only has `Subscribe` returning bytes. Extend the return shape:

Modify `internal/ws/server.go`:

```go
type SessionManager interface {
	List() []string
	Attach(name string) error
	Subscribe(name string) (<-chan []byte, <-chan SignalPayload, func(), error)
	SendKeys(name string, data []byte) error
}

type SignalPayload struct {
	Kind string
	Meta map[string]string
}
```

And in `handleConn`, after `Subscribe` returns, add:

```go
		case FrameAttach:
			ch, sigs, cancel, err := sm.Subscribe(f.Session)
			if err != nil {
				_ = write(Frame{T: FrameError, Code: "no_session", Detail: err.Error()})
				continue
			}
			subs[f.Session] = cancel
			name := f.Session
			go func() {
				for data := range ch {
					_ = write(Frame{
						T:       FrameStream,
						Session: name,
						Bytes:   base64.StdEncoding.EncodeToString(data),
					})
				}
			}()
			go func() {
				for sg := range sigs {
					meta, _ := json.Marshal(sg.Meta)
					_ = write(Frame{
						T:       FrameSignal,
						Session: name,
						Kind:    sg.Kind,
						Meta:    meta,
					})
				}
			}()
```

- [ ] **Step 2: Update fake in ws tests**

In `internal/ws/attach_test.go` the `fakeSM` must satisfy the new interface:

```go
func (f *fakeSM) Subscribe(name string) (<-chan []byte, <-chan ws.SignalPayload, func(), error) {
	return f.stream, make(chan ws.SignalPayload), func() {}, nil
}
```

- [ ] **Step 3: TmuxSM plumbing**

Modify `cmd/bridge-daemon/sessionmgr.go`:

```go
import "github.com/mjm/iphone-cli-bridge/internal/tmux/spotter"
import "github.com/mjm/iphone-cli-bridge/internal/ws"

func (s *TmuxSM) Subscribe(name string) (<-chan []byte, <-chan ws.SignalPayload, func(), error) {
	if err := s.client.PipePaneOn(fmt.Sprintf("%s:", name)); err != nil {
		return nil, nil, nil, err
	}
	bytesCh := make(chan []byte, 128)
	sigCh := make(chan ws.SignalPayload, 32)
	done := make(chan struct{})
	sp := spotter.New()

	go func() {
		defer close(bytesCh)
		defer close(sigCh)
		for {
			select {
			case <-done:
				return
			case ev, ok := <-s.client.Outputs():
				if !ok {
					return
				}
				bytesCh <- ev.Data
				for _, sg := range sp.Feed(ev.Data) {
					sigCh <- ws.SignalPayload{Kind: sg.Kind, Meta: sg.Meta}
				}
			}
		}
	}()
	return bytesCh, sigCh, func() { close(done) }, nil
}
```

- [ ] **Step 4: Build + tests**

```bash
go test ./...
go build -o bin/bridge-daemon ./cmd/bridge-daemon
```

- [ ] **Step 5: Commit**

```bash
git add internal/ws/ cmd/bridge-daemon/ && git commit -q -m "feat(daemon): emit signal frames via spotter"
```

---

### Task 6: Chat view renders signals

**Files:**
- Modify: `pwa/chat.js`, `pwa/ws-client.js`, `pwa/terminal.js`, `pwa/style.css`

- [ ] **Step 1: Extend AttachConn to pass signals**

In `pwa/ws-client.js`, the AttachConn's `onmessage` already dispatches `f.t === 'signal'` to `onSignal`. No change.

- [ ] **Step 2: Chat renderer accepts signals**

Modify `pwa/chat.js` — add a `signal` method:

```javascript
// in createChatRenderer, add:
  function renderPermission(meta) {
    const card = document.createElement('div');
    card.className = 'perm-card';
    const options = (meta.options_csv || '').split('|').filter(Boolean);
    card.innerHTML = `
      <div class="perm-label">⚠️ claude 请求权限</div>
      <div class="perm-prompt">${escapeHtml(meta.prompt || '')}</div>
      <div class="perm-buttons">
        ${options.map((o, i) => `<button data-pick="${i + 1}" class="${i === 0 ? 'primary' : ''}">${escapeHtml(o)}</button>`).join('')}
      </div>`;
    container.appendChild(card);
    container.scrollTop = container.scrollHeight;
    return card;
  }

  return {
    push(bytes) { /* unchanged */ },
    signal(sig, onResolve) {
      if (sig.kind === 'code_block') {
        // no-op: markdown renderer already shows it from the byte stream.
        // could later hook a "this specific code block is shown in collapsed mode".
        return;
      }
      if (sig.kind === 'permission') {
        const card = renderPermission(sig.meta);
        card.addEventListener('click', (e) => {
          const b = e.target.closest('button[data-pick]'); if (!b) return;
          onResolve?.(Number(b.dataset.pick));
          card.querySelectorAll('button').forEach(x => x.disabled = true);
          b.classList.add('picked');
        });
      }
    },
    clear() { /* unchanged */ },
  };
```

- [ ] **Step 3: Styles**

Append to `pwa/style.css`:

```css
.perm-card { background: #2a1810; border: 1px solid #92400e; border-radius: 10px; padding: 12px; margin: 12px 0; }
.perm-label { font-size: 11px; color: #fbbf24; margin-bottom: 6px; }
.perm-prompt { font-size: 13px; margin-bottom: 10px; }
.perm-buttons { display: flex; gap: 6px; flex-wrap: wrap; }
.perm-buttons button { flex: 1 1 auto; min-width: 60px; padding: 10px; background: #1f1f1f; color: #fff; border-radius: 8px; }
.perm-buttons button.primary { background: #065f46; }
.perm-buttons button.picked { outline: 2px solid #22c55e; }
```

- [ ] **Step 4: Wire up in terminal.js**

Modify the `AttachConn` construction to pass `onSignal`, and forward to chat renderer:

```javascript
const conn = new AttachConn(wsURL, token, name, {
  onStream: (bytes) => { term.write(bytes); chat.push(bytes); },
  onSignal: (sig) => chat.signal(sig, (pick) => {
    // Send the chosen digit + Enter.
    conn.sendKeys(String(pick) + '\r');
  }),
  onClosed: () => { term.writeln('\r\n[session closed]'); },
});
```

- [ ] **Step 5: Commit**

```bash
git add pwa/ && git commit -q -m "feat(pwa): render permission signals as inline cards"
```

---

### Task 7: MANUAL E2E — Trigger a permission prompt on iPhone

- [ ] **Step 1: Rebuild**

```bash
go build -o bin/bridge-daemon ./cmd/bridge-daemon
```

- [ ] **Step 2: Start daemon + bed claude**

```bash
./bin/bridge-daemon &
./scripts/bed claude
```

- [ ] **Step 3: Ask claude on iPhone**

Type (or speak): "Run `ls -la /tmp` for me".

- [ ] **Step 4: Verify**

A permission card should appear in the chat view. Tap "Yes". The tmux pane on your Mac should receive `1\r` and proceed.

- [ ] **Step 5: Commit**

```bash
git commit -q --allow-empty -m "test(e2e): phase 3 manual E2E passed — permission card works"
```

---

## Self-Review Checklist

- [ ] Spec 7.1 "代码块 + 权限提示做结构化卡片" — Tasks 3, 4, 6
- [ ] Spec 4.2 signal frame — Task 5 server side, Task 6 client side
- [ ] Permission button mapping is driven by recon notes, not hard-coded `1/2` — Task 1 + Task 4
- [ ] No regressions to Phase 2 chat view — markdown path unchanged in Task 6
- [ ] Spotter is non-destructive — Task 2 architecture (parallel goroutine, no byte mutation)

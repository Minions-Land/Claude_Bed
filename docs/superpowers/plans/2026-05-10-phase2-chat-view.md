# Phase 2 — Chat View Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add a ChatGPT-style chat view alongside the existing raw view, plus Quick Actions bar and voice input. Chat view renders the same PTY byte stream but with ANSI stripped, markdown rendered, and code blocks in collapsible cards.

**Architecture:** Chat view is a second rendering of the already-subscribed byte stream. No new WS topology — the PWA simply maintains two renderers (xterm.js for raw, a chat renderer for chat) and fans out incoming bytes to both. A small ANSI-stripping + markdown pipeline converts bytes to rendered blocks.

**Tech Stack:** adds `marked@12` and `highlight.js@11` (vendored), plus an `ansi-to-html` / stripAnsi helper hand-written (~30 LoC).

**Prerequisites:** Phase 1 complete (green Task 13).

---

## File Structure

```
pwa/
├── chat.js                           ← NEW, chat renderer
├── ansi.js                           ← NEW, strip ANSI + detect assistant turns
├── quickactions.js                   ← NEW, quick actions bar
├── voice.js                          ← NEW, Web Speech wrapper
├── vendor/
│   ├── marked.min.js                 ← NEW (vendored)
│   └── highlight.min.js              ← NEW (vendored)
└── app.js                            ← MODIFY, add segmented control
```

No Go changes in this phase.

---

### Task 1: ANSI stripping + turn detection

**Files:**
- Create: `pwa/ansi.js`

- [ ] **Step 1: Write the module**

```javascript
// pwa/ansi.js
// Minimal ANSI/VT100 control sequence stripper. Handles CSI (ESC [ ...),
// OSC (ESC ] ... BEL/ST), and common single-char escapes.
const CSI_RE = /\x1b\[[0-?]*[ -\/]*[@-~]/g;
const OSC_RE = /\x1b\][^\x07\x1b]*(\x07|\x1b\\)/g;
const ESC_RE = /\x1b[@-Z\\-_]/g;

export function stripAnsi(s) {
  return s.replace(OSC_RE, '').replace(CSI_RE, '').replace(ESC_RE, '');
}

// Heuristic turn boundary detector for claude/codex TUI output.
// Known markers (as of writing): lines starting with "> " = user echo,
// "● " or "⏺ " = tool/claude marker. Bold/color was already stripped.
export function classifyLine(line) {
  if (line.startsWith('> ')) return { role: 'user', text: line.slice(2) };
  if (line.startsWith('● ') || line.startsWith('⏺ ')) return { role: 'tool', text: line.slice(2) };
  return { role: 'assistant', text: line };
}
```

- [ ] **Step 2: Quick manual sanity check**

```bash
cat <<'EOF' > /tmp/ansi-probe.html
<script type="module">
import { stripAnsi, classifyLine } from '/Users/mjm/projects/iphone-cli-bridge/pwa/ansi.js';
const s = "\x1b[31mhello\x1b[0m world\x1b]0;title\x07!";
console.log(JSON.stringify(stripAnsi(s)));  // "hello world!"
console.log(classifyLine("> tell me about X"));
console.log(classifyLine("⏺ Bash(ls)"));
</script>
EOF
```

(Open in any browser or skip; this is informational. There is no Go test harness for JS in this repo.)

- [ ] **Step 3: Commit**

```bash
git add pwa/ansi.js && git commit -q -m "feat(pwa): ANSI stripper and turn classifier"
```

---

### Task 2: Vendor marked + highlight.js

**Files:**
- Create: `pwa/vendor/marked.min.js`, `pwa/vendor/highlight.min.js`

- [ ] **Step 1: Fetch**

```bash
curl -sSL -o pwa/vendor/marked.min.js     https://cdn.jsdelivr.net/npm/marked@12.0.2/marked.min.js
curl -sSL -o pwa/vendor/highlight.min.js  https://cdn.jsdelivr.net/npm/@highlightjs/cdn-assets@11.9.0/highlight.min.js
curl -sSL -o pwa/vendor/highlight.min.css https://cdn.jsdelivr.net/npm/@highlightjs/cdn-assets@11.9.0/styles/github-dark.min.css
```

- [ ] **Step 2: Load in index.html**

```html
<!-- pwa/index.html, add BEFORE closing </head> -->
<link rel="stylesheet" href="vendor/highlight.min.css">
<script src="vendor/marked.min.js"></script>
<script src="vendor/highlight.min.js"></script>
```

- [ ] **Step 3: Commit**

```bash
git add pwa/vendor/ pwa/index.html && git commit -q -m "feat(pwa): vendor marked + highlight.js"
```

---

### Task 3: Chat renderer

**Files:**
- Create: `pwa/chat.js`

- [ ] **Step 1: Write the module**

```javascript
// pwa/chat.js
// Takes raw PTY bytes, strips ANSI, buffers into logical lines,
// classifies role, and emits DOM updates into a container.
import { stripAnsi, classifyLine } from './ansi.js';

export function createChatRenderer(container) {
  let lineBuf = '';
  let currentBlock = null; // { role, div, textBuf }

  function flushLine(line) {
    const { role, text } = classifyLine(line);
    if (!currentBlock || currentBlock.role !== role) {
      currentBlock = startBlock(role);
    }
    currentBlock.textBuf += text + '\n';
    const rendered = role === 'assistant' ? window.marked.parse(currentBlock.textBuf) : escapeHtml(currentBlock.textBuf);
    currentBlock.body.innerHTML = rendered;
    if (role === 'assistant') {
      currentBlock.body.querySelectorAll('pre code').forEach(b => window.hljs?.highlightElement(b));
      decorateCodeBlocks(currentBlock.body);
    }
    container.scrollTop = container.scrollHeight;
  }

  function startBlock(role) {
    const wrap = document.createElement('div');
    wrap.className = `msg msg-${role}`;
    const label = document.createElement('div');
    label.className = 'msg-label';
    label.textContent = role === 'user' ? 'You' : role === 'assistant' ? 'Claude' : '•';
    const body = document.createElement('div');
    body.className = 'msg-body';
    wrap.append(label, body);
    container.appendChild(wrap);
    return { role, body, textBuf: '' };
  }

  function decorateCodeBlocks(root) {
    root.querySelectorAll('pre').forEach(pre => {
      if (pre.querySelector('.copy-btn')) return;
      const btn = document.createElement('button');
      btn.className = 'copy-btn';
      btn.textContent = 'copy';
      btn.onclick = () => navigator.clipboard?.writeText(pre.innerText).then(() => { btn.textContent = 'copied'; });
      pre.appendChild(btn);
    });
  }

  return {
    push(bytes) {
      const text = stripAnsi(new TextDecoder().decode(bytes));
      lineBuf += text;
      let idx;
      while ((idx = lineBuf.indexOf('\n')) !== -1) {
        const line = lineBuf.slice(0, idx);
        lineBuf = lineBuf.slice(idx + 1);
        flushLine(line);
      }
    },
    clear() { container.innerHTML = ''; currentBlock = null; lineBuf = ''; },
  };
}

function escapeHtml(s) {
  return s.replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
}
```

- [ ] **Step 2: Style additions**

Append to `pwa/style.css`:

```css
.chat { padding: 14px; overflow-y: auto; }
.msg { margin-bottom: 18px; }
.msg-label { font-size: 11px; color: #6b7280; margin-bottom: 4px; letter-spacing: 0.05em; text-transform: uppercase; }
.msg-user .msg-body { background: #1e293b; padding: 10px 14px; border-radius: 10px; display: inline-block; }
.msg-assistant .msg-body { line-height: 1.55; }
.msg-assistant pre { position: relative; background: #000; border: 1px solid #262626; border-radius: 8px; padding: 10px 12px; overflow-x: auto; }
.msg-assistant code { font-family: ui-monospace, monospace; font-size: 12.5px; }
.msg-tool { color: #a3a3a3; font-style: italic; }
.copy-btn { position: absolute; top: 6px; right: 6px; background: #171717; color: #e5e5e5; padding: 4px 8px; font-size: 11px; border-radius: 4px; border: none; }
.segmented { display: inline-flex; background: #171717; border-radius: 8px; padding: 3px; font-size: 12px; }
.segmented button { background: transparent; padding: 5px 10px; border-radius: 6px; color: #888; }
.segmented button.on { background: #404040; color: #fff; }
```

- [ ] **Step 3: Commit**

```bash
git add pwa/chat.js pwa/style.css && git commit -q -m "feat(pwa): chat renderer with markdown and code blocks"
```

---

### Task 4: Segmented control in session view + fan out stream

**Files:**
- Modify: `pwa/app.js`, `pwa/terminal.js`

- [ ] **Step 1: Modify renderSession in app.js**

Replace the existing `renderSession` function with:

```javascript
function renderSession(name) {
  root.innerHTML = `
    <div style="height:100%; display:flex; flex-direction:column">
      <div class="topbar">
        <span><a href="#/">‹</a> <b>${name}</b></span>
        <div class="segmented" id="view-switch">
          <button data-view="chat" class="on">chat</button>
          <button data-view="raw">raw</button>
        </div>
      </div>
      <div id="chat-view" class="chat" style="flex:1; display:block"></div>
      <div id="raw-view" style="flex:1; display:none"></div>
      <div id="input-bar"></div>
      <div class="funckeys" id="funckeys" style="display:none">
        <button data-key="\\u001b">Esc</button>
        <button data-key="\\t">Tab</button>
        <button data-key="\\u001b[A">↑</button>
        <button data-key="\\u001b[B">↓</button>
        <button data-key="\\r">↵</button>
        <button id="ctrl-btn">⎈</button>
      </div>
    </div>`;
  initSessionView({ name });
}
```

- [ ] **Step 2: New session view logic in terminal.js**

Replace `terminal.js` contents with:

```javascript
// pwa/terminal.js
import { AttachConn } from './ws-client.js';
import { createChatRenderer } from './chat.js';

export function initSessionView({ name }) {
  const token = localStorage.getItem('bridge_token');
  const host  = localStorage.getItem('bridge_host');
  const port  = localStorage.getItem('bridge_port');
  const wsURL = `wss://${host}:${port}/ws`;

  const rawContainer  = document.getElementById('raw-view');
  const chatContainer = document.getElementById('chat-view');
  const funckeys = document.getElementById('funckeys');

  const term = new window.Terminal({ fontSize: 13, theme: { background: '#000' } });
  term.open(rawContainer);

  const chat = createChatRenderer(chatContainer);

  let ctrlArmed = false;
  const conn = new AttachConn(wsURL, token, name, {
    onStream: (bytes) => { term.write(bytes); chat.push(bytes); },
    onClosed: () => { term.writeln('\r\n[session closed]'); },
  });

  term.onData((data) => {
    if (ctrlArmed) {
      ctrlArmed = false;
      document.getElementById('ctrl-btn')?.classList.remove('active');
      const ch = data.toLowerCase().charCodeAt(0);
      if (ch >= 97 && ch <= 122) { conn.sendKeys(String.fromCharCode(ch - 96)); return; }
    }
    conn.sendKeys(data);
  });

  // View switcher
  document.getElementById('view-switch').addEventListener('click', (e) => {
    const btn = e.target.closest('button'); if (!btn) return;
    const mode = btn.dataset.view;
    document.querySelectorAll('#view-switch button').forEach(b => b.classList.toggle('on', b === btn));
    chatContainer.style.display = mode === 'chat' ? 'block' : 'none';
    rawContainer.style.display  = mode === 'raw'  ? 'block' : 'none';
    funckeys.style.display      = mode === 'raw'  ? 'flex'  : 'none';
  });

  funckeys.addEventListener('click', (e) => {
    const btn = e.target.closest('button'); if (!btn) return;
    if (btn.id === 'ctrl-btn') {
      ctrlArmed = !ctrlArmed;
      btn.classList.toggle('active', ctrlArmed);
      return;
    }
    const key = btn.dataset.key;
    if (key) conn.sendKeys(decodeEsc(key));
  });

  // Input bar mounted next
  mountInputBar(conn);

  const resize = () => {
    const cols = Math.floor(rawContainer.clientWidth / 8);
    const rows = Math.floor(rawContainer.clientHeight / 18);
    term.resize(cols, rows);
    conn.resize(cols, rows);
  };
  window.addEventListener('resize', resize);
  setTimeout(resize, 100);
}

function decodeEsc(s) {
  return s.replace(/\\u([\dA-F]{4})/gi, (_, h) => String.fromCharCode(parseInt(h, 16)))
          .replace(/\\t/g, '\t').replace(/\\r/g, '\r');
}

function mountInputBar(conn) {
  const bar = document.getElementById('input-bar');
  bar.innerHTML = `
    <div id="qa-row"></div>
    <div class="input-row">
      <input id="prompt-input" placeholder="send to session…">
      <button id="voice-btn">🎙</button>
      <button id="send-btn" class="primary">↑</button>
    </div>`;
  document.getElementById('send-btn').addEventListener('click', () => {
    const v = document.getElementById('prompt-input');
    if (v.value.trim()) { conn.sendKeys(v.value + '\r'); v.value = ''; }
  });
}
```

- [ ] **Step 3: Style the input bar**

Append to `pwa/style.css`:

```css
.input-row { display: flex; gap: 8px; padding: 8px 10px; border-top: 1px solid #262626; }
.input-row input { flex: 1; background: #171717; color: #e5e5e5; border: none; padding: 10px 12px; border-radius: 20px; font-size: 14px; }
.input-row button { width: 40px; height: 40px; border-radius: 50%; }
#qa-row { display: flex; gap: 6px; padding: 6px 10px 0; overflow-x: auto; }
#qa-row button { background: #171717; padding: 6px 10px; border-radius: 14px; white-space: nowrap; font-size: 12px; }
```

- [ ] **Step 4: Smoke-build**

```bash
./bin/bridge-daemon &
sleep 1
curl -sk https://localhost:7823/ | grep -q "bridge" && echo OK
kill %1
```

- [ ] **Step 5: Commit**

```bash
git add pwa/ && git commit -q -m "feat(pwa): chat/raw segmented control + input bar"
```

---

### Task 5: Quick Actions bar

**Files:**
- Create: `pwa/quickactions.js`
- Modify: `pwa/terminal.js`

- [ ] **Step 1: Module**

```javascript
// pwa/quickactions.js
const DEFAULTS = ['continue', 'yes', 'no', '', '/compact'];
const LABELS   = { '': 'Esc' };

export function mountQuickActions(container, onTrigger) {
  const actions = JSON.parse(localStorage.getItem('bridge_qa') || 'null') || DEFAULTS;
  container.innerHTML = actions.map(a =>
    `<button data-qa="${encodeURIComponent(a)}">${LABELS[a] || a}</button>`
  ).join('');
  container.addEventListener('click', (e) => {
    const btn = e.target.closest('button'); if (!btn) return;
    const action = decodeURIComponent(btn.dataset.qa);
    onTrigger(action);
  });
}
```

- [ ] **Step 2: Wire into terminal.js**

In `mountInputBar(conn)`, after setting innerHTML, add:

```javascript
import { mountQuickActions } from './quickactions.js';
...
mountQuickActions(document.getElementById('qa-row'), (action) => {
  // 'continue' style commands submit as full line + Enter;
  // Esc is raw byte only.
  if (action === '') conn.sendKeys('');
  else conn.sendKeys(action + '\r');
});
```

- [ ] **Step 3: Commit**

```bash
git add pwa/quickactions.js pwa/terminal.js && git commit -q -m "feat(pwa): Quick Actions bar with default actions"
```

---

### Task 6: Voice button using Web Speech API

**Files:**
- Create: `pwa/voice.js`
- Modify: `pwa/terminal.js`

- [ ] **Step 1: Module**

```javascript
// pwa/voice.js
export function initVoice(btn, input) {
  const SR = window.SpeechRecognition || window.webkitSpeechRecognition;
  if (!SR) { btn.style.display = 'none'; return; }

  const rec = new SR();
  rec.continuous = false;
  rec.interimResults = true;
  rec.lang = 'en-US';

  let active = false;
  btn.addEventListener('click', () => {
    if (active) { rec.stop(); return; }
    try { rec.start(); active = true; btn.classList.add('active'); }
    catch (e) { console.warn('voice', e); }
  });

  let interimStart = null;
  rec.onresult = (ev) => {
    if (interimStart === null) interimStart = input.value.length;
    let text = '';
    for (let i = ev.resultIndex; i < ev.results.length; i++) text += ev.results[i][0].transcript;
    input.value = input.value.slice(0, interimStart) + text;
  };
  rec.onend = () => { active = false; btn.classList.remove('active'); interimStart = null; };
  rec.onerror = () => { active = false; btn.classList.remove('active'); };
}
```

- [ ] **Step 2: Wire into terminal.js**

In `mountInputBar`, after building the DOM:

```javascript
import { initVoice } from './voice.js';
...
initVoice(document.getElementById('voice-btn'), document.getElementById('prompt-input'));
```

- [ ] **Step 3: Commit**

```bash
git add pwa/voice.js pwa/terminal.js && git commit -q -m "feat(pwa): voice input via Web Speech API"
```

---

### Task 7: MANUAL E2E — Phase 2 on iPhone

- [ ] **Step 1: Rebuild daemon (no Go changes, just to be sure)**

```bash
go build -o bin/bridge-daemon ./cmd/bridge-daemon
```

- [ ] **Step 2: Start daemon + start bed claude**

```bash
./bin/bridge-daemon &
./scripts/bed claude
```

- [ ] **Step 3: On iPhone**

1. Open PWA
2. Tap `bed-iphone-cli-bridge-claude`
3. Default view should be **chat**. Type `hi` in the input → `↑` → see echo in chat.
4. Ask claude "show me a python hello world" → code block renders with `copy` button.
5. Tap segmented control → **raw** → see full TUI.
6. Tap 🎙 → grant mic permission → speak "what is two plus two" → text appears in input.
7. Tap Quick Actions `continue` button → "continue\r" sent.

- [ ] **Step 4: Commit**

```bash
git commit -q --allow-empty -m "test(e2e): phase 2 manual E2E passed"
```

---

## Self-Review Checklist

- [ ] Spec 7.1 chat view — Tasks 1, 3, 4
- [ ] Spec 7.2 raw view unchanged — preserved in Task 4 segmented control
- [ ] Spec 7.3 Quick Actions — Task 5
- [ ] Spec 7.4 voice — Task 6
- [ ] Chat/raw bytes come from same WS subscription — Task 4 onStream fans out
- [ ] No regressions to Phase 1 E2E — rerun via Phase 1 Task 13 or Phase 2 Task 7

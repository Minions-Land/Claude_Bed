// terminal.js — Session view with chat + raw views

import { AttachConn } from './ws-client.js';

export function initSessionView({ name, wsURL, token }) {
  const rawContainer  = document.getElementById('term');
  const chatContainer = document.getElementById('chat-view');
  const rawWrap       = document.getElementById('raw-view');
  const funckeys      = document.getElementById('funckeys');

  const term = new window.Terminal({
    convertEol: false,
    fontFamily: 'ui-monospace, Menlo, monospace',
    fontSize: 13,
    theme: { background: '#000000', foreground: '#e5e5e5' },
  });
  term.open(rawContainer);

  // Lightweight chat renderer: ANSI-strip bytes, append to <pre>.
  // Markdown rendering is a phase-2 nicety; for phase 1 we just show
  // plain text so users can verify the stream is intact.
  const chatPre = document.createElement('pre');
  chatPre.style.whiteSpace = 'pre-wrap';
  chatPre.style.fontFamily = 'ui-monospace, monospace';
  chatPre.style.fontSize = '13px';
  chatPre.style.margin = '0';
  chatContainer.appendChild(chatPre);

  function stripAnsi(s) {
    return s.replace(/\x1b\][^\x07\x1b]*(\x07|\x1b\\)/g, '')
            .replace(/\x1b\[[0-?]*[ -\/]*[@-~]/g, '')
            .replace(/\x1b[@-Z\\-_]/g, '');
  }

  let ctrlArmed = false;
  const conn = new AttachConn(wsURL, token, name, {
    onStream: (bytes, { replay } = {}) => {
      if (replay) {
        term.reset();
        chatPre.textContent = '';
      }
      term.write(bytes);
      const text = new TextDecoder().decode(bytes);
      chatPre.textContent += stripAnsi(text);
      chatContainer.scrollTop = chatContainer.scrollHeight;
    },
    onClosed: () => {
      term.writeln('\r\n[session closed]');
      setTimeout(() => { location.hash = '#/'; }, 1500);
    },
    onConn: (state) => { /* could display a banner */ },
  });

  term.onData((data) => {
    if (ctrlArmed) {
      ctrlArmed = false;
      document.getElementById('ctrl-btn')?.classList.remove('active');
      const ch = data.toLowerCase().charCodeAt(0);
      if (ch >= 97 && ch <= 122) {
        conn.sendKeys(String.fromCharCode(ch - 96));
        return;
      }
    }
    conn.sendKeys(data);
  });

  // View switcher
  document.getElementById('view-switch').addEventListener('click', (e) => {
    const btn = e.target.closest('button'); if (!btn) return;
    const mode = btn.dataset.view;
    document.querySelectorAll('#view-switch button').forEach(b => b.classList.toggle('on', b === btn));
    chatContainer.style.display = mode === 'chat' ? 'block' : 'none';
    rawWrap.style.display       = mode === 'raw'  ? 'block' : 'none';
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

  mountInputBar(conn);

  const resize = () => {
    const w = rawContainer.clientWidth || 320;
    const h = rawContainer.clientHeight || 400;
    const cols = Math.max(20, Math.floor(w / 8));
    const rows = Math.max(10, Math.floor(h / 18));
    term.resize(cols, rows);
    conn.resize(cols, rows);
  };
  window.addEventListener('resize', resize);
  setTimeout(resize, 200);
}

function decodeEsc(s) {
  return s.replace(/\\u([\dA-F]{4})/gi, (_, h) => String.fromCharCode(parseInt(h, 16)))
          .replace(/\\t/g, '\t')
          .replace(/\\r/g, '\r');
}

function mountInputBar(conn) {
  const bar = document.getElementById('input-bar');
  bar.innerHTML = `
    <div id="qa-row"></div>
    <div class="input-row">
      <input id="prompt-input" placeholder="send to session…">
      <button id="voice-btn" title="voice">🎙</button>
      <button id="send-btn" class="primary" title="send">↑</button>
    </div>`;

  const input = document.getElementById('prompt-input');
  const sendBtn = document.getElementById('send-btn');
  function sendPrompt() {
    const v = input.value;
    if (!v.trim()) return;
    conn.sendKeys(v + '\r');
    input.value = '';
  }
  sendBtn.addEventListener('click', sendPrompt);
  input.addEventListener('keydown', (e) => { if (e.key === 'Enter') { e.preventDefault(); sendPrompt(); } });

  // Quick Actions (phase 1 minimal: hard-coded)
  const qa = document.getElementById('qa-row');
  const DEFAULTS = [
    { label: 'continue', text: 'continue', enter: true },
    { label: 'yes',      text: 'yes',      enter: true },
    { label: 'no',       text: 'no',       enter: true },
    { label: 'Esc',      text: '\x1b',     enter: false },
    { label: '/compact', text: '/compact', enter: true },
  ];
  qa.innerHTML = DEFAULTS.map((a, i) => `<button data-i="${i}">${a.label}</button>`).join('');
  qa.addEventListener('click', (e) => {
    const btn = e.target.closest('button'); if (!btn) return;
    const a = DEFAULTS[Number(btn.dataset.i)];
    conn.sendKeys(a.text + (a.enter ? '\r' : ''));
  });

  // Voice (Web Speech API, Safari 14.1+)
  const voiceBtn = document.getElementById('voice-btn');
  const SR = window.SpeechRecognition || window.webkitSpeechRecognition;
  if (!SR) {
    voiceBtn.style.opacity = '0.4';
    voiceBtn.title = 'voice input not available on this device';
  } else {
    const rec = new SR();
    rec.continuous = false;
    rec.interimResults = true;
    rec.lang = 'en-US';
    let active = false;
    let interimStart = null;
    voiceBtn.addEventListener('click', () => {
      if (active) { try { rec.stop(); } catch {} return; }
      try { rec.start(); active = true; voiceBtn.classList.add('active'); interimStart = input.value.length; }
      catch (e) { console.warn('voice', e); }
    });
    rec.onresult = (ev) => {
      let text = '';
      for (let i = ev.resultIndex; i < ev.results.length; i++) text += ev.results[i][0].transcript;
      input.value = input.value.slice(0, interimStart) + text;
    };
    rec.onend = () => { active = false; voiceBtn.classList.remove('active'); };
    rec.onerror = () => { active = false; voiceBtn.classList.remove('active'); };
  }
}

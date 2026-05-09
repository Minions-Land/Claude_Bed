// app.js — client-side router
import { initPair } from './pair.js';
import { initSessionsList } from './ws-client.js';
import { initSessionView } from './terminal.js';

const root = document.getElementById('root');

function token() { return localStorage.getItem('bridge_token'); }
function host()  { return localStorage.getItem('bridge_host'); }
function port()  { return localStorage.getItem('bridge_port'); }

function wsURL() { return `wss://${host()}:${port()}/ws`; }

function route() {
  const hash = location.hash || '#/';
  if (!token() || !host()) { renderPair(); return; }
  if (hash.startsWith('#/s/')) {
    renderSession(decodeURIComponent(hash.slice(4)));
  } else {
    renderList();
  }
}

function renderPair() {
  root.innerHTML = `
    <div class="page">
      <h2>Pair device</h2>
      <p>On your Mac menubar, click <b>Pair new device</b> and copy the JSON. Paste it below.</p>
      <textarea id="pair-input" class="pair-nonce" rows="6" placeholder='{"host":"...","port":7823,"nonce":"...","fp":"..."}'></textarea>
      <p class="fp-line">Before tapping Pair, compare the first 12 chars of the <b>fp</b> field here with the fingerprint printed by the daemon on the Mac.</p>
      <button class="primary" id="pair-go">Pair</button>
      <p id="pair-status"></p>
      <p class="fp-line">Tip: if you haven't visited this site before, Safari will warn about an untrusted certificate. Tap "Show Details" → "visit this website" once; after that this page works normally.</p>
    </div>`;
  initPair({
    onPaired: ({ token, host, port }) => {
      localStorage.setItem('bridge_token', token);
      localStorage.setItem('bridge_host', host);
      localStorage.setItem('bridge_port', String(port));
      location.hash = '#/';
      route();
    },
    setStatus: (s) => { document.getElementById('pair-status').textContent = s; },
  });
}

function renderList() {
  root.innerHTML = `
    <div class="page">
      <div class="topbar"><b>Sessions</b><span id="conn-state">…</span></div>
      <div id="list"></div>
      <p class="fp-line" style="margin-top:24px">Run <code>bed claude</code> on your Mac to make a session show up here.</p>
      <p><a href="#" id="forget">Forget this device (re-pair)</a></p>
    </div>`;
  document.getElementById('forget').addEventListener('click', (e) => {
    e.preventDefault();
    localStorage.clear();
    location.hash = '#/';
    route();
  });
  initSessionsList(wsURL(), token(), {
    setConn: (s) => { document.getElementById('conn-state').textContent = s; },
    render: (names) => {
      const list = document.getElementById('list');
      if (!names || names.length === 0) {
        list.innerHTML = `<div class="row empty"><div class="row-title">No sessions</div><div class="row-sub">Run <code>bed claude</code> on your Mac.</div></div>`;
        return;
      }
      list.innerHTML = names.map(n => `
        <div class="row" onclick="location.hash='#/s/${encodeURIComponent(n)}'">
          <div class="row-title">${escapeHtml(n)}</div>
          <div class="row-sub">tap to attach</div>
        </div>`).join('');
    },
  });
}

function renderSession(name) {
  root.innerHTML = `
    <div style="height:100%; display:flex; flex-direction:column">
      <div class="topbar">
        <span><a href="#/">‹</a> <b>${escapeHtml(name)}</b></span>
        <div class="segmented" id="view-switch">
          <button data-view="chat" class="on">chat</button>
          <button data-view="raw">raw</button>
        </div>
      </div>
      <div id="chat-view" class="chat" style="display:block"></div>
      <div id="raw-view" class="term-wrap" style="display:none"><div id="term"></div></div>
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
  initSessionView({ name, wsURL: wsURL(), token: token() });
}

function escapeHtml(s) {
  return String(s).replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
}

window.addEventListener('hashchange', route);
route();

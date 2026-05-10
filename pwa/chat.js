// pwa/chat.js
// Renders PTY bytes as a ChatGPT-style message stream.
//
// Design:
//   - We do NOT fully parse the TUI. Instead, we strip ANSI, buffer lines,
//     classify each line as user / tool / assistant via cheap heuristics,
//     and let `marked` render assistant lines as markdown.
//   - Structured signal frames (code_block / permission) come from the
//     daemon's Pattern Spotter and render as standalone cards inline with
//     the text flow.
//
// Exposes:
//   createChatRenderer(container) → { push(bytes), signal(sig, onResolve), clear() }

import { stripAnsi, classifyLine } from './ansi.js';

export function createChatRenderer(container) {
  let lineBuf = '';
  let currentBlock = null; // { role, body, textBuf }

  function escapeHtml(s) {
    return String(s).replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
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
      btn.onclick = () => {
        navigator.clipboard?.writeText(pre.innerText).then(() => {
          btn.textContent = 'copied';
          setTimeout(() => (btn.textContent = 'copy'), 1500);
        });
      };
      pre.appendChild(btn);
    });
  }

  function flushLine(line) {
    const { role, text } = classifyLine(line);
    if (!currentBlock || currentBlock.role !== role) {
      currentBlock = startBlock(role);
    }
    currentBlock.textBuf += text + '\n';

    if (role === 'assistant' && window.marked) {
      currentBlock.body.innerHTML = window.marked.parse(currentBlock.textBuf);
      if (window.hljs) {
        currentBlock.body.querySelectorAll('pre code').forEach(b => {
          try { window.hljs.highlightElement(b); } catch (e) {}
        });
      }
      decorateCodeBlocks(currentBlock.body);
    } else {
      // user / tool — plain text, preserve newlines
      currentBlock.body.textContent = currentBlock.textBuf;
    }

    container.scrollTop = container.scrollHeight;
  }

  function renderPermission(meta) {
    const card = document.createElement('div');
    card.className = 'perm-card';
    const options = (meta.options_csv || '').split('|').filter(Boolean);
    const btns = options.length > 0
      ? options.map((o, i) => `<button data-pick="${i + 1}" class="${i === 0 ? 'primary' : ''}">${escapeHtml(o)}</button>`).join('')
      : `<button data-pick="1" class="primary">Allow</button><button data-pick="2">Deny</button>`;
    card.innerHTML = `
      <div class="perm-label">⚠️ permission requested</div>
      <div class="perm-prompt">${escapeHtml(meta.prompt || 'Allow?')}</div>
      <div class="perm-buttons">${btns}</div>`;
    container.appendChild(card);
    container.scrollTop = container.scrollHeight;
    return card;
  }

  return {
    push(bytes) {
      const text = stripAnsi(new TextDecoder().decode(bytes));
      lineBuf += text;
      let idx;
      while ((idx = lineBuf.indexOf('\n')) !== -1) {
        const line = lineBuf.slice(0, idx).replace(/\r$/, '');
        lineBuf = lineBuf.slice(idx + 1);
        flushLine(line);
      }
    },
    signal(sig, onResolve) {
      if (sig.kind === 'permission') {
        const card = renderPermission(sig.meta || {});
        card.addEventListener('click', (e) => {
          const b = e.target.closest('button[data-pick]'); if (!b) return;
          onResolve?.(Number(b.dataset.pick));
          card.querySelectorAll('button').forEach(x => x.disabled = true);
          b.classList.add('picked');
        });
      }
      // code_block: no-op — markdown renderer picks it up from the byte stream
      //             anyway. We could later highlight that particular block.
    },
    clear() {
      container.innerHTML = '';
      currentBlock = null;
      lineBuf = '';
    },
  };
}

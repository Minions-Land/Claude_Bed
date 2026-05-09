// ws-client.js — WebSocket helpers

// initSessionsList keeps a connection alive that fetches the session list.
export function initSessionsList(url, token, { setConn, render }) {
  let ws;
  let backoff = 1000;
  function connect() {
    setConn?.('connecting…');
    ws = new WebSocket(url);
    ws.onopen = () => {
      backoff = 1000;
      ws.send(JSON.stringify({ t: 'auth', token }));
    };
    ws.onmessage = (ev) => {
      const f = JSON.parse(ev.data);
      if (f.t === 'hello') {
        setConn?.('connected');
        ws.send(JSON.stringify({ t: 'list' }));
      } else if (f.t === 'sessions') {
        render(f.list || []);
      } else if (f.t === 'error') {
        setConn?.(`error: ${f.code}`);
      }
    };
    ws.onclose = () => {
      setConn?.('disconnected, retrying…');
      setTimeout(connect, backoff);
      backoff = Math.min(backoff * 2, 30000);
    };
  }
  connect();
  return { refresh: () => ws?.readyState === 1 && ws.send(JSON.stringify({ t: 'list' })) };
}

// AttachConn: streams bytes and signals for a single session with reconnect.
export class AttachConn {
  constructor(url, token, session, { onStream, onSignal, onClosed, onConn }) {
    this.url = url;
    this.token = token;
    this.session = session;
    this.onStream = onStream;
    this.onSignal = onSignal;
    this.onClosed = onClosed;
    this.onConn = onConn;
    this.backoff = 1000;
    this.stopped = false;
    this.connect();
  }
  stop() { this.stopped = true; try { this.ws?.close(); } catch {} }
  connect() {
    this.onConn?.('connecting');
    this.ws = new WebSocket(this.url);
    this.ws.onopen = () => {
      this.backoff = 1000;
      this.ws.send(JSON.stringify({ t: 'auth', token: this.token }));
    };
    this.ws.onmessage = (ev) => {
      const f = JSON.parse(ev.data);
      if (f.t === 'hello') {
        this.onConn?.('connected');
        this.ws.send(JSON.stringify({ t: 'attach', session: this.session, view: 'raw' }));
      } else if (f.t === 'stream') {
        const bin = Uint8Array.from(atob(f.bytes), c => c.charCodeAt(0));
        this.onStream?.(bin, { replay: !!f.replay });
      } else if (f.t === 'signal') {
        let meta = {};
        try { meta = JSON.parse(f.meta || '{}'); } catch {}
        this.onSignal?.({ kind: f.kind, meta });
      } else if (f.t === 'closed') {
        this.onClosed?.();
      } else if (f.t === 'error') {
        console.warn('ws error', f);
      }
    };
    this.ws.onclose = () => {
      if (this.stopped) return;
      this.onConn?.('disconnected, retrying…');
      setTimeout(() => this.connect(), this.backoff);
      this.backoff = Math.min(this.backoff * 2, 30000);
    };
  }
  sendKeys(data) {
    if (this.ws?.readyState !== 1) return;
    this.ws.send(JSON.stringify({ t: 'keys', session: this.session, data }));
  }
  resize(cols, rows) {
    if (this.ws?.readyState !== 1) return;
    this.ws.send(JSON.stringify({ t: 'resize', session: this.session, cols, rows }));
  }
}

// pair.js
export function initPair({ onPaired, setStatus }) {
  document.getElementById('pair-go').addEventListener('click', async () => {
    let payload;
    try {
      payload = JSON.parse(document.getElementById('pair-input').value.trim());
    } catch (e) {
      setStatus('Not valid JSON.');
      return;
    }
    if (!payload.host || !payload.port || !payload.nonce) {
      setStatus('Missing host/port/nonce.');
      return;
    }
    setStatus('Pairing…');
    try {
      const res = await fetch(`https://${payload.host}:${payload.port}/pair`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ nonce: payload.nonce, device_name: 'iPhone' }),
      });
      if (!res.ok) {
        const t = await res.text();
        setStatus(`failed (${res.status}): ${t}`);
        return;
      }
      const data = await res.json();
      onPaired({ token: data.token, host: payload.host, port: payload.port });
    } catch (e) {
      setStatus(`error: ${e.message}. If you haven't accepted the cert, first visit https://${payload.host}:${payload.port}/ in Safari and tap "visit this website".`);
    }
  });
}

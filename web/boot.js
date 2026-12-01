// The page's bootstrap, kept in a file of its own so that the Content-Security-
// Policy can say script-src 'self' and need not say 'unsafe-inline': a policy
// that allows inline script lets any markup that ever reaches the page run.

// Stream the wasm so the progress bar means something, then start it.
(async function () {
  const stage = document.getElementById('stage');
  const fill = document.getElementById('fill');
  const pct = document.getElementById('pct');
  const err = document.getElementById('err');
  const fail = (e) => { err.textContent = String(e && e.stack || e); err.classList.add('show'); };
  try {
    const res = await fetch('main.wasm');
    if (!res.ok) throw new Error('main.wasm: ' + res.status);
    const total = Number(res.headers.get('content-length')) || 0;
    const chunks = [];
    let got = 0;
    const reader = res.body.getReader();
    for (;;) {
      const { done, value } = await reader.read();
      if (done) break;
      chunks.push(value);
      got += value.length;
      if (total) {
        const p = Math.round(got / total * 100);
        fill.style.width = p + '%';
        pct.textContent = p + '%';
      }
    }
    const bytes = new Uint8Array(got);
    let at = 0;
    for (const c of chunks) { bytes.set(c, at); at += c.length; }
    fill.style.width = '100%'; pct.textContent = '100%';

    const go = new Go();
    const mod = await WebAssembly.instantiate(bytes, go.importObject);
    stage.classList.add('ready');
    go.run(mod.instance);
  } catch (e) { fail(e); }
})();

// Keep working with the network off.
if ('serviceWorker' in navigator) {
  navigator.serviceWorker.register('sw.js').catch(() => {});
}

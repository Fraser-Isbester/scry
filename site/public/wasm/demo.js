(async () => {
  const status = document.getElementById('scry-status');
  const termEl = document.getElementById('scry-term');
  if (!termEl || !window.Terminal || !window.Go) {
    if (status) status.textContent = 'Run the WASM build first to generate site/public/wasm/scry.wasm.';
    return;
  }

  const term = new window.Terminal({
    cursorBlink: false,
    fontSize: 13,
    fontFamily: "'JetBrains Mono', 'SF Mono', Menlo, Consolas, monospace",
    theme: { background: '#141414', foreground: '#e6e6e6' },
    convertEol: false,
  });
  const fitAddon = new window.FitAddon.FitAddon();
  term.loadAddon(fitAddon);
  term.open(termEl);
  fitAddon.fit();

  try {
    const go = new window.Go();
    const resp = await fetch('/labs/scry/wasm/scry.wasm');
    if (!resp.ok) {
      throw new Error(`HTTP ${resp.status} — build scry.wasm first`);
    }
    const result = await WebAssembly.instantiateStreaming(resp, go.importObject);
    go.run(result.instance);

    for (let i = 0; i < 100 && typeof window.__scryStart !== 'function'; i++) {
      await new Promise((r) => setTimeout(r, 25));
    }

    if (status) status.style.display = 'none';
    window.__scryStart(term.cols, term.rows, (ansi) => term.write(ansi));
    term.onData((data) => {
      if (typeof window.__scryInput === 'function') window.__scryInput(data);
    });
    window.addEventListener('resize', () => {
      fitAddon.fit();
      if (typeof window.__scryResize === 'function') window.__scryResize(term.cols, term.rows);
    });
    term.focus();
  } catch (err) {
    if (status) status.textContent = 'Failed to start scry.wasm: ' + err;
  }
})();

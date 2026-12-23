(() => {
  const status = document.getElementById('scry-status');
  const termEl = document.getElementById('scry-term');
  if (!termEl || !window.Terminal || !window.openpty) {
    if (status) status.textContent = 'Run ./hack/wasm-demo/build.sh to build site/public/wasm-c2w/ first.';
    return;
  }

  const term = new window.Terminal({
    cursorBlink: false,
    fontSize: 13,
    fontFamily: "'JetBrains Mono', 'SF Mono', Menlo, Consolas, monospace",
    theme: { background: '#141414', foreground: '#e6e6e6' },
  });
  const fitAddon = new window.FitAddon.FitAddon();
  term.loadAddon(fitAddon);
  term.open(termEl);
  fitAddon.fit();

  const { master, slave } = window.openpty();
  term.loadAddon(master);

  if (typeof window.createEmscriptenModule !== 'function') {
    if (status) {
      status.textContent = 'WASM bundle not found at /labs/scry/wasm-c2w/load.js — run ./hack/wasm-demo/build.sh first.';
    }
    return;
  }

  window.createEmscriptenModule({
    pty: slave,
    locateFile: (p) => '/labs/scry/wasm-c2w/' + p,
    onRuntimeInitialized: () => {
      if (status) status.style.display = 'none';
      term.focus();
    },
  });

  window.addEventListener('resize', () => fitAddon.fit());
})();

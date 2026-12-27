// Secondary-window helper used by the demo multi-window self test. It proves a
// second view has its own bindings (demoEcho/demoSecondaryReady/
// demoSecondaryDone) and events bridge (secondary:event) independent of the
// main window.
(async () => {
  const status = document.getElementById('status');
  const echo = await window.demoEcho('secondary-window');
  if (status) status.textContent = echo;
  if (window.events) {
    window.events.on('secondary:event', (msg) => {
      if (typeof window.demoSecondaryDone === 'function') {
        window.demoSecondaryDone(echo + '|' + String(msg));
      }
    });
  }
  if (typeof window.demoSecondaryReady === 'function') {
    window.demoSecondaryReady(echo);
  } else if (typeof window.demoSecondaryDone === 'function') {
    window.demoSecondaryDone(echo);
  }
})().catch((e) => {
  if (typeof window.demoSecondaryDone === 'function') {
    window.demoSecondaryDone('error: ' + String(e));
  }
});

// What is wrong with a drawn page, for shot-extras.mjs, or undefined: an
// alert other than the one the shot expects (`expected`, a selector the alert
// itself matches), the expected alert not drawn, or a route the fixture does
// not answer. Run in the page (page.evaluate), so it uses the DOM only; a
// test hands it another root than the document.
export function drawnWrong(expected, root = document) {
  const alerts = [...root.querySelectorAll('[role="alert"]')];
  for (const alert of alerts) {
    if (expected !== null && alert.matches(expected)) continue;
    return `a failure is drawn: ${alert.textContent ?? ''}`;
  }
  if (expected !== null && !alerts.some((alert) => alert.matches(expected))) return `the expected alert ${expected} is not drawn`;
  const text = root === document ? document.body.innerText : root.textContent;
  const missing = /no fixture for \S+/.exec(text ?? '');
  return missing === null ? undefined : missing[0];
}

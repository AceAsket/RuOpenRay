// Redact rendered content only. Drafts, action identifiers and transport
// requests keep the original values and are never rebuilt from masked text.
const identifyingText = /(?:\b(?:[a-z][a-z0-9+.-]*:\/\/[^\s<>]+|(?:[\w-]+\.)+[a-z]{2,63}\b|(?:\d{1,3}\.){3}\d{1,3}\b|[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12})|(?:[0-9a-f]{2}:){5}[0-9a-f]{2}|(?:[0-9a-f]{0,4}:){2,}[0-9a-f:]{1,39}|[a-z0-9_+/-]{28,}={0,2})/gi;
const mask = (value) => value.replace(identifyingText, '••••');

let observer;

export function protectPrivateView(root, enabled) {
  observer?.disconnect();
  if (!enabled) return;
  maskPrivateView(root);
  if (typeof MutationObserver !== 'function') return;
  observer = new MutationObserver((changes) => {
    for (const change of changes) {
      if (change.type === 'attributes') {
        maskAttributes(change.target);
        continue;
      }
      if (change.type === 'characterData') maskText(change.target);
      for (const node of change.addedNodes) {
        if (node.nodeType === 1) maskPrivateView(node);
        if (node.nodeType === 3) maskText(node);
      }
    }
  });
  observer.observe(root, { subtree: true, childList: true, characterData: true,
    attributeFilter: ['title', 'aria-label', 'placeholder'] });
}

function maskAttributes(element) {
  for (const key of ['title', 'aria-label', 'placeholder']) {
    const value = element.getAttribute(key);
    if (!value) continue;
    const redacted = element.closest('[data-sensitive]') ? 'Скрыто' : mask(value);
    if (redacted !== value) element.setAttribute(key, redacted);
  }
}

function maskText(node) {
  const parent = node.parentElement;
  if (!parent || !node.data.trim() || parent.closest('textarea, script, style, [contenteditable]')) return;
  const redacted = parent.closest('[data-sensitive]') ? '••••' : mask(node.data);
  if (node.data === redacted) return;
  if (parent.tagName === 'OPTION' && !parent.hasAttribute('value')) parent.value = parent.textContent;
  node.data = redacted;
}

export function maskPrivateView(root) {
  if (!root?.ownerDocument?.createTreeWalker) return;
  maskAttributes(root);
  root.querySelectorAll('[title], [aria-label], [placeholder]').forEach(maskAttributes);
  for (const input of root.querySelectorAll('input:not([type]), input[type="text"], input[type="url"], input[type="email"], input[type="search"]')) {
    if (input.value && (mask(input.value) !== input.value || /key|token|password|subscription|hwid|secret|chatid|endpoint/i.test(input.id))) {
      input.type = 'password';
      input.autocomplete = 'off';
    }
  }
  const walker = root.ownerDocument.createTreeWalker(root, 4);
  while (walker.nextNode()) maskText(walker.currentNode);
}

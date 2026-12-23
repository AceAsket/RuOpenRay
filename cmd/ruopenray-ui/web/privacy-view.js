// Redact rendered content only. Drafts, action identifiers and transport
// requests keep the original values and are never rebuilt from masked text.
const identifyingText = /(?:\b(?:[a-z][a-z0-9+.-]*:\/\/[^\s<>]+|(?:[\w-]+\.)+(?!(?:json|dat|css|mjs|js|nft|conf|log|txt|uci|yaml|yml|sh|go|md|zip|gz|apk|ipk|png|jpg|jpeg|svg|ico|html|xml|dgst|bak|tmp|lock|pid)\b)[a-z]{2,63}\b|(?:\d{1,3}\.){3}\d{1,3}\b|[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12})|(?:[0-9a-f]{2}:){5}[0-9a-f]{2}|(?<![0-9a-f:])(?:(?:[0-9a-f]{1,4}:){3,7}[0-9a-f]{1,4}|(?:[0-9a-f]{1,4}:){1,7}:|:(?::[0-9a-f]{1,4}){1,7}|(?:[0-9a-f]{1,4}:){1,6}:[0-9a-f]{1,4})(?![0-9a-f:])|(?<![\w./+-])(\/(?:etc|usr|var|tmp|opt|root|proc|sys|dev|bin|sbin|lib|home)\/[^\s<>]*)|([a-z0-9_+/-]{28,}={0,2}))/gi;
const privateInputSelector = 'input:not([type]), input[type="text"], input[type="url"], input[type="email"], input[type="search"]';
const mask = (value) => value.replace(identifyingText, (match, fsPath, token) => {
  if (fsPath) return match;
  if (token) {
    const isHex = /^[a-f0-9]{32,}$/i.test(token);
    const isMixed = /[A-Z]/.test(token) && /[a-z]/.test(token) && /\d/.test(token);
    const isBase64Key = token.endsWith('=') || token.includes('+');
    if (!isHex && !isMixed && !isBase64Key) return match;
  }
  return '••••';
});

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
  if (parent.tagName === 'OPTION' && !parent.hasAttribute('value')) parent.setAttribute('value', parent.textContent);
  node.data = redacted;
}

export function maskPrivateView(root) {
  if (!root?.ownerDocument?.createTreeWalker) return;
  maskAttributes(root);
  root.querySelectorAll?.('[title], [aria-label], [placeholder]').forEach(maskAttributes);
  const inputs = [];
  if (root.matches?.(privateInputSelector)) inputs.push(root);
  if (root.querySelectorAll) inputs.push(...root.querySelectorAll(privateInputSelector));
  for (const input of inputs) {
    if (input.value && (mask(input.value) !== input.value || /key|token|password|subscription|hwid|secret|chatid|endpoint/i.test(input.id))) {
      input.type = 'password';
      input.autocomplete = 'off';
    }
  }
  const walker = root.ownerDocument.createTreeWalker(root, 4);
  while (walker.nextNode()) maskText(walker.currentNode);
}

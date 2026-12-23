function closeMenu(menu) {
  menu.removeAttribute('open');
  menu.querySelector('button.row-more-trigger')?.setAttribute('aria-expanded', 'false');
}

export function bindRowMenusAndFoldableHelp() {
  if (typeof document === 'undefined' || !document.querySelectorAll) return;
  const menus = [...document.querySelectorAll('.row-more-menu')];
  menus.forEach((menu) => {
    const trigger = menu.querySelector('button.row-more-trigger');
    trigger?.addEventListener('click', (event) => {
      event.preventDefault();
      event.stopPropagation();
      trigger.setAttribute('aria-expanded', String(menu.toggleAttribute('open')));
      menu.dispatchEvent(new Event('toggle'));
    });
    menu.addEventListener('toggle', () => {
      if (!menu.hasAttribute("open")) return;
      const panel = menu.querySelector('.row-more-popover');
      if (panel) {
        const rect = menu.getBoundingClientRect();
        menu.classList.toggle('opens-up', window.innerHeight - rect.bottom < panel.offsetHeight + 8 && rect.top > window.innerHeight - rect.bottom);
      }
      menus.forEach((other) => {
        if (other !== menu && other.hasAttribute("open")) closeMenu(other);
      });
    });
    menu.querySelectorAll('.row-more-item').forEach((btn) => {
      btn.addEventListener('click', () => { closeMenu(menu); });
    });
  });
  if (!document.__ruopenrayRowMenuDismissBound && typeof document.addEventListener === 'function') {
    document.__ruopenrayRowMenuDismissBound = true;
    document.addEventListener('click', (event) => {
      const inside = event.target?.closest?.('.row-more-menu');
      document.querySelectorAll('.row-more-menu[open]').forEach((openMenu) => {
        if (openMenu !== inside) closeMenu(openMenu);
      });
    });
    document.addEventListener('keydown', (event) => {
      if (event.key !== 'Escape') return;
      const openMenus = [...document.querySelectorAll('.row-more-menu[open]')];
      if (!openMenus.length) return;
      event.preventDefault();
      event.stopPropagation();
      openMenus.forEach((openMenu) => {
        closeMenu(openMenu);
        openMenu.querySelector(".row-more-trigger")?.focus();
      });
    });
  }
  document.querySelectorAll('[data-help-fold="1"], .field-hint, .settings-note, .panel-note, .form-note').forEach((node) => {
    const explicit = node.dataset.helpFold === '1';
    const text = String(node.textContent || '').trim();
    if ((!explicit && text.length < 130) || node.dataset.helpFoldBound) return;
    node.dataset.helpFoldBound = '1';
    node.dataset.helpFold = '1';
    node.title = 'Нажмите, чтобы развернуть описание';
    node.addEventListener('click', () => {
      const expanded = node.dataset.helpExpanded === '1';
      node.dataset.helpExpanded = expanded ? '0' : '1';
    });
  });
}

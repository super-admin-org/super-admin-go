/**
 * Super Admin - Tailwind Light Template
 *
 * UI component replacements for Bootstrap JS
 * Provides: dropdown, modal, tab, collapse, tooltip, popover.
 *
 * Also exposes a minimal `window.bootstrap` compatibility layer (Modal, Popover,
 * Tooltip, Tab, Collapse, Dropdown) so the shared admin scripts and PHP emitted
 * scripts keep working without Bootstrap being loaded.
 */

const SuperAdminUI = {
  _bound: false,

  /**
   * Initialize all UI components on the page.
   * Document-level listeners are bound only once; per-element
   * initializers are idempotent so this is safe to call after PJAX loads.
   */
  init() {
    if (!this._bound) {
      this._bound = true;
      this.initDropdowns();
      this.initCollapses();
      this.initTabs();
      this.initModals();
    }
    this.initTooltips();
  },

  /* ------------------------------------------------------------------ */
  /* helpers                                                            */
  /* ------------------------------------------------------------------ */

  resolve(target) {
    if (!target) return null;
    if (target instanceof Element) return target;
    if (typeof target !== 'string' || target === '#' || target === '') return null;
    try {
      return document.querySelector(target);
    } catch (_) {
      return null;
    }
  },

  targetOf(trigger) {
    const explicit = trigger.getAttribute('data-sa-target') || trigger.getAttribute('data-bs-target');
    if (explicit) return explicit;
    const href = trigger.getAttribute('href') || '';
    return /^#./.test(href) ? href : null;
  },

  fire(el, name, detail) {
    const event = new CustomEvent(name, { bubbles: true, cancelable: true, detail: detail || {} });
    if (detail && detail.relatedTarget) {
      event.relatedTarget = detail.relatedTarget;
    }
    el.dispatchEvent(event);
    return event;
  },

  /* ------------------------------------------------------------------ */
  /* Dropdown                                                           */
  /* ------------------------------------------------------------------ */

  dropdownMenu(trigger) {
    const explicit = trigger.getAttribute('data-sa-target') || trigger.getAttribute('data-bs-target');
    if (explicit) return this.resolve(explicit);
    const next = trigger.nextElementSibling;
    if (next) return next;
    return trigger.parentElement ? trigger.parentElement.querySelector('.dropdown-menu') : null;
  },

  openDropdown(menu, trigger) {
    if (trigger) this.fire(trigger, 'show.bs.dropdown', { relatedTarget: trigger });
    menu.classList.remove('hidden');
    menu.classList.add('sa-dropdown-open', 'show');
    if (trigger) {
      trigger.setAttribute('aria-expanded', 'true');
      menu._saTrigger = trigger;
    }
  },

  closeDropdown(menu) {
    const trigger = menu._saTrigger;
    if (trigger) this.fire(trigger, 'hide.bs.dropdown', { relatedTarget: trigger });
    menu.classList.add('hidden');
    menu.classList.remove('sa-dropdown-open', 'show');
    if (trigger) trigger.setAttribute('aria-expanded', 'false');
  },

  closeDropdowns(except) {
    document.querySelectorAll('.sa-dropdown-open').forEach((menu) => {
      if (menu !== except) this.closeDropdown(menu);
    });
  },

  /**
   * Dropdown - Click to toggle a dropdown menu.
   * Supports data-sa-target / data-bs-target or falls back to nextElementSibling.
   */
  initDropdowns() {
    document.addEventListener('click', (e) => {
      const trigger = e.target.closest('[data-sa-toggle="dropdown"], [data-bs-toggle="dropdown"]');

      if (trigger) {
        e.preventDefault();
        const menu = this.dropdownMenu(trigger);
        this.closeDropdowns(menu);
        if (menu) {
          if (menu.classList.contains('sa-dropdown-open')) {
            this.closeDropdown(menu);
          } else {
            this.openDropdown(menu, trigger);
          }
        }
        return;
      }

      const openMenu = e.target.closest('.sa-dropdown-open');
      if (openMenu) {
        // Keep menus with form controls open; close when a link / dismiss item is clicked.
        if (e.target.closest('a, [data-sa-dismiss="dropdown"], [data-bs-dismiss="dropdown"]')) {
          this.closeDropdown(openMenu);
        }
        return;
      }

      this.closeDropdowns();
    });

    document.addEventListener('keydown', (e) => {
      if (e.key === 'Escape') this.closeDropdowns();
    });
  },

  /* ------------------------------------------------------------------ */
  /* Collapse                                                           */
  /* ------------------------------------------------------------------ */

  collapseShow(target, trigger) {
    this.collapseSiblings(target);
    target.classList.remove('hidden');
    target.classList.add('show');
    this.collapseTriggers(target, trigger).forEach((t) => {
      const icon = t.querySelector('.collapse-icon');
      if (icon) icon.classList.add('rotate-90');
      t.classList.remove('collapsed');
      t.setAttribute('aria-expanded', 'true');
    });
    this.fire(target, 'shown.bs.collapse');
  },

  collapseHide(target, trigger) {
    // Bootstrap markup (.collapse) is hidden by CSS once .show is gone; other
    // elements are hidden with Tailwind's .hidden.
    if (!target.classList.contains('collapse')) target.classList.add('hidden');
    target.classList.remove('show');
    this.collapseTriggers(target, trigger).forEach((t) => {
      const icon = t.querySelector('.collapse-icon');
      if (icon) icon.classList.remove('rotate-90');
      t.classList.add('collapsed');
      t.setAttribute('aria-expanded', 'false');
    });
    this.fire(target, 'hidden.bs.collapse');
  },

  isCollapsed(target) {
    if (target.classList.contains('hidden')) return true;
    return target.classList.contains('collapse') && !target.classList.contains('show');
  },

  collapseToggle(target, trigger) {
    if (this.isCollapsed(target)) {
      this.collapseShow(target, trigger);
    } else {
      this.collapseHide(target, trigger);
    }
  },

  /** Every trigger pointing at the target (Bootstrap keeps them all in sync). */
  collapseTriggers(target, trigger) {
    const triggers = new Set(trigger ? [trigger] : []);
    if (target.id) {
      const id = CSS.escape(target.id);
      document
        .querySelectorAll(`[data-bs-target="#${id}"], [data-sa-target="#${id}"], [href="#${id}"][data-bs-toggle="collapse"]`)
        .forEach((t) => triggers.add(t));
    }
    return Array.from(triggers);
  },

  /** Accordion: close the other open panels that share the target's data-bs-parent. */
  collapseSiblings(target) {
    const parentSelector = target.getAttribute('data-bs-parent') || target.getAttribute('data-sa-parent');
    if (!parentSelector) return;
    const parent = this.resolve(parentSelector);
    if (!parent) return;
    parent.querySelectorAll('.collapse.show, [data-bs-parent].show').forEach((other) => {
      if (other !== target && other.getAttribute('data-bs-parent') === parentSelector) {
        this.collapseHide(other, null);
      }
    });
  },

  /**
   * Collapse - Toggle visibility of a target element.
   * Inside #sidebar: accordion behavior (close sibling collapses when opening one).
   */
  initCollapses() {
    document.addEventListener('click', (e) => {
      const trigger = e.target.closest('[data-sa-toggle="collapse"], [data-bs-toggle="collapse"]');
      if (!trigger) return;
      e.preventDefault();
      const target = this.resolve(this.targetOf(trigger));
      if (!target) return;

      const isInSidebar = !!trigger.closest('#sidebar');

      if (isInSidebar) {
        const isCurrentlyHidden = target.classList.contains('hidden');

        // Accordion: close all other sidebar collapses at the same depth level
        const parentLi = trigger.closest('li');
        const parentUl = parentLi ? parentLi.parentElement : null;
        if (parentUl) {
          parentUl.querySelectorAll(':scope > li > [data-sa-toggle="collapse"]').forEach((btn) => {
            if (btn === trigger) return;
            const other = this.resolve(this.targetOf(btn));
            if (other && !other.classList.contains('hidden')) {
              this.collapseHide(other, btn);
            }
          });
        }

        if (isCurrentlyHidden) {
          this.collapseShow(target, trigger);
        } else {
          this.collapseHide(target, trigger);
        }
      } else {
        this.collapseToggle(target, trigger);
      }
    });
  },

  /* ------------------------------------------------------------------ */
  /* Sidebar                                                            */
  /* ------------------------------------------------------------------ */

  /**
   * Update sidebar active link and auto-expand its parent submenu.
   * Called on initial load and after every PJAX navigation.
   */
  updateSidebarActive() {
    const currentPath = window.location.pathname;

    document.querySelectorAll('#sidebar a.glass-menu-item').forEach((el) => {
      el.classList.remove('glass-menu-item-active');
    });

    document.querySelectorAll('#sidebar ul[id^="collapse-"]').forEach((ul) => {
      ul.classList.add('hidden');
      ul.classList.remove('show');
      const icon = document.querySelector(`[data-sa-target="#${ul.id}"] .collapse-icon`);
      if (icon) icon.classList.remove('rotate-90');
    });

    const links = [];
    document.querySelectorAll('#sidebar a.glass-menu-item').forEach((link) => {
      const href = link.getAttribute('href');
      if (!href) return;
      try {
        const url = new URL(href, window.location.origin);
        if (url.origin !== window.location.origin) return;
        links.push({ link, path: url.pathname.replace(/\/$/, '') });
      } catch (_) {}
    });

    // The panel's home link (e.g. /admin) sits above every other menu link, so it
    // only matches itself; otherwise it would light up on every page without its own item.
    const isRoot = (path) => links.length > 1 && links.every((o) => o.path === path || o.path.startsWith(path + '/'));
    const cur = currentPath.replace(/\/$/, '');

    let bestMatch = null;
    let bestLen = -1;
    links.forEach(({ link, path }) => {
      const matches = cur === path || (cur.startsWith(path + '/') && !isRoot(path));
      if (matches && path.length > bestLen) {
        bestLen = path.length;
        bestMatch = link;
      }
    });

    if (bestMatch) {
      bestMatch.classList.add('glass-menu-item-active');

      let el = bestMatch.parentElement;
      while (el && el.id !== 'menu') {
        if (el.tagName === 'UL' && el.id && el.id.startsWith('collapse-')) {
          el.classList.remove('hidden');
          el.classList.add('show');
          const icon = document.querySelector(`[data-sa-target="#${el.id}"] .collapse-icon`);
          if (icon) icon.classList.add('rotate-90');
        }
        el = el.parentElement;
      }
    }
  },

  /* ------------------------------------------------------------------ */
  /* Tabs                                                               */
  /* ------------------------------------------------------------------ */

  /**
   * Activate a tab link: deactivate its siblings, hide sibling panels, show its panel.
   * Works for glass tabs (data-sa-toggle="tab") and Bootstrap style tabs (.nav-tabs .nav-link).
   */
  activateTab(tab) {
    if (!tab) return;
    const panelSelector = tab.getAttribute('data-bs-target') || tab.getAttribute('href');
    const panel = this.resolve(panelSelector);
    const nav = tab.closest('.nav-tabs, .glass-tabs, .nav, nav, ul');
    const container = this.resolve(tab.getAttribute('data-sa-target')) || (panel ? panel.parentElement : null);

    if (nav) {
      nav.querySelectorAll('[data-sa-toggle="tab"], [data-bs-toggle="tab"], .nav-link').forEach((t) => {
        t.classList.remove('active', 'glass-tab-active');
        t.setAttribute('aria-selected', 'false');
      });
    }

    if (container) {
      container.querySelectorAll(':scope > .tab-pane, :scope > [data-sa-tab-panel]').forEach((p) => {
        p.classList.add('hidden');
        p.classList.remove('active', 'show');
      });
    }

    tab.classList.add('active', 'glass-tab-active');
    tab.setAttribute('aria-selected', 'true');

    if (panel) {
      panel.classList.remove('hidden');
      panel.classList.add('active', 'show');
    }

    this.fire(tab, 'shown.bs.tab', { relatedTarget: tab });
  },

  initTabs() {
    document.addEventListener('click', (e) => {
      const tab = e.target.closest('[data-sa-toggle="tab"], [data-bs-toggle="tab"]');
      if (!tab) return;
      e.preventDefault();
      this.activateTab(tab);
    });
  },

  /* ------------------------------------------------------------------ */
  /* Modal                                                              */
  /* ------------------------------------------------------------------ */

  /**
   * Both .glass-modal-backdrop and .glass-modal are shown/hidden together.
   * A trigger may target either the modal id or the backdrop id.
   * Legacy Bootstrap markup (.modal) is supported as well.
   */
  modalElement(target) {
    let el = this.resolve(target);
    if (!el) return null;
    if (el.classList.contains('glass-modal-backdrop') && el.id) {
      el = this.resolve('#' + el.id.replace(/-backdrop$/, '')) || el;
    }
    return el;
  },

  modalBackdrop(modal, create) {
    if (!modal.id) return null;
    let backdrop = this.resolve('#' + modal.id + '-backdrop');
    if (!backdrop && create) {
      backdrop = document.createElement('div');
      backdrop.id = modal.id + '-backdrop';
      backdrop.className = 'glass-modal-backdrop hidden';
      modal.parentNode.insertBefore(backdrop, modal);
    }
    return backdrop;
  },

  isModalOpen(modal) {
    if (modal.classList.contains('hidden')) return false;
    return modal.classList.contains('glass-modal') ? true : modal.classList.contains('show');
  },

  _modalOpen(target, relatedTarget) {
    const modal = this.modalElement(target);
    if (!modal) return;
    if (this.isModalOpen(modal)) return;

    const showEvent = this.fire(modal, 'show.bs.modal', { relatedTarget: relatedTarget || null });
    if (showEvent.defaultPrevented) return;

    const backdrop = this.modalBackdrop(modal, true);
    if (backdrop) backdrop.classList.remove('hidden');

    modal.classList.remove('hidden', 'fade');
    modal.classList.add('show');
    if (!modal.classList.contains('glass-modal')) {
      modal.classList.add('sa-modal-legacy');
    }
    document.body.classList.add('overflow-hidden');

    this.fire(modal, 'shown.bs.modal', { relatedTarget: relatedTarget || null });
  },

  _modalClose(el) {
    let modal = null;
    if (el instanceof Element) {
      modal = el.classList.contains('glass-modal') || el.classList.contains('modal') ? el : el.closest('.glass-modal, .modal, .glass-modal-backdrop');
    } else {
      modal = this.modalElement(el);
    }
    if (!modal) return;

    const target = modal.classList.contains('glass-modal-backdrop') ? this.modalElement(modal) : modal;
    if (!target) return;

    const hideEvent = this.fire(target, 'hide.bs.modal');
    if (hideEvent.defaultPrevented) return;

    target.classList.add('hidden');
    target.classList.remove('show');
    const backdrop = this.modalBackdrop(target, false);
    if (backdrop) backdrop.classList.add('hidden');

    if (!document.querySelector('.glass-modal:not(.hidden), .modal.show')) {
      document.body.classList.remove('overflow-hidden');
    }

    this.fire(target, 'hidden.bs.modal');
  },

  initModals() {
    document.addEventListener('click', (e) => {
      const trigger = e.target.closest('[data-sa-toggle="modal"], [data-bs-toggle="modal"]');
      if (trigger) {
        e.preventDefault();
        const targetId = this.targetOf(trigger);
        if (targetId) this._modalOpen(targetId, trigger);
        return;
      }

      const closeBtn = e.target.closest('[data-sa-dismiss="modal"], [data-bs-dismiss="modal"], .btn-close');
      if (closeBtn) {
        e.preventDefault();
        const explicit = closeBtn.getAttribute('data-sa-target') || closeBtn.getAttribute('data-bs-target');
        this._modalClose(explicit ? this.modalElement(explicit) || closeBtn : closeBtn);
        return;
      }

      if (
        e.target.classList.contains('glass-modal') ||
        e.target.classList.contains('glass-modal-backdrop') ||
        e.target.classList.contains('sa-modal-legacy')
      ) {
        this._modalClose(e.target);
      }
    });

    document.addEventListener('keydown', (e) => {
      if (e.key === 'Escape') {
        document.querySelectorAll('.glass-modal:not(.hidden), .modal.show').forEach((m) => {
          this._modalClose(m);
        });
      }
    });
  },

  /* ------------------------------------------------------------------ */
  /* Tooltips                                                           */
  /* ------------------------------------------------------------------ */

  initTooltips() {
    document.querySelectorAll('[data-sa-tooltip], [data-bs-toggle="tooltip"]').forEach((el) => {
      if (SaTooltip.getInstance(el)) return;
      new SaTooltip(el);
    });
  },
};

/* -------------------------------------------------------------------- */
/* Floating elements (tooltip / popover)                                */
/* -------------------------------------------------------------------- */

function positionFloating(tip, reference, placement) {
  const rect = reference.getBoundingClientRect();
  const scrollX = window.pageXOffset;
  const scrollY = window.pageYOffset;
  const gap = 8;
  let top;
  let left;

  tip.style.position = 'absolute';
  tip.style.visibility = 'hidden';
  tip.style.display = 'block';

  const w = tip.offsetWidth;
  const h = tip.offsetHeight;
  let place = placement || 'top';

  if (place === 'top' && rect.top - h - gap < 0) place = 'bottom';
  if (place === 'bottom' && rect.bottom + h + gap > window.innerHeight && rect.top - h - gap >= 0) place = 'top';

  switch (place) {
    case 'bottom':
      top = rect.bottom + scrollY + gap;
      left = rect.left + scrollX + rect.width / 2 - w / 2;
      break;
    case 'left':
      top = rect.top + scrollY + rect.height / 2 - h / 2;
      left = rect.left + scrollX - w - gap;
      break;
    case 'right':
      top = rect.top + scrollY + rect.height / 2 - h / 2;
      left = rect.right + scrollX + gap;
      break;
    default:
      top = rect.top + scrollY - h - gap;
      left = rect.left + scrollX + rect.width / 2 - w / 2;
  }

  const maxLeft = scrollX + document.documentElement.clientWidth - w - 8;
  left = Math.max(scrollX + 8, Math.min(left, maxLeft));
  top = Math.max(scrollY + 4, top);

  tip.style.top = top + 'px';
  tip.style.left = left + 'px';
  tip.style.visibility = '';
  tip.setAttribute('data-placement', place);
}

class SaTooltip {
  constructor(element, config) {
    this._element = element;
    this._config = Object.assign({ placement: 'top', trigger: 'hover focus' }, config || {});
    this.tip = null;
    SaTooltip.instances.set(element, this);

    if (this._config.trigger !== 'manual') {
      element.addEventListener('mouseenter', () => this.show());
      element.addEventListener('mouseleave', () => this.hide());
      element.addEventListener('focus', () => this.show());
      element.addEventListener('blur', () => this.hide());
    }
  }

  static getInstance(element) {
    return SaTooltip.instances.get(element) || null;
  }

  static getOrCreateInstance(element, config) {
    return SaTooltip.getInstance(element) || new SaTooltip(element, config);
  }

  _title() {
    const el = this._element;
    if (typeof this._config.title === 'function') return this._config.title.call(el);
    return (
      this._config.title ||
      el.getAttribute('data-sa-tooltip') ||
      el.getAttribute('data-bs-title') ||
      el.getAttribute('data-bs-original-title') ||
      el.getAttribute('title') ||
      ''
    );
  }

  show() {
    const text = this._title();
    if (!text) return;
    if (this._element.hasAttribute('title')) {
      this._element.setAttribute('data-bs-original-title', this._element.getAttribute('title'));
      this._element.removeAttribute('title');
    }
    if (!this.tip) {
      this.tip = document.createElement('div');
      this.tip.className = 'sa-tooltip';
      this.tip.setAttribute('role', 'tooltip');
    }
    this.tip.textContent = text;
    document.body.appendChild(this.tip);
    positionFloating(this.tip, this._element, this._config.placement);
    this.tip.classList.add('show');
  }

  hide() {
    if (this.tip && this.tip.parentNode) {
      this.tip.classList.remove('show');
      this.tip.parentNode.removeChild(this.tip);
    }
  }

  toggle() {
    if (this.tip && this.tip.parentNode) {
      this.hide();
    } else {
      this.show();
    }
  }

  dispose() {
    this.hide();
    SaTooltip.instances.delete(this._element);
  }
}
SaTooltip.instances = new WeakMap();

class SaPopover {
  constructor(element, config) {
    this._element = element;
    this._config = Object.assign({ placement: 'top', trigger: 'click', html: false, container: 'body' }, config || {});
    this._shown = false;
    // The tip element persists across show/hide so listeners attached to it survive.
    this.tip = document.createElement('div');
    this.tip.className = 'sa-popover popover';
    this.tip.setAttribute('role', 'tooltip');
    SaPopover.instances.set(element, this);

    if (this._config.trigger === 'click') {
      element.addEventListener('click', (e) => {
        e.preventDefault();
        this.toggle();
      });
    } else if (this._config.trigger === 'hover') {
      element.addEventListener('mouseenter', () => this.show());
      element.addEventListener('mouseleave', () => this.hide());
    }
  }

  static getInstance(element) {
    return SaPopover.instances.get(element) || null;
  }

  static getOrCreateInstance(element, config) {
    return SaPopover.getInstance(element) || new SaPopover(element, config);
  }

  _content() {
    const el = this._element;
    let content = this._config.content;
    if (typeof content === 'function') content = content.call(el);
    if (content === undefined || content === null) {
      content = el.getAttribute('data-bs-content') || el.getAttribute('data-sa-content') || '';
    }
    return content;
  }

  _title() {
    const el = this._element;
    let title = this._config.title;
    if (typeof title === 'function') title = title.call(el);
    return title || el.getAttribute('data-bs-title') || el.getAttribute('data-sa-title') || '';
  }

  _render() {
    this.tip.innerHTML = '';
    const title = this._title();
    if (title) {
      const header = document.createElement('div');
      header.className = 'sa-popover-header popover-header';
      header.textContent = title;
      this.tip.appendChild(header);
    }
    const body = document.createElement('div');
    body.className = 'sa-popover-body popover-body';
    const content = this._content();
    if (content instanceof Node) {
      body.appendChild(content);
    } else if (this._config.html) {
      body.innerHTML = content;
    } else {
      body.textContent = content;
    }
    this.tip.appendChild(body);
  }

  show() {
    if (this._shown) return;
    const showEvent = SuperAdminUI.fire(this._element, 'show.bs.popover');
    if (showEvent.defaultPrevented) return;

    this._render();
    const container =
      this._config.container instanceof Element ? this._config.container : SuperAdminUI.resolve(this._config.container) || document.body;
    container.appendChild(this.tip);
    positionFloating(this.tip, this._element, this._config.placement);
    this.tip.classList.add('show');
    this._shown = true;
    SuperAdminUI.fire(this._element, 'shown.bs.popover');
  }

  hide() {
    if (!this._shown) return;
    const hideEvent = SuperAdminUI.fire(this._element, 'hide.bs.popover');
    if (hideEvent.defaultPrevented) return;
    this.tip.classList.remove('show');
    if (this.tip.parentNode) this.tip.parentNode.removeChild(this.tip);
    this._shown = false;
    SuperAdminUI.fire(this._element, 'hidden.bs.popover');
  }

  toggle() {
    if (this._shown) {
      this.hide();
    } else {
      this.show();
    }
  }

  update() {
    if (this._shown) positionFloating(this.tip, this._element, this._config.placement);
  }

  dispose() {
    this.hide();
    SaPopover.instances.delete(this._element);
  }
}
SaPopover.instances = new WeakMap();

/* -------------------------------------------------------------------- */
/* Bootstrap compatibility layer                                        */
/* -------------------------------------------------------------------- */

class SaModal {
  constructor(element, config) {
    this._element = SuperAdminUI.resolve(element);
    this._config = config || {};
    if (this._element) SaModal.instances.set(this._element, this);
  }

  static getInstance(element) {
    const el = SuperAdminUI.resolve(element);
    return el ? SaModal.instances.get(el) || null : null;
  }

  static getOrCreateInstance(element, config) {
    return SaModal.getInstance(element) || new SaModal(element, config);
  }

  show(relatedTarget) {
    if (this._element) SuperAdminUI._modalOpen(this._element, relatedTarget);
  }

  hide() {
    if (this._element) SuperAdminUI._modalClose(this._element);
  }

  toggle(relatedTarget) {
    if (!this._element) return;
    if (SuperAdminUI.isModalOpen(this._element)) {
      this.hide();
    } else {
      this.show(relatedTarget);
    }
  }

  handleUpdate() {}

  dispose() {
    if (this._element) SaModal.instances.delete(this._element);
  }
}
SaModal.instances = new WeakMap();

class SaTab {
  constructor(element) {
    this._element = SuperAdminUI.resolve(element);
    if (this._element) SaTab.instances.set(this._element, this);
  }

  static getInstance(element) {
    const el = SuperAdminUI.resolve(element);
    return el ? SaTab.instances.get(el) || null : null;
  }

  static getOrCreateInstance(element) {
    return SaTab.getInstance(element) || new SaTab(element);
  }

  show() {
    if (this._element) SuperAdminUI.activateTab(this._element);
  }

  dispose() {
    if (this._element) SaTab.instances.delete(this._element);
  }
}
SaTab.instances = new WeakMap();

class SaCollapse {
  constructor(element, config) {
    this._element = SuperAdminUI.resolve(element);
    this._config = Object.assign({ toggle: true }, config || {});
    if (this._element) {
      SaCollapse.instances.set(this._element, this);
      if (this._config.toggle) this.toggle();
    }
  }

  static getInstance(element) {
    const el = SuperAdminUI.resolve(element);
    return el ? SaCollapse.instances.get(el) || null : null;
  }

  static getOrCreateInstance(element, config) {
    return SaCollapse.getInstance(element) || new SaCollapse(element, Object.assign({ toggle: false }, config || {}));
  }

  _trigger() {
    if (!this._element || !this._element.id) return null;
    return document.querySelector(`[data-sa-target="#${this._element.id}"], [data-bs-target="#${this._element.id}"]`);
  }

  show() {
    if (this._element) SuperAdminUI.collapseShow(this._element, this._trigger());
  }

  hide() {
    if (this._element) SuperAdminUI.collapseHide(this._element, this._trigger());
  }

  toggle() {
    if (this._element) SuperAdminUI.collapseToggle(this._element, this._trigger());
  }

  dispose() {
    if (this._element) SaCollapse.instances.delete(this._element);
  }
}
SaCollapse.instances = new WeakMap();

class SaDropdown {
  constructor(element) {
    this._element = SuperAdminUI.resolve(element);
    if (this._element) SaDropdown.instances.set(this._element, this);
  }

  static getInstance(element) {
    const el = SuperAdminUI.resolve(element);
    return el ? SaDropdown.instances.get(el) || null : null;
  }

  static getOrCreateInstance(element) {
    return SaDropdown.getInstance(element) || new SaDropdown(element);
  }

  _menu() {
    return this._element ? SuperAdminUI.dropdownMenu(this._element) : null;
  }

  show() {
    const menu = this._menu();
    if (menu) SuperAdminUI.openDropdown(menu, this._element);
  }

  hide() {
    const menu = this._menu();
    if (menu) SuperAdminUI.closeDropdown(menu);
  }

  toggle() {
    const menu = this._menu();
    if (!menu) return;
    if (menu.classList.contains('sa-dropdown-open')) {
      this.hide();
    } else {
      this.show();
    }
  }

  dispose() {
    if (this._element) SaDropdown.instances.delete(this._element);
  }
}
SaDropdown.instances = new WeakMap();

if (typeof window.bootstrap === 'undefined') {
  window.bootstrap = {
    Modal: SaModal,
    Popover: SaPopover,
    Tooltip: SaTooltip,
    Tab: SaTab,
    Collapse: SaCollapse,
    Dropdown: SaDropdown,
  };
}

/* -------------------------------------------------------------------- */
/* Boot                                                                 */
/* -------------------------------------------------------------------- */

/** The list page: row checkboxes, the selection bar, and clean filter URLs. */
function initGrids() {
  document.querySelectorAll('[data-grid]').forEach((grid) => {
    const boxes = Array.from(grid.querySelectorAll('[data-grid-select]'));
    const all = grid.querySelector('[data-grid-select-all]');
    const bar = grid.querySelector('[data-grid-selection]');
    const chosen = () => boxes.filter((box) => box.checked);
    const refresh = () => {
      const count = chosen().length;
      boxes.forEach((box) => box.closest('tr').classList.toggle('selected', box.checked));
      if (all) {
        all.checked = count > 0 && count === boxes.length;
        all.indeterminate = count > 0 && count < boxes.length;
      }
      if (bar) {
        bar.classList.toggle('hidden', count === 0);
        bar.querySelector('[data-grid-count]').textContent = count;
      }
    };

    boxes.forEach((box) => box.addEventListener('change', refresh));
    if (all) {
      all.addEventListener('change', () => {
        boxes.forEach((box) => (box.checked = all.checked));
        refresh();
      });
    }

    grid.querySelectorAll('[data-grid-export]').forEach((exportLink) => {
      const base = exportLink.getAttribute('href');
      exportLink.addEventListener('click', () => {
        const ids = chosen().map((box) => `ids[]=${encodeURIComponent(box.value)}`);
        exportLink.href = [base, ...ids].join('&');
      });
    });

    // Leave empty inputs out of the URL.
    const form = grid.querySelector('[data-grid-form]');
    if (form) {
      form.addEventListener('formdata', (e) => {
        const entries = Array.from(e.formData.entries());
        new Set(entries.map(([name]) => name)).forEach((name) => e.formData.delete(name));
        entries.filter(([, value]) => value !== '').forEach(([name, value]) => e.formData.append(name, value));
      });
    }

    // The browser restores checked boxes when the admin comes back to the page.
    refresh();
    window.addEventListener('pageshow', refresh);
  });
}

document.addEventListener('DOMContentLoaded', () => {
  SuperAdminUI.init();
  initGrids();
  SuperAdminUI.updateSidebarActive();

  const totop = document.getElementById('totop');
  if (totop) {
    window.addEventListener('scroll', () => {
      totop.classList.toggle('visible', window.scrollY > 300);
    });
    totop.addEventListener('click', () => window.scrollTo({ top: 0, behavior: 'smooth' }));
  }
});

document.addEventListener('pjax:complete', () => {
  SuperAdminUI.init();
  SuperAdminUI.updateSidebarActive();
});

document.addEventListener('menu:refreshed', () => {
  SuperAdminUI.updateSidebarActive();
});

window.SuperAdminUI = SuperAdminUI;
window.SuperAdminUI.Popover = SaPopover;
window.SuperAdminUI.Tooltip = SaTooltip;
window.SuperAdminUI.Modal = SaModal;

/* -------------------------------------------------------------------- */
/* Grid cells                                                           */
/* -------------------------------------------------------------------- */

/** The buttons of cells: copy, show a secret, expand, modal and pictures. */
(() => {
  // A modal inside a card would be placed by the card, so it moves to the body.
  document.addEventListener(
    'click',
    (e) => {
      const trigger = e.target.closest('[data-cell-modal]');
      if (!trigger) return;
      const modal = document.querySelector(trigger.getAttribute('data-sa-target'));
      if (modal && modal.parentNode !== document.body) document.body.append(modal);
    },
    true,
  );

  let viewer = null;
  const showPicture = (images, index) => {
    if (!viewer) {
      viewer = document.createElement('div');
      viewer.id = 'cell-carousel';
      viewer.className = 'glass-modal hidden';
      viewer.setAttribute('role', 'dialog');
      viewer.setAttribute('aria-modal', 'true');
      viewer.setAttribute('aria-label', 'Pictures');
      viewer.innerHTML = `
        <div class="glass-modal-dialog glass-modal-lg">
          <div class="glass-modal-content carousel-viewer">
            <div class="flex items-center justify-between border-b border-gray-200/60 px-5 py-3">
              <span class="text-sm text-gray-600" data-carousel-count></span>
              <button type="button" class="text-gray-400 hover:text-gray-600" data-sa-dismiss="modal" aria-label="Close"><i class="icon-times"></i></button>
            </div>
            <div class="flex items-center gap-2 p-4">
              <button type="button" class="glass-btn glass-btn-secondary glass-btn-sm" data-carousel-step="-1" aria-label="Previous picture"><i class="icon-chevron-left"></i></button>
              <div class="flex-1"><img alt="" data-carousel-image></div>
              <button type="button" class="glass-btn glass-btn-secondary glass-btn-sm" data-carousel-step="1" aria-label="Next picture"><i class="icon-chevron-right"></i></button>
            </div>
          </div>
        </div>`;
      document.body.append(viewer);
    }
    const show = (i) => {
      const at = (i + images.length) % images.length;
      viewer.dataset.at = at;
      viewer.querySelector('[data-carousel-image]').src = images[at];
      viewer.querySelector('[data-carousel-count]').textContent = `${at + 1} of ${images.length}`;
      viewer.querySelectorAll('[data-carousel-step]').forEach((b) => (b.hidden = images.length < 2));
    };
    viewer.step = (by) => show(Number(viewer.dataset.at) + by);
    show(index);
    SuperAdminUI._modalOpen(viewer);
  };

  document.addEventListener('click', (e) => {
    const copy = e.target.closest('[data-cell-copy]');
    if (copy) {
      navigator.clipboard?.writeText(copy.dataset.cellCopy).then(() => {
        copy.querySelector('i').className = 'icon-check text-emerald-600';
        setTimeout(() => (copy.querySelector('i').className = 'icon-copy'), 1500);
      });
      return;
    }
    const secret = e.target.closest('[data-cell-secret]');
    if (secret) {
      secret.nextElementSibling.hidden = false;
      secret.remove();
      return;
    }
    const expand = e.target.closest('[data-cell-expand]');
    if (expand) {
      const content = document.getElementById(expand.getAttribute('aria-controls'));
      const open = expand.getAttribute('aria-expanded') !== 'true';
      expand.setAttribute('aria-expanded', open ? 'true' : 'false');
      expand.querySelector('[data-cell-expand-icon]').className = open ? 'icon-caret-down' : 'icon-caret-right';
      if (content) content.hidden = !open;
      return;
    }
    const picture = e.target.closest('[data-carousel-open]');
    if (picture) {
      const root = picture.closest('[data-carousel]');
      const images = [...root.querySelector('[data-carousel-images]').content.querySelectorAll('img')].map((img) => img.src);
      showPicture(images, Number(picture.dataset.carouselOpen));
      return;
    }
    const step = e.target.closest('[data-carousel-step]');
    if (step && viewer) viewer.step(Number(step.dataset.carouselStep));
  });

  document.addEventListener('keydown', (e) => {
    if (!viewer || viewer.classList.contains('hidden')) return;
    if (e.key === 'ArrowLeft') viewer.step(-1);
    if (e.key === 'ArrowRight') viewer.step(1);
  });
})();

// Inline edits of list cells. Each edit saves one field through the row's
// update route, which checks it with the form's rules, and the answer is the
// cell as it now shows.
(function () {
  const token = () => document.querySelector('meta[name="csrf-token"]')?.content || '';

  const fail = (box, message) => {
    const error = box.querySelector('[data-inline-error]');
    if (error) {
      error.textContent = message;
      error.hidden = false;
    }
  };

  const send = (box, pairs, undo, name) => {
    const body = new URLSearchParams();
    body.append('_inline', name || box.dataset.inline);
    body.append('_cell', box.dataset.inlineCell);
    pairs.forEach(([name, value]) => body.append(name, value));
    box.setAttribute('aria-busy', 'true');
    box.querySelectorAll('[data-inline-error]').forEach((error) => (error.hidden = true));
    fetch(box.dataset.inlineUrl, {
      method: 'PUT',
      credentials: 'same-origin',
      headers: { 'X-CSRF-TOKEN': token(), Accept: 'application/json', 'X-Requested-With': 'XMLHttpRequest' },
      body,
    })
      .then((response) => response.json().then((answer) => ({ ok: response.ok, answer })))
      .then(({ ok, answer }) => {
        if (ok && answer.reload) {
          window.location.reload();
          return;
        }
        if (ok && answer.cell) {
          const cell = box.closest('td');
          cell.innerHTML = answer.cell;
          cell.querySelector('[data-inline-open], [data-inline-switch], [data-inline-select]')?.focus();
          return;
        }
        box.removeAttribute('aria-busy');
        if (undo) undo();
        fail(box, answer.message || 'The change wasn\u2019t saved.');
      })
      .catch(() => {
        box.removeAttribute('aria-busy');
        if (undo) undo();
        fail(box, 'The change wasn\u2019t saved. Check the connection and try again.');
      });
  };

  const close = (box) => {
    box.querySelector('[data-inline-form]').hidden = true;
    box.querySelector('[data-inline-shown]').hidden = false;
    box.querySelector('[data-inline-open]').focus();
  };

  document.addEventListener('click', (e) => {
    const open = e.target.closest('[data-inline-open]');
    if (open) {
      const box = open.closest('[data-inline]');
      const form = box.querySelector('[data-inline-form]');
      form.reset();
      box.querySelectorAll('[data-inline-error]').forEach((error) => (error.hidden = true));
      box.querySelector('[data-inline-shown]').hidden = true;
      form.hidden = false;
      form.querySelector('input:not([type=hidden]), textarea, select')?.focus();
      return;
    }
    const cancel = e.target.closest('[data-inline-cancel]');
    if (cancel) {
      close(cancel.closest('[data-inline]'));
      return;
    }
    const move = e.target.closest('[data-inline-move]');
    if (move) send(move.closest('[data-inline]'), [['_move', move.dataset.inlineMove]]);
  });

  document.addEventListener('keydown', (e) => {
    if (e.key !== 'Escape') return;
    const form = e.target.closest?.('[data-inline-form]');
    if (form) {
      e.preventDefault();
      close(form.closest('[data-inline]'));
    }
  });

  document.addEventListener('submit', (e) => {
    const form = e.target.closest('[data-inline-form]');
    if (!form) return;
    e.preventDefault();
    const box = form.closest('[data-inline]');
    const pairs = [...new FormData(form).entries()];
    // A list of checkboxes with none checked still sends its name.
    if (form.dataset.inlineList !== undefined && !pairs.some(([name]) => name === box.dataset.inline + '[]')) {
      pairs.push([box.dataset.inline, '']);
    }
    send(box, pairs);
  });

  document.addEventListener('change', (e) => {
    const toggle = e.target.closest('[data-inline-switch]');
    if (toggle) {
      const box = toggle.closest('[data-inline]');
      send(box, [[toggle.name, toggle.checked ? toggle.value : toggle.dataset.off]], () => (toggle.checked = !toggle.checked), toggle.name);
      return;
    }
    const select = e.target.closest('[data-inline-select]');
    if (select) {
      const box = select.closest('[data-inline]');
      const before = select.dataset.value;
      send(box, [[select.name, select.value]], () => (select.value = before));
    }
  });
})();

// The list's double click, keys, and fixed columns.
(function () {
  document.addEventListener('dblclick', (e) => {
    const row = e.target.closest('tr[data-grid-open]');
    if (!row || e.target.closest('a, button, input, select, textarea, label, [data-inline]')) return;
    window.location.assign(row.dataset.gridOpen);
  });

  document.addEventListener('keydown', (e) => {
    const grid = document.querySelector('[data-grid-hotkeys]');
    if (!grid || e.ctrlKey || e.metaKey || e.altKey || e.shiftKey) return;
    if (e.target.closest('input, textarea, select, [contenteditable]') || document.querySelector('.glass-modal:not(.hidden)')) return;
    const press = (selector) => {
      const target = grid.querySelector(selector) || document.querySelector(selector);
      if (!target) return false;
      e.preventDefault();
      target.click();
      return true;
    };
    switch (e.key) {
      case 's': {
        const search = grid.querySelector('[data-grid-search]');
        if (search) {
          e.preventDefault();
          search.focus();
        }
        break;
      }
      case 'f':
        press('[data-sa-target="#grid-filter"]');
        break;
      case 'c':
        press('[data-grid-create]');
        break;
      case 'r':
        e.preventDefault();
        window.location.reload();
        break;
      case 'ArrowLeft':
      case 'ArrowRight': {
        const current = grid.querySelector('.glass-pagination [aria-current="page"]');
        const next = e.key === 'ArrowLeft' ? current?.previousElementSibling : current?.nextElementSibling;
        if (next?.href) {
          e.preventDefault();
          next.click();
        }
        break;
      }
    }
  });

  // A filter menu in a heading would be cut off by the scrolling table, so it
  // opens fixed below its button.
  document.addEventListener(
    'click',
    (e) => {
      const button = e.target.closest('[data-column-filter]');
      if (!button) return;
      const menu = button.nextElementSibling;
      const box = button.getBoundingClientRect();
      menu.style.position = 'fixed';
      menu.style.top = `${box.bottom + 4}px`;
      menu.style.left = `${Math.max(8, Math.min(box.left, window.innerWidth - 272))}px`;
    },
    true,
  );
  window.addEventListener('scroll', () => document.querySelectorAll('[data-column-filter][aria-expanded="true"]').forEach((b) => b.click()), { passive: true });

  // Fixed columns stick at the sum of the widths before them.
  const fix = () => {
    document.querySelectorAll('[data-grid-fix]').forEach((box) => {
      const [head, tail] = box.dataset.gridFix.split(' ').map(Number);
      const table = box.querySelector('table');
      const selectable = !!table.querySelector('thead [data-grid-select-all]');
      const dragging = !!table.querySelector('thead [data-grid-drag-head]');
      table.querySelectorAll('tr').forEach((row) => {
        const cells = [...row.children];
        if (cells.length === 1) return;
        const left = cells.slice(0, head + (selectable ? 1 : 0) + (dragging ? 1 : 0));
        const right = tail > 0 ? cells.slice(-tail) : [];
        let offset = 0;
        left.forEach((cell) => {
          cell.classList.add('grid-fixed-cell');
          cell.style.left = offset + 'px';
          offset += cell.getBoundingClientRect().width;
        });
        offset = 0;
        right.reverse().forEach((cell) => {
          cell.classList.add('grid-fixed-cell');
          cell.style.right = offset + 'px';
          offset += cell.getBoundingClientRect().width;
        });
      });
    });
  };
  document.addEventListener('DOMContentLoaded', fix);
  document.addEventListener('pjax:complete', fix);
  window.addEventListener('resize', fix);
})();

// A Sortable list: the admin drags a row by its handle, or moves it with the
// arrow keys, and the Save order button appears. The form sends the IDs in the
// order the rows now have.
(() => {
  const start = () => {
    document.querySelectorAll('[data-grid-order]').forEach((form) => {
      const body = form.closest('[data-grid]').querySelector('tbody');
      let dragged = null;
      // The rows of a row's expanded cells move with it.
      const group = (row) => {
        const rows = [row];
        for (let next = row.nextElementSibling; next && !next.hasAttribute('data-grid-row'); next = next.nextElementSibling) rows.push(next);
        return rows;
      };
      const after = (row) => group(row).at(-1).nextElementSibling;
      const place = (row, before) => {
        group(row).forEach((part) => body.insertBefore(part, before));
        form.hidden = false;
      };

      body.querySelectorAll('[data-grid-drag]').forEach((handle) => {
        const row = handle.closest('tr');
        handle.addEventListener('pointerdown', () => (row.draggable = true));
        handle.addEventListener('pointerup', () => (row.draggable = false));
        row.addEventListener('dragstart', (e) => {
          dragged = row;
          row.classList.add('grid-dragging');
          e.dataTransfer.effectAllowed = 'move';
          e.dataTransfer.setData('text/plain', '');
        });
        row.addEventListener('dragend', () => {
          row.draggable = false;
          row.classList.remove('grid-dragging');
          dragged = null;
        });
        handle.addEventListener('keydown', (e) => {
          if (e.key !== 'ArrowUp' && e.key !== 'ArrowDown') return;
          e.preventDefault();
          const rows = [...body.querySelectorAll('[data-grid-row]')];
          const i = rows.indexOf(row);
          if (e.key === 'ArrowUp' && i > 0) place(row, rows[i - 1]);
          if (e.key === 'ArrowDown' && i < rows.length - 1) place(row, after(rows[i + 1]));
          handle.focus();
        });
      });

      body.addEventListener('dragover', (e) => {
        if (!dragged) return;
        e.preventDefault();
        const target = e.target.closest('[data-grid-row]');
        if (!target || target === dragged) return;
        const box = target.getBoundingClientRect();
        place(dragged, e.clientY > box.top + box.height / 2 ? after(target) : target);
      });
      body.addEventListener('drop', (e) => dragged && e.preventDefault());
    });
  };
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', start);
  else start();
})();

// The list's actions. An action's form holds the IDs of its rows, which the
// row's button or the selected checkboxes give it.
(function () {
  const fill = (form, ids) => {
    const box = form.querySelector('[data-grid-action-ids]');
    box.replaceChildren(
      ...ids.map((id) => {
        const input = document.createElement('input');
        input.type = 'hidden';
        input.name = 'ids[]';
        input.value = id;
        return input;
      }),
    );
  };
  const openModal = (form) => {
    const modal = form.closest('.glass-modal');
    if (modal.parentElement !== document.body) document.body.append(modal);
    SuperAdminUI._modalOpen(modal);
    modal.querySelector('input:not([type=hidden]), select, textarea')?.focus();
  };
  const selected = () => [...document.querySelectorAll('[data-grid-select]:checked')].map((box) => box.value);

  document.addEventListener('click', (e) => {
    const open = e.target.closest('[data-grid-action-open]');
    if (open) {
      e.preventDefault();
      const form = document.getElementById(open.getAttribute('form'));
      fill(form, open.name === 'ids[]' ? [open.value] : []);
      openModal(form);
      return;
    }
    const run = e.target.closest('[data-grid-action-run]');
    if (run) {
      const form = document.getElementById('action-' + run.dataset.gridActionRun);
      const ids = selected();
      if (!form || ids.length === 0) return;
      fill(form, ids);
      if (form.closest('.glass-modal')) openModal(form);
      else form.requestSubmit();
      return;
    }
    const edit = e.target.closest('[data-grid-batch-edit]');
    if (edit) {
      const [first, ...rest] = selected();
      if (first === undefined) return;
      const link = edit.dataset.gridBatchEdit.replace(/\/0\/edit$/, '/' + encodeURIComponent(first) + '/edit');
      const query = new URLSearchParams(rest.map((id) => ['ids[]', id]));
      window.location.assign(rest.length ? link + '?' + query : link);
    }
  });

  document.addEventListener('submit', (e) => {
    const form = e.target.closest('[data-grid-action-form]');
    if (form?.dataset.gridConfirm && !window.confirm(form.dataset.gridConfirm)) e.preventDefault();
  });

  const reopen = () => document.querySelectorAll('[data-grid-action-reopen]').forEach((modal) => openModal(modal.querySelector('form')));
  document.addEventListener('DOMContentLoaded', reopen);
  document.addEventListener('pjax:complete', reopen);
})();

// Widgets: the buttons of a Carousel, and the question of a form with Confirm.
(function () {
  document.addEventListener('click', (e) => {
    const move = e.target.closest('[data-carousel-move]');
    if (!move) return;
    const carousel = move.closest('[data-widget-carousel]');
    const slides = [...carousel.querySelectorAll('[data-carousel-slide]')];
    const at = slides.findIndex((slide) => !slide.hidden);
    const next = (at + Number(move.dataset.carouselMove) + slides.length) % slides.length;
    slides.forEach((slide, i) => (slide.hidden = i !== next));
    const count = carousel.querySelector('[data-carousel-at]');
    if (count) count.textContent = next + 1 + ' / ' + slides.length;
  });

  document.addEventListener('submit', (e) => {
    const form = e.target.closest('form[data-confirm]');
    if (form && !window.confirm(form.dataset.confirm)) e.preventDefault();
  });
})();

// The message of an action: a note hides after a while, and a dialog opens.
(function () {
  const start = () => {
    document.querySelectorAll('[data-toast]').forEach((toast) => {
      let timer = setTimeout(() => (toast.hidden = true), 6000);
      // A note stays while the pointer or the keyboard is on it.
      toast.addEventListener('mouseenter', () => clearTimeout(timer));
      toast.addEventListener('focusin', () => clearTimeout(timer));
      toast.addEventListener('mouseleave', () => (timer = setTimeout(() => (toast.hidden = true), 3000)));
      toast.querySelector('[data-toast-close]')?.addEventListener('click', () => (toast.hidden = true));
    });
    document.querySelectorAll('[data-toast-alert]').forEach((dialog) => {
      // Without scripts the dialog shows as it is; with them it opens as a modal.
      dialog.classList.add('hidden');
      SuperAdminUI._modalOpen(dialog);
      dialog.querySelector('[data-sa-dismiss]')?.focus();
    });
  };
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', start);
  else start();
})();

// The user manual under the page. It stays closed on a page where the admin
// closed it, leaves out the steps whose part isn't on the page, and can put
// the number of each step on its part of the page.
(function () {
  const start = () => {
    const box = document.querySelector('[data-manual-box]');
    if (!box) return;
    const key = 'super-admin-manual-closed:' + box.dataset.manualPage;
    try {
      if (localStorage.getItem(key)) box.open = false;
    } catch (e) {}
    box.addEventListener('toggle', () => {
      try {
        if (box.open) localStorage.removeItem(key);
        else localStorage.setItem(key, '1');
      } catch (e) {}
    });
    document.querySelectorAll('[data-manual-open]').forEach((link) => link.addEventListener('click', () => (box.open = true)));

    const steps = [];
    box.querySelectorAll('[data-manual-step]').forEach((li) => {
      let target = null;
      try {
        target = document.querySelector(li.dataset.manualStep);
      } catch (e) {}
      if (!target || box.contains(target)) {
        li.hidden = true;
        return;
      }
      steps.push({ li, target });
    });
    const items = [...box.querySelectorAll('.manual-steps > li')].filter((li) => !li.hidden);
    const shown = (el) => el.getClientRects().length > 0;

    steps.forEach(({ li, target }) => {
      li.addEventListener('click', () => {
        if (!shown(target)) return;
        target.scrollIntoView({ behavior: 'smooth', block: 'center' });
        target.classList.remove('manual-flash');
        void target.offsetWidth;
        target.classList.add('manual-flash');
      });
    });

    const button = box.querySelector('[data-manual-mark]');
    if (!button || steps.length === 0) return;
    button.hidden = false;
    let badges = [];
    const place = () => {
      badges.forEach(({ badge, target }) => {
        const rect = target.getBoundingClientRect();
        badge.hidden = !shown(target);
        badge.style.top = Math.max(rect.top - 10, 0) + 'px';
        badge.style.left = Math.max(rect.left - 10, 0) + 'px';
      });
    };
    let frame = 0;
    const later = () => {
      cancelAnimationFrame(frame);
      frame = requestAnimationFrame(place);
    };
    button.addEventListener('click', () => {
      const on = button.getAttribute('aria-pressed') !== 'true';
      button.setAttribute('aria-pressed', String(on));
      badges.forEach(({ badge, target }) => {
        badge.remove();
        target.classList.remove('manual-target');
      });
      badges = [];
      window.removeEventListener('scroll', later, true);
      window.removeEventListener('resize', later);
      if (!on) return;
      steps.forEach(({ li, target }) => {
        const badge = document.createElement('span');
        badge.className = 'manual-badge';
        badge.setAttribute('aria-hidden', 'true');
        badge.textContent = items.indexOf(li) + 1;
        document.body.appendChild(badge);
        target.classList.add('manual-target');
        badges.push({ badge, target });
      });
      place();
      window.addEventListener('scroll', later, true);
      window.addEventListener('resize', later);
      const first = steps.find(({ target }) => shown(target));
      if (first) first.target.scrollIntoView({ behavior: 'smooth', block: 'center' });
    });
  };
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', start);
  else start();
})();

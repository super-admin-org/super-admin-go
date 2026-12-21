/** The menu page and the tree of a resource: items that are moved by dragging. */
import Sortable from '../../sortablejs/Sortable.min.js';

document.querySelectorAll('[data-menu-tree]').forEach((card) => {
  const tree = card.querySelector('.dd');
  const top = tree.querySelector(':scope > .dd-list');
  const save = card.querySelector('[data-menu-save]');

  if (save) {
    [top, ...top.querySelectorAll('.dd-list')].forEach((list) => {
      new Sortable(list, {
        group: 'menu',
        draggable: '.dd-item',
        handle: '.dd-handle',
        // Links and buttons inside an item keep working.
        filter: '.dd-nodrag',
        preventOnFilter: false,
        animation: 150,
        swapThreshold: 0.65,
        emptyInsertThreshold: 8,
        ghostClass: 'dd-ghost',
      });
    });

    const places = (list) =>
      Array.from(list.querySelectorAll(':scope > .dd-item'), (item) => ({
        // A resource's tree sends IDs as text, which keeps large numbers whole.
        id: card.dataset.treeTextIds !== undefined ? item.dataset.id : Number(item.dataset.id),
        children: places(item.querySelector(':scope > .dd-list')),
      }));
    save.addEventListener('submit', () => {
      save.elements._order.value = JSON.stringify(places(top));
    });
  }

  // The switches save at once, without a new page, which would undo a move that
  // isn't saved yet.
  const note = document.querySelector('[data-menu-message]');
  let timer;
  const say = (message, failed) => {
    note.textContent = message;
    note.classList.toggle('text-red-600', failed);
    note.hidden = false;
    clearTimeout(timer);
    timer = setTimeout(() => (note.hidden = true), 8000);
  };
  card.addEventListener('submit', (e) => {
    const form = e.target.closest('[data-menu-visibility]');
    if (!form) return;
    e.preventDefault();
    if (form.getAttribute('aria-busy')) return;
    const button = form.querySelector('[role="switch"]');
    form.setAttribute('aria-busy', 'true');
    fetch(form.action, {
      method: 'POST',
      credentials: 'same-origin',
      headers: { Accept: 'application/json', 'X-Requested-With': 'XMLHttpRequest' },
      body: new URLSearchParams(new FormData(form)),
    })
      .then((response) => response.json().then((answer) => ({ ok: response.ok, answer })))
      .then(({ ok, answer }) => {
        if (!ok) {
          say(answer.message || 'The change wasn’t saved.', true);
          return;
        }
        button.setAttribute('aria-checked', String(answer.visible));
        form.elements.visible.value = answer.visible ? '0' : '1';
        form.closest('.dd-item').classList.toggle('dd-hidden', !answer.visible);
        const menu = document.getElementById('menu');
        if (menu) {
          menu.innerHTML = answer.menu;
          window.SuperAdminUI?.updateSidebarActive();
        }
        say(answer.message, false);
      })
      .catch(() => say('The change wasn’t saved. Check the connection and try again.', true))
      .finally(() => form.removeAttribute('aria-busy'));
  });

  const toggle = (hidden) => top.querySelectorAll('.dd-list').forEach((list) => list.classList.toggle('hidden', hidden));
  card.querySelector('[data-menu-expand]').addEventListener('click', () => toggle(false));
  card.querySelector('[data-menu-collapse]').addEventListener('click', () => toggle(true));
});

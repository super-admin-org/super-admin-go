/** The menu page: a tree whose items are moved by dragging. */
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
        id: Number(item.dataset.id),
        children: places(item.querySelector(':scope > .dd-list')),
      }));
    save.addEventListener('submit', () => {
      save.elements._order.value = JSON.stringify(places(top));
    });
  }

  const toggle = (hidden) => top.querySelectorAll('.dd-list').forEach((list) => list.classList.toggle('hidden', hidden));
  card.querySelector('[data-menu-expand]').addEventListener('click', () => toggle(false));
  card.querySelector('[data-menu-collapse]').addEventListener('click', () => toggle(true));
});

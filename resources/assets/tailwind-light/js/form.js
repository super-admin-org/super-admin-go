/**
 * Super Admin for Go: the form inputs that need a script. Each works on the
 * markup of views/partials/field.html, by its data attributes, and the form
 * still posts plain inputs.
 */

function initColor(root) {
  const picker = root.querySelector('[data-color-picker]');
  const text = root.querySelector('[data-color-text]');
  picker.addEventListener('input', () => {
    text.value = picker.value;
  });
  text.addEventListener('input', () => {
    const value = text.value.trim();
    if (/^#[0-9a-f]{6}$/i.test(value)) {
      picker.value = value.toLowerCase();
    } else if (/^#[0-9a-f]{3}$/i.test(value)) {
      picker.value = ('#' + value.slice(1).split('').map((c) => c + c).join('')).toLowerCase();
    }
  });
}

function initSlider(root) {
  const range = root.querySelector('input[type="range"]');
  const output = root.querySelector('[data-slider-value]');
  const show = () => {
    output.textContent = range.value;
  };
  range.addEventListener('input', show);
  show();
}

function initListbox(root) {
  const filter = root.querySelector('[data-listbox-filter]');
  const items = [...root.querySelectorAll('[data-listbox-item]')];
  const count = root.querySelector('[data-listbox-count]');
  const boxes = () => items.map((item) => item.querySelector('input'));
  const visible = () => boxes().filter((box) => !box.closest('[data-listbox-item]').hidden);
  const update = () => {
    count.textContent = boxes().filter((box) => box.checked).length;
  };

  filter.addEventListener('input', () => {
    const term = filter.value.trim().toLowerCase();
    for (const item of items) {
      item.hidden = term !== '' && !item.textContent.toLowerCase().includes(term);
    }
  });
  // Enter in the filter would send the form.
  filter.addEventListener('keydown', (event) => {
    if (event.key === 'Enter') event.preventDefault();
  });
  root.querySelector('[data-listbox-all]').addEventListener('click', () => {
    for (const box of visible()) box.checked = true;
    update();
  });
  root.querySelector('[data-listbox-none]').addEventListener('click', () => {
    for (const box of visible()) box.checked = false;
    update();
  });
  root.addEventListener('change', update);
  update();
}

function initTags(root) {
  const input = root.querySelector('[data-tag-input]');
  const name = root.dataset.name;
  const values = () => [...root.querySelectorAll('[data-tag] input')].map((hidden) => hidden.value);

  const add = (text) => {
    const value = text.trim();
    if (value === '' || values().includes(value)) return;
    const chip = document.createElement('span');
    chip.className = 'tag-chip';
    chip.dataset.tag = '';
    const hidden = document.createElement('input');
    hidden.type = 'hidden';
    hidden.name = name;
    hidden.value = value;
    const remove = document.createElement('button');
    remove.type = 'button';
    remove.dataset.tagRemove = '';
    remove.setAttribute('aria-label', 'Remove ' + value);
    remove.textContent = '×';
    chip.append(hidden, value, remove);
    root.insertBefore(chip, input);
  };
  const commit = () => {
    for (const part of input.value.split(',')) add(part);
    input.value = '';
  };

  input.addEventListener('keydown', (event) => {
    if (event.key === 'Enter' || event.key === ',') {
      event.preventDefault();
      commit();
    } else if (event.key === 'Backspace' && input.value === '') {
      const chips = root.querySelectorAll('[data-tag]');
      if (chips.length > 0) chips[chips.length - 1].remove();
    }
  });
  // A value chosen from the suggestions arrives without a key press.
  input.addEventListener('change', commit);
  input.addEventListener('blur', commit);
  root.addEventListener('click', (event) => {
    const remove = event.target.closest('[data-tag-remove]');
    if (remove) {
      remove.closest('[data-tag]').remove();
      input.focus();
    } else if (event.target === root) {
      input.focus();
    }
  });
  input.form?.addEventListener('submit', commit);
}

function initList(root) {
  const rows = root.querySelector('[data-list-rows]');
  const template = root.querySelector('[data-list-template]');
  root.querySelector('[data-list-add]').addEventListener('click', () => {
    rows.append(template.content.cloneNode(true));
    rows.lastElementChild?.querySelector('input:not([type="hidden"]), select, textarea')?.focus();
  });
  root.addEventListener('click', (event) => {
    const remove = event.target.closest('[data-list-remove]');
    if (remove && root.contains(remove)) {
      remove.closest('[data-list-row]').remove();
    }
  });
}

function initTabs(root) {
  const tabs = [...root.querySelectorAll(':scope > [role="tablist"] > [role="tab"]')];
  const open = (tab) => {
    for (const other of tabs) {
      const selected = other === tab;
      other.setAttribute('aria-selected', selected ? 'true' : 'false');
      other.tabIndex = selected ? 0 : -1;
      document.getElementById(other.getAttribute('aria-controls')).hidden = !selected;
    }
  };
  tabs.forEach((tab, i) => {
    tab.addEventListener('click', () => open(tab));
    tab.addEventListener('keydown', (event) => {
      const step = { ArrowRight: 1, ArrowLeft: -1 }[event.key];
      if (!step) return;
      event.preventDefault();
      const next = tabs[(i + step + tabs.length) % tabs.length];
      open(next);
      next.focus();
    });
  });
}

// The values that the inputs of a field send, as a When compares them.
function valuesOf(form, name) {
  const inputs = [...form.elements].filter((input) => input.name === name || input.name === name + '[]');
  const box = inputs.find((input) => input.type === 'checkbox' && input.name === name);
  if (box) return [box.checked ? box.value : '0'];
  const values = [];
  for (const input of inputs) {
    if (input.type === 'radio' || input.type === 'checkbox') {
      if (input.checked) values.push(input.value);
    } else if (input.tagName === 'SELECT') {
      for (const option of input.selectedOptions) values.push(option.value);
    } else {
      values.push(input.value);
    }
  }
  return values;
}

function initWhen(root) {
  const form = root.closest('form');
  if (!form) return;
  const update = () => {
    root.hidden = !valuesOf(form, root.dataset.when).includes(root.dataset.whenValue);
  };
  form.addEventListener('change', update);
  form.addEventListener('input', update);
  update();
}

// A box in a row of a table writes its state to the hidden input before it,
// which the request sends. Rows added later work too.
document.addEventListener('change', (event) => {
  const box = event.target.closest?.('[data-row-check]');
  if (box) box.previousElementSibling.value = box.checked ? '1' : '0';
});

const inputs = {
  '[data-color]': initColor,
  '[data-slider]': initSlider,
  '[data-listbox]': initListbox,
  '[data-tags]': initTags,
  '[data-list]': initList,
  '[data-form-tabs]': initTabs,
  '[data-when]': initWhen,
};

function init() {
  for (const [selector, setUp] of Object.entries(inputs)) {
    for (const root of document.querySelectorAll(selector)) {
      if (root.dataset.ready) continue;
      root.dataset.ready = '1';
      setUp(root);
    }
  }
}

if (document.readyState === 'loading') {
  document.addEventListener('DOMContentLoaded', init);
} else {
  init();
}

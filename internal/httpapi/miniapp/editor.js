'use strict';
const el = id => document.getElementById(id);
const handle = new URLSearchParams(location.search).get('draft');
let app, cart, busy = false;

function finish(title, info) {
  el('title').textContent = title;
  el('info').textContent = info;
  el('editor').hidden = true;
  el('done').hidden = !app;
}
function failure(message) {
  el('error').textContent = message;
  el('error').scrollIntoView({ block: 'nearest' });
}
async function request(action, edit) {
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), 15000);
  try {
    const response = await fetch('/api/miniapp/editor', {
      method: 'POST', credentials: 'omit', cache: 'no-store', signal: controller.signal,
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ action, edit, handle, initData: app.initData }),
    });
    const data = await response.json();
    if (!response.ok) throw new Error(data.error || 'Не удалось обработать запрос.');
    return data;
  } finally { clearTimeout(timer); }
}
function select(id, choices, value) {
  const field = el(id);
  field.replaceChildren(...choices.map(c => new Option(c.name, String(c.id))));
  field.value = String(value);
  if (!field.value) {
    field.prepend(new Option('Выберите заново', '', true, true));
    field.value = '';
  }
}
function count() {
  const rows = [...el('items').children];
  el('count').textContent = rows.length + ' из 20';
  el('add').disabled = rows.length >= 20;
  rows.forEach((row, i) => {
    row.querySelector('input').setAttribute('aria-label', 'Покупка ' + (i + 1));
    row.querySelector('.remove').disabled = rows.length === 1;
    row.querySelector('.split').disabled = rows.length >= 20;
  });
}
function item(value, after) {
  if (el('items').children.length >= 20) return;
  const row = document.createElement('div');
  row.className = 'line';
  const input = document.createElement('input');
  input.required = true;
  input.maxLength = 160;
  input.value = value;
  input.placeholder = 'Что купить?';
  input.enterKeyHint = 'next';
  const split = document.createElement('button');
  split.type = 'button';
  split.className = 'split';
  split.textContent = '↵';
  split.setAttribute('aria-label', 'Разделить строку');
  split.onmousedown = e => e.preventDefault();
  split.onclick = () => {
    if (split.disabled || busy) return;
    const pos = input.selectionStart;
    const rest = input.value.slice(pos).trim();
    if (pos === 0 || !input.value.slice(0, pos).trim()) {
      input.focus();
      failure('Поставьте курсор после первого товара.');
      return;
    }
    input.value = input.value.slice(0, pos).trim();
    el('error').textContent = '';
    item(rest, row).focus();
  };
  input.onkeydown = event => {
    if (event.key === 'Enter' && !event.isComposing) {
      event.preventDefault();
      split.click();
    }
  };
  const remove = document.createElement('button');
  remove.className = 'remove';
  remove.type = 'button';
  remove.textContent = '×';
  remove.setAttribute('aria-label', 'Удалить позицию');
  remove.onclick = () => { row.remove(); count(); };
  row.append(input, split, remove);
  if (after) after.after(row);
  else el('items').append(row);
  count();
  return input;
}
function calendarFields() {
  const allDay = el('allday').checked;
  el('clock').hidden = el('time').disabled = allDay;
  el('time').required = !allDay;
  el('offset').hidden = el('minutes').disabled = !el('remind').checked;
  el('minutes').required = el('remind').checked;
  el('hint').textContent = (allDay ? 'Отсчёт от 09:00. ' : '') + '0 — в момент события. Максимум 7 дней.';
  el('days').hidden = el('repeat').value !== 'weekly';
  el('limit').hidden = el('until').disabled = el('repeat').value === 'none';
  el('end').min = el('until').min = el('start').value;
}
function render(data) {
  cart = !!data.cart;
  el('family').textContent = data.family;
  el('title').textContent = cart ? 'Покупки' : 'Заметка';
  el('save').textContent = cart ? 'Сохранить покупки' : 'Создать заметку';
  el('info').textContent = 'Черновик до ' +
    new Date(data.expires).toLocaleTimeString('ru-RU', { hour: '2-digit', minute: '2-digit', timeZone: data.zone }) +
    ' · ' + data.zone + '. На правки есть 5 минут с открытия формы.';
  const group = el(cart ? 'cart' : 'note');
  group.hidden = group.disabled = false;
  el('editor').hidden = false;
  if (cart) {
    const c = data.cart;
    select('home', data.homes || [], c.homeId);
    select('category', [{id: 0, name: 'Ближайшие'}, {id: -1, name: 'Запланированные'}, ...(data.categories || [])], c.planned ? -1 : c.categoryId);
    c.titles.forEach(title => item(title));
    el('add').onclick = () => item('')?.focus();
    return;
  }
  const n = data.note;
  el('name').value = n.title;
  el('notes').value = n.notes;
  select('calendar', data.calendars, n.calendarId);
  el('start').value = n.entryDate;
  el('end').value = n.endDate || n.entryDate;
  el('time').value = n.startTime || '09:00';
  el('allday').checked = !n.startTime;
  el('remind').checked = n.remindMinutes != null;
  el('minutes').value = n.remindMinutes ?? 60;
  el('repeat').value = n.repeat || 'none';
  el('until').value = n.until || '';
  ['Пн','Вт','Ср','Чт','Пт','Сб','Вс'].forEach((day, i) => {
    const label = document.createElement('label');
    const box = document.createElement('input');
    box.type = 'checkbox';
    box.value = i + 1;
    box.checked = n.weekdays?.includes(i + 1) ?? false;
    label.append(box, day);
    el('days').append(label);
  });
  let previous = n.entryDate;
  el('start').onchange = () => {
    const start = el('start').value;
    if (!start) return;
    if (el('end').value === previous || el('end').value < start) el('end').value = start;
    previous = start;
    calendarFields();
  };
  for (const id of ['allday','remind','repeat']) el(id).onchange = calendarFields;
  calendarFields();
}
function values() {
  if (cart) {
    const category = Number(el('category').value);
    const titles = [...el('items').querySelectorAll('input')].map(i => i.value.trim());
    if (titles.some(t => !t)) throw new Error('Заполните или удалите пустые строки.');
    return {cart: {homeId: Number(el('home').value), categoryId: Math.max(0, category), planned: category < 0, titles}};
  }
  const repeat = el('repeat').value;
  const weekdays = repeat === 'weekly' ? [...el('days').querySelectorAll(':checked')].map(i => Number(i.value)) : [];
  if (repeat === 'weekly' && !weekdays.length) throw new Error('Выберите дни недели.');
  return {note: {
    title: el('name').value.trim(), notes: el('notes').value.trim(), calendarId: Number(el('calendar').value),
    entryDate: el('start').value, endDate: el('end').value, startTime: el('allday').checked ? '' : el('time').value,
    remindMinutes: el('remind').checked ? Number(el('minutes').value) : null,
    repeat, weekdays, until: repeat === 'none' ? '' : el('until').value,
  }};
}
async function submit(cancel) {
  if (busy) return;
  busy = true;
  const group = el(cart ? 'cart' : 'note');
  el('error').textContent = '';
  try {
    const edit = cancel ? undefined : values();
    group.disabled = el('save').disabled = el('cancel').disabled = el('back').disabled = true;
    const result = await request(cancel ? 'cancel' : 'save', edit);
    if (!result.ok) throw new Error('Проверьте результат в чате.');
    finish(cancel ? 'Черновик отменён' : cart ? 'Покупки добавлены' : 'Заметка создана', 'Можно вернуться в чат с ботом.');
    app.close();
  } catch (error) {
    failure(error instanceof TypeError || error.name === 'AbortError' ? 'Нет ответа. Проверьте сообщение в чате перед повторной отправкой.' : error.message);
  } finally {
    busy = false;
    group.disabled = el('save').disabled = el('cancel').disabled = el('back').disabled = false;
  }
}
async function start() {
  app = window.Telegram?.WebApp;
  if (!app?.initData) return finish('Нет доступа', 'Откройте редактор в личном чате с ботом.');
  app.ready();
  app.expand();
  el('back').onclick = el('done').onclick = () => app.close();
  el('editor').onsubmit = event => { event.preventDefault(); submit(false); };
  el('cancel').onclick = () => { if (confirm('Отменить черновик без сохранения?')) submit(true); };
  try { render(await request('open')); }
  catch (error) { finish('Не удалось открыть', error.message); }
}
if (!handle || !new URLSearchParams(location.hash.slice(1)).has('tgWebAppData')) {
  finish('Откройте через бота', 'Нажмите «Редактировать» под черновиком.');
} else {
  const sdk = document.createElement('script');
  sdk.src = 'https://telegram.org/js/telegram-web-app.js?65';
  const timeout = setTimeout(() => finish('Telegram недоступен', 'Откройте редактор заново.'), 12000);
  sdk.onload = () => { clearTimeout(timeout); start(); };
  sdk.onerror = () => { clearTimeout(timeout); finish('Telegram недоступен', 'Проверьте соединение и повторите попытку.'); };
  document.head.append(sdk);
}

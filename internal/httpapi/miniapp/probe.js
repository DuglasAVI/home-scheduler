'use strict';
const byId = id => document.getElementById(id);
function result(title, detail, access) {
  byId('status').textContent = title;
  byId('info').textContent = detail;
  byId('access').textContent = access;
}
async function check() {
  const app = window.Telegram?.WebApp;
  if (!app?.initData) {
    byId('platform').textContent = 'Нет данных';
    result('Откройте через бота', 'Отправьте /miniapp в личном чате с ботом и нажмите кнопку в ответе.', 'Нет доступа');
    return;
  }
  app.ready();
  byId('platform').textContent = app.platform + ' · ' + app.version;
  byId('close').hidden = false;
  byId('close').onclick = () => app.close();
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), 12000);
  try {
    const response = await fetch('/api/miniapp/probe', {
      method: 'POST', credentials: 'omit', cache: 'no-store', signal: controller.signal,
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ initData: app.initData }),
    });
    if (response.status === 403) {
      result('Доступ не подтверждён', 'Запустите /miniapp заново с аккаунта владельца. Проверка доступна один раз в течение пяти минут.', 'Нет доступа');
    } else if (response.ok && (await response.json()).ok === true) {
      result('Проверка пройдена', 'Telegram подтвердил аккаунт. Привязка к семье действует. Календарь и покупки не изменились.', 'Подтверждены');
    } else {
      throw new Error();
    }
  } catch {
    result('Нет ответа сервера', 'Проверьте соединение и повторите команду /miniapp.', 'Не проверены');
  } finally {
    clearTimeout(timer);
  }
}

// Load the Telegram bridge only on a Mini App launch, never on a plain visit.
if (!new URLSearchParams(location.hash.slice(1)).has('tgWebAppData')) {
  check();
} else {
  const sdk = document.createElement('script');
  sdk.src = 'https://telegram.org/js/telegram-web-app.js?65';
  const unavailable = () => {
    byId('platform').textContent = 'Недоступен';
    result('Не загрузился Telegram', 'Проверьте доступ к telegram.org и повторите /miniapp.', 'Не проверены');
  };
  const timer = setTimeout(unavailable, 12000);
  sdk.onload = () => { clearTimeout(timer); check(); };
  sdk.onerror = () => { clearTimeout(timer); unavailable(); };
  document.head.append(sdk);
}

// Match the bot's pasted-list separators, including decimal quantities.
export function splitShoppingList(raw: string): string[] {
  let text = raw.trim();
  if (/^"[^"]*"$/.test(text)) text = text.slice(1, -1);
  return text.split(/[\r\n]+/).flatMap(line =>
    line.trim().replace(/\\$/, '').replace(/,/g, (_, i, s) =>
      /\d/.test(s[i - 1]) && /\d/.test(s[i + 1]) ? ',' : '\n').split('\n')
  ).map(title => title.trim()).filter(Boolean);
}

export function purchaseTime(value: string, timeZone: string) {
  const date = new Date(value);
  const format: Intl.DateTimeFormatOptions = {
    day: 'numeric', month: 'short', year: 'numeric', hour: '2-digit', minute: '2-digit',
  };
  try { return date.toLocaleString('ru-RU', { ...format, timeZone }); }
  catch { return date.toLocaleString('ru-RU', format); }
}

export function listError(titles: string[]) {
  if (titles.length > 20) return 'Можно добавить до 20 покупок за раз.';
  const index = titles.findIndex(title => [...title].length > 160 || /\p{Cc}/u.test(title));
  if (index >= 0) return 'Проверьте позицию №' + (index + 1) + '. До 160 символов без табуляции и управляющих знаков.';
}

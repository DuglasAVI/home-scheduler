import { describe, expect, it } from 'vitest';
import { listError, purchaseTime, splitShoppingList } from './shopping';

it('formats purchases in the family timezone with a local fallback for unsupported zones', () => {
  const at = '2026-12-19T23:25:00Z';
  expect(purchaseTime(at, 'Europe/Moscow')).toMatch(/20.*02:25/);
  expect(purchaseTime(at, 'Local')).toEqual(purchaseTime(at, Intl.DateTimeFormat().resolvedOptions().timeZone));
});

describe('shopping list paste', () => {
  it('uses the same separators as Telegram and ignores blank lines', () => {
    expect(splitShoppingList('"морковь \\\r\nкартофель, зелень?\n\\\n\nфарш говяжий\nкурица бедро без кости ?\nгорошек,огурцы,,сливки безлактозные"'))
      .toEqual(['морковь', 'картофель', 'зелень?', 'фарш говяжий', 'курица бедро без кости ?', 'горошек', 'огурцы', 'сливки безлактозные']);
    expect(splitShoppingList('молоко 1,5 л, сыр и зелень, 0,25 кг чая')).toEqual(['молоко 1,5 л', 'сыр и зелень', '0,25 кг чая']);
    expect(splitShoppingList(' ,\r\n , ')).toEqual([]);
  });
  it('checks the entire batch before writing', () => {
    expect(listError(Array(20).fill('а'.repeat(160)))).toBeUndefined();
    expect(listError(Array(21).fill('сыр'))).toBeTruthy();
    expect(listError(['хлеб', 'а'.repeat(161)])).toContain('№2');
    expect(listError(['хлеб\tсыр'])).toBeTruthy();
  });
});

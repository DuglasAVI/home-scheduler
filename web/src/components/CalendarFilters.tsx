import { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Plus } from 'lucide-react';
import { api, jsonOptions } from '../lib/api';
import type { MemberCalendar } from '../lib/types';
import { Dialog } from './Dialog';

const shared = { id: 0, name: 'Семейный', owner: '', ownerId: 0 };
export function calendarLabel(c: MemberCalendar) {
  return c.id ? c.owner + ' · ' + c.name : c.name;
}

function readHidden(key: string): number[] {
  try {
    const saved: unknown = JSON.parse(localStorage.getItem(key) || '[]');
    return Array.isArray(saved) ? saved.filter(Number.isInteger) : [];
  } catch { return []; }
}

export function useCalendars(userId?: number, familyId?: number) {
  const client = useQueryClient();
  const key = ['calendars', userId, familyId];
  const path = '/api/families/' + familyId + '/calendars';
  const query = useQuery({
    queryKey: key,
    enabled: Boolean(userId && familyId),
    queryFn: () => api<{ calendars: MemberCalendar[] }>(path),
    refetchInterval: 30_000,
  });
  const storageKey = 'scheduler:hidden:' + userId + ':' + familyId;
  const [selection, setSelection] = useState<{ key: string; hidden: number[] }>();
  const hidden = selection?.key === storageKey ? selection.hidden : readHidden(storageKey);
  function toggle(id: number, visible: boolean) {
    const next = visible ? hidden.filter(item => item !== id) : [...hidden, id];
    setSelection({ key: storageKey, hidden: next });
    try { localStorage.setItem(storageKey, JSON.stringify(next)); } catch { /* Session only */ }
  }
  async function create(name: string) {
    const { calendar } = await api<{ calendar: MemberCalendar }>(path, jsonOptions('POST', { name }));
    toggle(calendar.id, true);
    await client.invalidateQueries({ queryKey: key });
  }
  return { calendars: [shared, ...(query.data?.calendars ?? [])], hidden, toggle, create, error: query.isError };
}

export function CalendarFilters({ calendars, hidden, toggle, create, error }: ReturnType<typeof useCalendars>) {
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState('');
  return <section className="calendar-filters" aria-label="Календари">
    {calendars.map(c => <label key={c.id}>
      <input type="checkbox" checked={!hidden.includes(c.id)} onChange={event => toggle(c.id, event.target.checked)} />
      {calendarLabel(c)}
    </label>)}
    <button className="text-button" onClick={() => { setOpen(true); setMessage(''); }}><Plus size={16}/>Личный календарь</button>
    {error && <span role="alert">Не удалось загрузить список календарей</span>}
    {open && <Dialog title="Новый личный календарь" onClose={() => setOpen(false)}>
      <p>Все участники этой семьи смогут видеть, добавлять и менять записи.</p>
      <form className="entry-form" onSubmit={async event => {
        event.preventDefault();
        const name = String(new FormData(event.currentTarget).get('name')).trim();
        setBusy(true);
        try { await create(name); setOpen(false); }
        catch (reason) { setMessage(reason instanceof Error ? reason.message : 'Не удалось создать календарь'); }
        finally { setBusy(false); }
      }}>
        <label>Название календаря<input name="name" autoFocus maxLength={60} required placeholder="Работа, занятия, поездки" /></label>
        {message && <span role="alert" className="form-error">{message}</span>}
        <button className="primary-button" disabled={busy}>Создать календарь</button>
      </form>
    </Dialog>}
  </section>;
}

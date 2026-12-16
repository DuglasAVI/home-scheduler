import { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { CalendarColor, nextColor } from './CalendarColor';
import { Plus, Pencil } from 'lucide-react';
import { api, jsonOptions } from '../lib/api';
import type { MemberCalendar } from '../lib/types';
import { Dialog } from './Dialog';
import { snapshot } from '../lib/snapshots';
import { useSession } from './Session';

const shared = { state: "active", id: 0, name: 'Семейный', owner: '', ownerId: 0 };
export function calendarLabel(c: MemberCalendar) {
  return c.id ? c.owner + ' · ' + c.name : c.name;
}

function readHidden(key: string): number[] {
  try {
    const saved: unknown = JSON.parse(localStorage.getItem(key) || '[]');
    return Array.isArray(saved) ? saved.filter(Number.isInteger) : [];
  } catch { return []; }
}

export function useCalendars(userId?: number, familyId?: number, familyColor = '#fffcc4') {
  const client = useQueryClient();
  const key = ['calendars', userId, familyId];
  const path = '/api/families/' + familyId + '/calendars';
  const query = useQuery({
    ...snapshot<{ calendars: MemberCalendar[] }>(key, path),
    enabled: Boolean(userId && familyId),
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
  async function create(name: string, color: string) {
    const { calendar } = await api<{ calendar: MemberCalendar }>(path, jsonOptions('POST', { name, color }));
    toggle(calendar.id, true);
    await client.invalidateQueries({ queryKey: key });
  }
  async function updateCalendar(id: number, changes: { name?: string; color?: string }) {
    await api(path + '/' + id, jsonOptions('PATCH', changes));
    await Promise.all([
      client.invalidateQueries({ queryKey: key }),
      client.invalidateQueries({ queryKey: ['entries', userId, familyId] }),
    ]);
  }
  const allCalendars = [{ ...shared, color: familyColor }, ...(query.data?.calendars ?? [])];
  return { userId, updateCalendar, allCalendars, calendars: allCalendars.filter(c => c.state === 'active'), hidden, toggle, create, error: query.isError };
}

export function CalendarFilters({ userId, updateCalendar, calendars, hidden, toggle, create, error }: ReturnType<typeof useCalendars>) {
  const { offline } = useSession();
  const [editing, setEditing] = useState<MemberCalendar | 'new' | null>(null);
  const [color, setColor] = useState('');
  function open(target: MemberCalendar | 'new') {
    setColor(target === 'new' ? nextColor(calendars.map(c => c.color)) : target.color);
    setEditing(target);
    setMessage('');
  }
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState('');
  return <section className="calendar-filters" aria-label="Календари">
    {calendars.map(c => <div key={c.id} className="calendar-filter">
      <label style={{ backgroundColor: c.color }}>
        <input type="checkbox" checked={!hidden.includes(c.id)} onChange={event => toggle(c.id, event.target.checked)} />
        {calendarLabel(c)}
      </label>
      {!offline && c.ownerId === userId && <button className="icon-button" title="Изменить название и цвет" aria-label={'Изменить календарь ' + c.name}
        onClick={() => open(c)}><Pencil size={16} /></button>}
    </div>)}
    {!offline && <button className="text-button" onClick={() => open('new')}><Plus size={16}/>Личный календарь</button>}
    {!offline && error && <span role="alert">Не удалось загрузить список календарей</span>}
    {editing && <Dialog title={editing === 'new' ? 'Новый личный календарь' : 'Изменить календарь «' + editing.name + '»'} onClose={() => setEditing(null)}>
      <p>{editing === 'new' ? 'Все участники этой семьи смогут видеть, добавлять и менять записи.' : 'Название и цвет видны всей семье. Все записи сохранятся.'}</p>
      <form className="entry-form" onSubmit={async event => {
        event.preventDefault();
        const name = String(new FormData(event.currentTarget).get('name')).trim();
        setBusy(true);
        try {
          if (editing === 'new') await create(name, color);
          else {
            const changes = {
              ...(name !== editing.name && { name }),
              ...(color !== editing.color && { color }),
            };
            if (Object.keys(changes).length) await updateCalendar(editing.id, changes);
          }
          setEditing(null);
        }
        catch (reason) { setMessage(reason instanceof Error ? reason.message : 'Не удалось сохранить календарь'); }
        finally { setBusy(false); }
      }}>
        <label>Название календаря
          <input name="name" defaultValue={editing === 'new' ? '' : editing.name} autoFocus maxLength={60}
            required pattern=".*\S.*" title="Введите название календаря" placeholder="Работа, занятия, поездки" />
        </label>
        <CalendarColor label="Цвет карточек" value={color} onChange={setColor} />
        {message && <span role="alert" className="form-error">{message}</span>}
        <button className="primary-button" disabled={busy}>{editing === 'new' ? 'Создать календарь' : 'Сохранить изменения'}</button>
      </form>
    </Dialog>}
  </section>;
}

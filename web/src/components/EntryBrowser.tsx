import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { api, jsonOptions } from '../lib/api';
import type { Entry, MemberCalendar } from '../lib/types';
import { calendarLabel } from './CalendarFilters';
import { Dialog } from './Dialog';

type Props = {
  familyId: number;
  calendars: MemberCalendar[];
  trash: boolean;
  onClose: () => void;
  onOpen: (entry: Entry) => void;
  refresh: () => Promise<void>;
};

export function EntryBrowser({ familyId, calendars, trash, onClose, onOpen, refresh }: Props) {
  const [query, setQuery] = useState('');
  const [calendar, select] = useState('');
  const [error, setError] = useState('');
  const base = '/api/families/' + familyId;
  const list = useQuery({
    queryKey: ['browse', familyId, trash],
    queryFn: () => api<{ entries: Entry[] }>(base + '/search?trash=' + Number(trash)),
    staleTime: 0,
  });
  const results = (list.data?.entries || []).filter(e =>
    (!calendar || String(e.calendarId) === calendar) &&
    [e.title, e.notes, e.createdBy].some(value => value.toLocaleLowerCase().includes(query.trim().toLocaleLowerCase())));
  async function restore(entry: Entry) {
    try {
      await api(base + '/entries/' + entry.id + '/restore', jsonOptions('POST', {}));
      await Promise.all([list.refetch(), refresh()]);
    } catch { setError('Не удалось восстановить запись. Обновите список.'); }
  }
  return <Dialog title={trash ? 'Корзина' : 'Поиск по календарям'} onClose={onClose}>
    <div className="form-grid">
      <input type="search" autoFocus aria-label="Найти запись" placeholder="Название, заметка или автор" value={query} onChange={event => setQuery(event.target.value)} />
      <select aria-label="Фильтр по календарю" value={calendar} onChange={event => select(event.target.value)}>
        <option value="">Все календари</option>
        {calendars.map(c => <option key={c.id} value={c.id}>{calendarLabel(c)}</option>)}
      </select>
    </div>
    {error && <p role="alert">{error}</p>}
    {list.isLoading ? <p>Загрузка…</p> : list.isError ? <p>Не удалось загрузить список</p> :
      !results.length && <p>{trash && !query ? 'Корзина пуста' : 'Совпадений нет'}</p>}
    {results.map(e => <div className="manage-row" key={e.id}>
      <div style={{ borderLeft: '6px solid ' + e.color, paddingLeft: 10 }}>
        <strong>{e.title}</strong>
        <small>{e.entryDate.split('-').reverse().join('.')} {e.startTime} · {e.createdBy}{e.repeat && e.repeat !== 'none' && ' · серия'}</small>
      </div>
      <button className="text-button" onClick={() => trash ? restore(e) : onOpen(e)}>{trash ? 'Восстановить' : 'Открыть'}</button>
    </div>)}
  </Dialog>;
}

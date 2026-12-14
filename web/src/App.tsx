import { Shopping } from "./components/Shopping";
import { useEffect, useMemo, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { addDays, differenceInCalendarDays, parseISO } from 'date-fns';
import { EntryBrowser } from './components/EntryBrowser';
import { Plus, Search, Trash2 } from 'lucide-react';
import { api, jsonOptions } from './lib/api';
import { familyToday, isoDate, monthDays, viewRange, weekDays } from './lib/dates';
import type { Entry, EntryInput, Family, User, View } from './lib/types';
import { AuthScreen } from './components/AuthScreen';
import { FamilyOnboarding } from './components/FamilyOnboarding';
import { CalendarHeader } from './components/CalendarHeader';
import { CalendarFilters, useCalendars, calendarLabel } from './components/CalendarFilters';
import { CalendarWeek } from './components/CalendarWeek';
import { Sticker } from './components/Sticker';
import { EntryDialog } from './components/EntryDialog';
import { SettingsDialog } from './components/SettingsDialog';

export default function App() {
  const queryClient = useQueryClient();
  const [user, setUser] = useState<User | null>(null);
  const [authChecked, setAuthChecked] = useState(false);
  const [familyId, setFamilyId] = useState<number | null>(null);
  const [shopping, setShopping] = useState(false);
  const [view, setView] = useState<View>('week');
  const [selectedDay, setAnchor] = useState<Date | null>(null);
  const [now, setNow] = useState(() => new Date());
  useEffect(() => {
    const timer = window.setInterval(() => setNow(new Date()), 30_000);
    return () => window.clearInterval(timer);
  }, []);
  const [dialogDate, setDialogDate] = useState(new Date());
  const [editing, setEditing] = useState<Entry | null>(null);
  const [entryDialog, setEntryDialog] = useState(false);
  const [browser, setBrowser] = useState<'search' | 'trash' | null>(null);
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [toast, setToast] = useState('');

  useEffect(() => {
    api<{ user: User | null }>('/api/me').then((result) => setUser(result.user)).catch(() => setUser(null)).finally(() => setAuthChecked(true));
  }, []);
  useEffect(() => {
    const unauthorized = () => {
      queryClient.clear();
      setUser(null);
      setShopping(false);
      setFamilyId(null);
      setEntryDialog(false);
      setSettingsOpen(false);
      setBrowser(null);
      setEditing(null);
      setToast('');
      setAnchor(null);
    };
    window.addEventListener('scheduler:unauthorized', unauthorized);
    return () => window.removeEventListener('scheduler:unauthorized', unauthorized);
  }, [queryClient]);
  useEffect(() => {
    if (!toast) return;
    const timer = window.setTimeout(() => setToast(''), 3000);
    return () => window.clearTimeout(timer);
  }, [toast]);

  const familiesQuery = useQuery({
    queryKey: ['families', user?.id],
    queryFn: () => api<{ families: Family[] }>('/api/families'),
    enabled: Boolean(user),
    select: (result) => result.families,
    refetchInterval: 30_000,
  });
  const families = useMemo(() => familiesQuery.data ?? [], [familiesQuery.data]);
  const family = families.find((item) => item.id === familyId) ?? families[0];
  useEffect(() => {
    if (familyId !== null && family?.id !== familyId) {
      setEntryDialog(false);
      setEditing(null);
      setBrowser(null);
      setSettingsOpen(false);
    }
    if (family && family.id !== familyId) setFamilyId(family.id);
  }, [family, familyId]);

  const today = familyToday(family?.timezone || 'UTC', now);
  const anchor = selectedDay ?? today;
  const range = viewRange(anchor, view);
  const entriesQuery = useQuery({
    queryKey: ['entries', user?.id, family?.id, range.from, range.to],
    queryFn: () => api<{ entries: Entry[] }>(`/api/families/${family!.id}/entries?from=${range.from}&to=${range.to}`),
    enabled: Boolean(family) && !shopping,
    select: (result) => result.entries,
    refetchInterval: 30_000,
  });
  const filters = useCalendars(user?.id, family?.id, family?.color);
  const entries = (entriesQuery.data ?? []).filter(entry => !filters.hidden.includes(entry.calendarId));
  const calendarName = (entry: Entry) => {
    const calendar = filters.calendars.find(c => c.id && c.id === entry.calendarId);
    if (!calendar) return undefined;
    return calendar.owner === entry.createdBy ? calendar.name : calendarLabel(calendar);
  };

  const invalidate = async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ['entries'] }),
      queryClient.invalidateQueries({ queryKey: ['families'] }),
    ]);
  };

  const openNew = (date = anchor) => {
    setEditing(null);
    setDialogDate(date);
    setEntryDialog(true);
  };

  const saveEntry = async (input: EntryInput) => {
    if (!family) return;
    if (editing) {
      await api(`/api/families/${family.id}/entries/${editing.id}`, jsonOptions('PUT', input));
    } else {
      await api(`/api/families/${family.id}/entries`, jsonOptions('POST', input));
    }
    if (filters.hidden.includes(input.calendarId)) filters.toggle(input.calendarId, true);
    await invalidate();
    setEntryDialog(false);
    setToast(editing ? 'Стикер обновлён' : 'Стикер добавлен');
  };

  const deleteEntry = async (occurrence?: string) => {
    if (!family || !editing) return;
    await api(`/api/families/${family.id}/entries/${editing.id}?version=${editing.version}&occurrence=${occurrence || ''}`, { method: 'DELETE' });
    await invalidate();
    setEntryDialog(false);
    setToast('Запись в корзине');
  };

  const logout = async () => {
    await api('/api/logout', jsonOptions('POST', {})).catch(() => undefined);
    window.dispatchEvent(new Event('scheduler:unauthorized'));
  };

  if (!authChecked) return <main className="loading-page">Открываем холодильник…</main>;
  if (!user) return <AuthScreen onLogin={(loggedIn) => { setUser(loggedIn); queryClient.invalidateQueries({ queryKey: ['families'] }); }} />;
  if (familiesQuery.isLoading) return <main className="loading-page">Ищем семейные стикеры…</main>;
  if (familiesQuery.isError && !family) return <main className="loading-page"><button className="primary-button" onClick={() => familiesQuery.refetch()}>Не удалось загрузить семьи. Повторить</button></main>;
  if (!family) return <FamilyOnboarding onReady={(created) => { setFamilyId(created.id); queryClient.invalidateQueries({ queryKey: ['families'] }); }} />;

  const entriesFor = (date: Date) => entries.filter(entry => entry.entryDate <= isoDate(date) && entry.endDate >= isoDate(date));
  const edit = (entry: Entry) => { setEditing(entry); setEntryDialog(true); };
  const move = async (entry: Entry, date: string) => {
    if (date === entry.entryDate) return;
    if (entry.seriesStart && !window.confirm('Перенести только этот повтор?')) return;
    const duration = differenceInCalendarDays(parseISO(entry.endDate), parseISO(entry.entryDate));
    const input: EntryInput = {
      title: entry.title, notes: entry.notes, calendarId: entry.calendarId, startTime: entry.startTime,
      entryDate: date, endDate: isoDate(addDays(parseISO(date), duration)), version: entry.version,
      remindMinutes: entry.remindMinutes, repeat: 'none', occurrence: entry.seriesStart ? entry.entryDate : undefined,
    };
    try {
      await api('/api/families/' + family.id + '/entries/' + entry.id, jsonOptions('PUT', input));
      await invalidate();
      setToast('Перенесено на ' + date.split('-').reverse().join('.'));
    } catch (reason) { setToast(reason instanceof Error ? reason.message : 'Не удалось перенести'); }
  };
  const weekProps = {
    onMove: move,
    today: isoDate(today), entries, calendarName, onAdd: openNew, onEdit: edit,
    onDay: (day: Date) => { setAnchor(day); setView('day'); },
  };
  const month = view === 'month' ? monthDays(anchor) : [];

  return (
    <div className={`app-shell bg-${family.background}`}>
      <CalendarHeader families={families} family={family} user={user} anchor={anchor} view={view}
        onFamily={(id) => { setFamilyId(id); setAnchor(null); }} onAnchor={setAnchor} shopping={shopping} onShopping={() => setShopping(true)}
        onView={next => { setShopping(false); setView(next); }} onAdd={() => openNew()}
        onSettings={() => setSettingsOpen(true)} onLogout={logout} />
      {shopping ? <Shopping key={family.id} familyId={family.id} userId={user.id} /> : <main className={`calendar-board view-${view}`}>
        <div className="board-tools">
          <CalendarFilters key={family.id} {...filters} />
          <div className="board-buttons">
            <button className="text-button" onClick={() => setBrowser('search')}><Search size={17} />Поиск</button>
            <button className="text-button" onClick={() => setBrowser('trash')}><Trash2 size={17} />Корзина</button>
          </div>
        </div>
        {browser && <EntryBrowser key={family.id} familyId={family.id} trash={browser === 'trash'} calendars={filters.calendars}
          onClose={() => setBrowser(null)} refresh={invalidate} onOpen={entry => { setBrowser(null); edit(entry); }} />}
        {filters.calendars.every(c => filters.hidden.includes(c.id)) && <p>Выберите календарь, чтобы увидеть записи.</p>}
        {entriesQuery.isLoading && <div role="status">Загружаем записи…</div>}
        {entriesQuery.isError && <div className="board-error">Не удалось загрузить записи.<button onClick={() => entriesQuery.refetch()}>Повторить</button></div>}
        {view === 'day' && <section className="day-board">
          <div className="day-board-heading"><span>{entriesFor(anchor).length} стикеров</span><button className="text-button" onClick={() => openNew(anchor)}><Plus size={17} />На этот день</button></div>
          <div className="day-stickers">
            {entriesFor(anchor).map((entry, index) => <Sticker key={entry.id + entry.entryDate} entry={entry} calendarName={calendarName(entry)} index={index} onClick={() => edit(entry)} />)}
            {entriesQuery.isSuccess && filters.calendars.some(c => !filters.hidden.includes(c.id)) && entriesFor(anchor).length === 0 && <button className="empty-day" onClick={() => openNew(anchor)}>День свободен. Наклеить первый стикер?</button>}
          </div>
        </section>}
        {view === 'week' && <CalendarWeek {...weekProps} days={weekDays(anchor)} />}
        {view === 'month' && <section className="month-grid">
          {['Пн', 'Вт', 'Ср', 'Чт', 'Пт', 'Сб', 'Вс'].map(day => <div className="weekday-label" key={day}>{day}</div>)}
          {[0, 7, 14, 21, 28, 35].map(start => <CalendarWeek key={isoDate(month[start])} {...weekProps}
            days={month.slice(start, start + 7)} month={anchor.getMonth()} />)}
        </section>}
      </main>}
      {entryDialog && <EntryDialog timezone={family.timezone} key={editing?.id ?? `new-${dialogDate.toISOString()}`} familyId={family.id}
        calendars={filters.calendars} defaultCalendarId={filters.calendars.find(c => !filters.hidden.includes(c.id))?.id ?? 0}
        entry={editing ?? undefined} initialDate={dialogDate}
        onClose={() => setEntryDialog(false)} onSave={saveEntry} onDelete={editing ? deleteEntry : undefined} />}
      {settingsOpen && <SettingsDialog userId={user.id} calendars={filters.allCalendars} family={family} onClose={() => setSettingsOpen(false)} onFamily={(updated) => {
        queryClient.setQueryData(['families', user.id], { families: families.map((item) => item.id === updated.id ? updated : item) });
        queryClient.invalidateQueries({ queryKey: ['entries', user.id, updated.id] });
        setFamilyId(updated.id);
      }} />}
      {toast && <div className="toast" role="status">{toast}</div>}
    </div>
  );
}

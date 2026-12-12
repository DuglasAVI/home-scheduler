import { useEffect, useMemo, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Plus } from 'lucide-react';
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
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [toast, setToast] = useState('');

  useEffect(() => {
    api<{ user: User | null }>('/api/me').then((result) => setUser(result.user)).catch(() => setUser(null)).finally(() => setAuthChecked(true));
  }, []);
  useEffect(() => {
    const unauthorized = () => {
      queryClient.clear();
      setUser(null);
      setFamilyId(null);
      setEntryDialog(false);
      setSettingsOpen(false);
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
    if (family && family.id !== familyId) setFamilyId(family.id);
  }, [family, familyId]);

  const today = familyToday(family?.timezone || 'UTC', now);
  const anchor = selectedDay ?? today;
  const range = viewRange(anchor, view);
  const entriesQuery = useQuery({
    queryKey: ['entries', user?.id, family?.id, range.from, range.to],
    queryFn: () => api<{ entries: Entry[] }>(`/api/families/${family!.id}/entries?from=${range.from}&to=${range.to}`),
    enabled: Boolean(family),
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

  const deleteEntry = async () => {
    if (!family || !editing) return;
    await api(`/api/families/${family.id}/entries/${editing.id}?version=${editing.version}`, { method: 'DELETE' });
    await invalidate();
    setEntryDialog(false);
    setToast('Стикер удалён');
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
  const weekProps = {
    today: isoDate(today), entries, calendarName, onAdd: openNew, onEdit: edit,
    onDay: (day: Date) => { setAnchor(day); setView('day'); },
  };
  const month = view === 'month' ? monthDays(anchor) : [];

  return (
    <div className={`app-shell bg-${family.background}`}>
      <CalendarHeader families={families} family={family} user={user} anchor={anchor} view={view}
        onFamily={(id) => { setFamilyId(id); setAnchor(null); }} onAnchor={setAnchor} onView={setView} onAdd={() => openNew()}
        onSettings={() => setSettingsOpen(true)} onLogout={logout} />
      <main className={`calendar-board view-${view}`}>
        <CalendarFilters key={family.id} {...filters} />
        {filters.calendars.every(c => filters.hidden.includes(c.id)) && <p>Выберите календарь, чтобы увидеть записи.</p>}
        {entriesQuery.isLoading && <div role="status">Загружаем дела…</div>}
        {entriesQuery.isError && <div className="board-error">Не удалось загрузить дела.<button onClick={() => entriesQuery.refetch()}>Повторить</button></div>}
        {view === 'day' && <section className="day-board">
          <div className="day-board-heading"><span>{entriesFor(anchor).length} стикеров</span><button className="text-button" onClick={() => openNew(anchor)}><Plus size={17} />На этот день</button></div>
          <div className="day-stickers">
            {entriesFor(anchor).map((entry, index) => <Sticker key={entry.id} entry={entry} calendarName={calendarName(entry)} index={index} onClick={() => edit(entry)} />)}
            {entriesQuery.isSuccess && filters.calendars.some(c => !filters.hidden.includes(c.id)) && entriesFor(anchor).length === 0 && <button className="empty-day" onClick={() => openNew(anchor)}>День свободен. Наклеить первый стикер?</button>}
          </div>
        </section>}
        {view === 'week' && <CalendarWeek {...weekProps} days={weekDays(anchor)} />}
        {view === 'month' && <section className="month-grid">
          {['Пн', 'Вт', 'Ср', 'Чт', 'Пт', 'Сб', 'Вс'].map(day => <div className="weekday-label" key={day}>{day}</div>)}
          {[0, 7, 14, 21, 28, 35].map(start => <CalendarWeek key={isoDate(month[start])} {...weekProps}
            days={month.slice(start, start + 7)} month={anchor.getMonth()} />)}
        </section>}
      </main>
      {entryDialog && <EntryDialog key={editing?.id ?? `new-${dialogDate.toISOString()}`} familyId={family.id}
        calendars={filters.calendars} defaultCalendarId={filters.calendars.find(c => !filters.hidden.includes(c.id))?.id ?? 0}
        entry={editing ?? undefined} initialDate={dialogDate}
        onClose={() => setEntryDialog(false)} onSave={saveEntry} onDelete={editing ? deleteEntry : undefined} />}
      {settingsOpen && <SettingsDialog family={family} onClose={() => setSettingsOpen(false)} onFamily={(updated) => {
        queryClient.setQueryData(['families', user.id], { families: families.map((item) => item.id === updated.id ? updated : item) });
        queryClient.invalidateQueries({ queryKey: ['entries', user.id, updated.id] });
        setFamilyId(updated.id);
      }} />}
      {toast && <div className="toast" role="status">{toast}</div>}
    </div>
  );
}

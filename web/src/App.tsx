import { useEffect, useMemo, useState } from 'react';
import { keepPreviousData, useQuery, useQueryClient } from '@tanstack/react-query';
import { Plus } from 'lucide-react';
import { api, jsonOptions } from './lib/api';
import { isoDate, monthDays, viewRange, weekDays } from './lib/dates';
import type { Entry, EntryInput, Family, User, View } from './lib/types';
import { AuthScreen } from './components/AuthScreen';
import { FamilyOnboarding } from './components/FamilyOnboarding';
import { CalendarHeader } from './components/CalendarHeader';
import { Sticker } from './components/Sticker';
import { EntryDialog } from './components/EntryDialog';
import { SettingsDialog } from './components/SettingsDialog';

export default function App() {
  const queryClient = useQueryClient();
  const [user, setUser] = useState<User | null>(null);
  const [authChecked, setAuthChecked] = useState(false);
  const [familyId, setFamilyId] = useState<number | null>(null);
  const [view, setView] = useState<View>('week');
  const [anchor, setAnchor] = useState(new Date());
  const [dialogDate, setDialogDate] = useState(new Date());
  const [editing, setEditing] = useState<Entry | null>(null);
  const [entryDialog, setEntryDialog] = useState(false);
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [toast, setToast] = useState('');

  useEffect(() => {
    api<{ user: User | null }>('/api/me').then((result) => setUser(result.user)).catch(() => setUser(null)).finally(() => setAuthChecked(true));
  }, []);
  useEffect(() => {
    const unauthorized = () => { setUser(null); setFamilyId(null); };
    window.addEventListener('scheduler:unauthorized', unauthorized);
    return () => window.removeEventListener('scheduler:unauthorized', unauthorized);
  }, []);
  useEffect(() => {
    if (!toast) return;
    const timer = window.setTimeout(() => setToast(''), 3000);
    return () => window.clearTimeout(timer);
  }, [toast]);

  const familiesQuery = useQuery({
    queryKey: ['families'],
    queryFn: () => api<{ families: Family[] }>('/api/families'),
    enabled: Boolean(user),
    select: (result) => result.families,
  });
  const families = useMemo(() => familiesQuery.data ?? [], [familiesQuery.data]);
  const family = families.find((item) => item.id === familyId) ?? families[0];
  useEffect(() => {
    if (family && family.id !== familyId) setFamilyId(family.id);
  }, [family, familyId]);

  const range = viewRange(anchor, view);
  const entriesQuery = useQuery({
    queryKey: ['entries', family?.id, range.from, range.to],
    queryFn: () => api<{ entries: Entry[] }>(`/api/families/${family!.id}/entries?from=${range.from}&to=${range.to}`),
    enabled: Boolean(family),
    select: (result) => result.entries,
    placeholderData: keepPreviousData,
  });
  const entries = entriesQuery.data ?? [];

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
    queryClient.clear();
    setUser(null);
    setFamilyId(null);
  };

  if (!authChecked) return <main className="loading-page">Открываем холодильник…</main>;
  if (!user) return <AuthScreen onLogin={(loggedIn) => { setUser(loggedIn); queryClient.invalidateQueries({ queryKey: ['families'] }); }} />;
  if (familiesQuery.isLoading) return <main className="loading-page">Ищем семейные стикеры…</main>;
  if (!family) return <FamilyOnboarding onReady={(created) => { setFamilyId(created.id); queryClient.invalidateQueries({ queryKey: ['families'] }); }} />;

  const entriesFor = (date: Date) => entries.filter((entry) => entry.entryDate === isoDate(date));

  return (
    <div className={`app-shell bg-${family.background}`}>
      <CalendarHeader families={families} family={family} user={user} anchor={anchor} view={view}
        onFamily={setFamilyId} onAnchor={setAnchor} onView={setView} onAdd={() => openNew()}
        onSettings={() => setSettingsOpen(true)} onLogout={logout} />
      <main className={`calendar-board view-${view}`}>
        {entriesQuery.isError && <div className="board-error">Не удалось загрузить дела.<button onClick={() => entriesQuery.refetch()}>Повторить</button></div>}
        {view === 'day' && <section className="day-board">
          <div className="day-board-heading"><span>{entriesFor(anchor).length} стикеров</span><button className="text-button" onClick={() => openNew(anchor)}><Plus size={17} />На этот день</button></div>
          <div className="day-stickers">
            {entriesFor(anchor).map((entry, index) => <Sticker key={entry.id} entry={entry} index={index} onClick={() => { setEditing(entry); setEntryDialog(true); }} />)}
            {entriesFor(anchor).length === 0 && <button className="empty-day" onClick={() => openNew(anchor)}>День свободен. Наклеить первый стикер?</button>}
          </div>
        </section>}
        {view === 'week' && <section className="week-grid">
          {weekDays(anchor).map((day) => <div className={`week-column ${isoDate(day) === isoDate(new Date()) ? 'is-today' : ''}`} key={day.toISOString()}>
            <div className="column-heading"><button onClick={() => { setAnchor(day); setView('day'); }}>{day.toLocaleDateString('ru-RU', { weekday: 'short', day: 'numeric', month: 'short' })}</button><button className="small-add" aria-label="Добавить на день" onClick={() => openNew(day)}><Plus /></button></div>
            {entriesFor(day).map((entry, index) => <Sticker key={entry.id} entry={entry} index={index} onClick={() => { setEditing(entry); setEntryDialog(true); }} />)}
          </div>)}
        </section>}
        {view === 'month' && <section className="month-grid">
          {['Пн', 'Вт', 'Ср', 'Чт', 'Пт', 'Сб', 'Вс'].map((day) => <div className="weekday-label" key={day}>{day}</div>)}
          {monthDays(anchor).map((day) => <div className={`month-cell ${day.getMonth() !== anchor.getMonth() ? 'outside-month' : ''} ${isoDate(day) === isoDate(new Date()) ? 'is-today' : ''}`} key={day.toISOString()}>
            <div className="month-day-heading"><button onClick={() => { setAnchor(day); setView('day'); }}>{day.getDate()}</button><button className="small-add" aria-label="Добавить на день" onClick={() => openNew(day)}><Plus /></button></div>
            {entriesFor(day).map((entry, index) => <Sticker key={entry.id} entry={entry} index={index} onClick={() => { setEditing(entry); setEntryDialog(true); }} />)}
          </div>)}
        </section>}
      </main>
      {entryDialog && <EntryDialog key={editing?.id ?? `new-${dialogDate.toISOString()}`} familyId={family.id} entry={editing ?? undefined} initialDate={dialogDate}
        onClose={() => setEntryDialog(false)} onSave={saveEntry} onDelete={editing ? deleteEntry : undefined} />}
      {settingsOpen && <SettingsDialog family={family} onClose={() => setSettingsOpen(false)} onFamily={(updated) => {
        queryClient.setQueryData(['families'], { families: families.map((item) => item.id === updated.id ? updated : item) });
        setFamilyId(updated.id);
      }} />}
      {toast && <div className="toast" role="status">{toast}</div>}
    </div>
  );
}

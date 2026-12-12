import { useState } from 'react';
import { useForm } from 'react-hook-form';
import { z } from 'zod';
import { zodResolver } from '@hookform/resolvers/zod';
import { api } from '../lib/api';
import { isoDate } from '../lib/dates';
import type { Entry, EntryInput, Revision, MemberCalendar } from '../lib/types';
import { calendarLabel } from './CalendarFilters';
import { Dialog } from './Dialog';

const schema = z.object({
  title: z.string().trim().min(1, 'Введите название').max(160),
  notes: z.string().max(5000),
  entryDate: z.string().min(10),
  endDate: z.string(),
  calendarId: z.number(),
  startTime: z.string(),
});
type Fields = z.infer<typeof schema>;

type Props = {
  familyId: number;
  timezone: string;
  calendars: MemberCalendar[];
  defaultCalendarId: number;
  entry?: Entry;
  initialDate: Date;
  onClose: () => void;
  onSave: (input: EntryInput) => Promise<void>;
  onDelete?: (occurrence?: string) => Promise<void>;
};

export function EntryDialog({ familyId, timezone, calendars, defaultCalendarId, entry, initialDate, onClose, onSave, onDelete }: Props) {
  const [error, setError] = useState('');
  const [history, setHistory] = useState<Revision[] | null>(null);
  const { register, handleSubmit, watch, setValue, formState } = useForm<Fields>({
    resolver: zodResolver(schema),
    defaultValues: entry ? {
      calendarId: entry.calendarId, endDate: entry.endDate === entry.entryDate ? '' : entry.endDate,
      title: entry.title, notes: entry.notes, entryDate: entry.entryDate, startTime: entry.startTime,
    } : {
      calendarId: defaultCalendarId, endDate: '',
      title: '', notes: '', entryDate: isoDate(initialDate), startTime: '',
    },
  });
  const [single, setSingle] = useState(Boolean(entry?.seriesStart));
  const [repeat, setRepeat] = useState(entry?.repeat || 'none');
  const [until, setUntil] = useState(entry?.until || '');
  const [days, setDays] = useState<number[]>(entry?.weekdays || []);
  const [minutes, setMinutes] = useState<number | null>(entry?.remindMinutes ?? null);
  const preset = [0, 5, 15, 30, 60, 120, 1440, 10080];
  const [custom, setCustom] = useState(minutes !== null && !preset.includes(minutes));
  const calendarId = watch('calendarId');
  const selectedColor = calendars.find(c => c.id === calendarId)?.color;

  const submit = handleSubmit(async (fields) => {
    setError('');
    try {
      if (!single && repeat === 'weekly' && !days.length) {
        setError('Выберите дни недели');
        return;
      }
      await onSave({ ...fields, remindMinutes: minutes,
        occurrence: single ? entry?.entryDate : undefined,
        repeat: single ? 'none' : repeat,
        weekdays: !single && repeat === 'weekly' ? days : undefined,
        until: !single && repeat !== 'none' ? until : '', endDate: fields.endDate || fields.entryDate, version: entry?.version ?? 1 });
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : 'Не удалось сохранить');
    }
  });

  const loadHistory = async () => {
    if (!entry) return;
    const result = await api<{ revisions: Revision[] }>(`/api/families/${familyId}/entries/${entry.id}/history`);
    setHistory(result.revisions);
  };

  return (
    <Dialog title={entry ? 'Изменить стикер' : 'Новый стикер'} onClose={onClose}>
      <form onSubmit={submit} className="entry-form">
        {entry && <div className="entry-byline">
          <span>Автор · <strong>{entry.createdBy}</strong></span>
          {entry.version > 1 && <span>Последнее изменение · <strong>{entry.updatedBy}</strong></span>}
        </div>}
        {entry?.seriesStart && <label>Изменить или удалить<select value={single ? 'one' : 'all'} onChange={event => {
          const one = event.target.value === 'one';
          setSingle(one);
          const start = one ? entry.entryDate : entry.seriesStart!;
          const end = one ? entry.endDate : entry.seriesEnd!;
          setValue('entryDate', start);
          setValue('endDate', end === start ? '' : end);
        }}><option value="one">Только этот повтор</option><option value="all">Всю серию</option></select></label>}
        <label>Название<input autoFocus maxLength={160} {...register('title')} placeholder="Например, купить продукты" /></label>
        {formState.errors.title && <span className="field-error">{formState.errors.title.message}</span>}
        <div className="form-grid">
          <label>Начало<input type="date" {...register('entryDate')} required /></label>
          <label>До (включительно)<input type="date" min={watch('entryDate')} {...register('endDate')} /></label>
          <label>Календарь<select style={{ borderLeft: '8px solid ' + (selectedColor ?? 'transparent') }} {...register('calendarId', { valueAsNumber: true })}>
            {calendars.map(c => <option key={c.id} value={c.id}>{calendarLabel(c)}</option>)}
            {entry && !calendars.some(c => c.id === entry.calendarId) && <option value={entry.calendarId}>Календарь участника</option>}
          </select></label>
          <label>Время<input type="time" {...register('startTime')} /></label>
          {!single && <label>Повторять<select value={repeat} onChange={event => setRepeat(event.target.value)}>
            <option value="none">Не повторять</option><option value="daily">Каждый день</option>
            <option value="weekdays">По будням</option><option value="weekly">По дням недели</option>
            <option value="monthly">Каждый месяц</option><option value="yearly">Каждый год</option>
          </select></label>}
          {!single && repeat !== 'none' && <label>Последний повтор до<input type="date" min={watch('entryDate')} value={until} onChange={event => setUntil(event.target.value)} /></label>}
        </div>
        {!single && repeat === 'weekly' && <div className="repeat-days">{['Пн','Вт','Ср','Чт','Пт','Сб','Вс'].map((day,i) =>
          <button type="button" key={day} aria-pressed={days.includes(i+1)} onClick={() => setDays(days.includes(i+1) ? days.filter(d => d !== i+1) : [...days,i+1])}>{day}</button>)}</div>}
        <div className="reminder-box">
          <label className="inline-check"><input type="checkbox" checked={minutes !== null} onChange={event => { setCustom(false); setMinutes(event.target.checked ? 15 : null); }} />Напомнить в Telegram</label>
          {minutes !== null && <>
            <label>Когда напомнить<select value={custom ? 'custom' : minutes} onChange={event => {
              const other = event.target.value === 'custom';
              setCustom(other);
              if (!other) setMinutes(Number(event.target.value));
            }}>
              {preset.map((n,i) => <option key={n} value={n}>{['В момент начала','За 5 минут','За 15 минут','За 30 минут','За час','За 2 часа','За день','За неделю'][i]}</option>)}
              <option value="custom">Свой интервал</option>
            </select></label>
            {custom && <label>За сколько минут (0–10080)<input type="number" min={0} max={10080} required value={Number.isNaN(minutes) ? '' : minutes} onChange={event => setMinutes(event.target.valueAsNumber)} /></label>}
            <small>Отсчёт от {watch('startTime') || '09:00'} в первый день ({timezone}). Получатели — подключённые чаты семьи. Для личных календарей включите их в настройках чата.</small>
          </>}
        </div>
        <label>Заметка<textarea rows={3} maxLength={5000} {...register('notes')} /></label>
        {error && <div className="form-error" role="alert">{error}</div>}
        <div className="dialog-actions">
          {entry && onDelete && <button type="button" className="danger-button" onClick={async () => {
            if (!window.confirm(single ? 'Убрать этот повтор в корзину?' : entry.repeat && entry.repeat !== 'none' ? 'Переместить всю серию в корзину?' : 'Переместить в корзину?')) return;
            try { await onDelete(single ? entry.entryDate : undefined); } catch (reason) { setError(reason instanceof Error ? reason.message : 'Не удалось удалить'); }
          }}>Удалить</button>}
          <span className="action-spacer" />
          <button type="button" className="secondary-button" onClick={onClose}>Отмена</button>
          <button className="primary-button" disabled={formState.isSubmitting}>{formState.isSubmitting ? 'Сохраняем…' : 'Сохранить'}</button>
        </div>
      </form>
      {entry && <section className="history-section">
        <button className="text-button" onClick={loadHistory}>{history ? 'Обновить историю' : 'Показать историю изменений'}</button>
        {history && <div className="history-list">
          {history.map((revision) => <div key={revision.id}>
            <strong>{revision.actor}</strong> — {revision.action === 'create' ? 'создал(а)' : revision.action === 'restore' ? 'восстановил(а)' : revision.action === 'delete' ? 'удалил(а)' : 'изменил(а)'}
            <time>{new Date(revision.createdAt).toLocaleString('ru-RU')}</time>
          </div>)}
        </div>}
      </section>}
    </Dialog>
  );
}

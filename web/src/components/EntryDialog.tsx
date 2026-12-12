import { useState } from 'react';
import { useForm } from 'react-hook-form';
import { z } from 'zod';
import { zodResolver } from '@hookform/resolvers/zod';
import { api } from '../lib/api';
import { isoDate } from '../lib/dates';
import type { Entry, EntryInput, Revision, MemberCalendar } from '../lib/types';
import { calendarLabel } from './CalendarFilters';
import { Dialog } from './Dialog';

const colors = ['#fffcc4', '#ffcedb', '#aadcff', '#ffdbda', '#d8edc2', '#d9d1ef'];
const schema = z.object({
  title: z.string().trim().min(1, 'Введите название').max(160),
  notes: z.string().max(5000),
  entryDate: z.string().min(10),
  endDate: z.string(),
  calendarId: z.number(),
  startTime: z.string(),
  kind: z.enum(['task', 'event', 'reminder']),
  status: z.enum(['open', 'done']),
  color: z.string(),
});
type Fields = z.infer<typeof schema>;

type Props = {
  familyId: number;
  calendars: MemberCalendar[];
  defaultCalendarId: number;
  entry?: Entry;
  initialDate: Date;
  onClose: () => void;
  onSave: (input: EntryInput) => Promise<void>;
  onDelete?: () => Promise<void>;
};

export function EntryDialog({ familyId, calendars, defaultCalendarId, entry, initialDate, onClose, onSave, onDelete }: Props) {
  const [error, setError] = useState('');
  const [history, setHistory] = useState<Revision[] | null>(null);
  const { register, handleSubmit, watch, setValue, formState } = useForm<Fields>({
    resolver: zodResolver(schema),
    defaultValues: entry ? {
      calendarId: entry.calendarId, endDate: entry.endDate === entry.entryDate ? '' : entry.endDate,
      title: entry.title, notes: entry.notes, entryDate: entry.entryDate, startTime: entry.startTime,
      kind: entry.kind, status: entry.status, color: entry.color,
    } : {
      calendarId: defaultCalendarId, endDate: '',
      title: '', notes: '', entryDate: isoDate(initialDate), startTime: '', kind: 'task', status: 'open', color: colors[0],
    },
  });
  const selectedColor = watch('color');

  const submit = handleSubmit(async (fields) => {
    setError('');
    try {
      await onSave({ ...fields, endDate: fields.endDate || fields.entryDate, version: entry?.version ?? 1 });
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
        <label>Название<input autoFocus maxLength={160} {...register('title')} placeholder="Например, купить продукты" /></label>
        {formState.errors.title && <span className="field-error">{formState.errors.title.message}</span>}
        <div className="form-grid">
          <label>Начало<input type="date" {...register('entryDate')} required /></label>
          <label>До (включительно)<input type="date" min={watch('entryDate')} {...register('endDate')} /></label>
          <label>Календарь<select {...register('calendarId', { valueAsNumber: true })}>
            {calendars.map(c => <option key={c.id} value={c.id}>{calendarLabel(c)}</option>)}
            {entry && !calendars.some(c => c.id === entry.calendarId) && <option value={entry.calendarId}>Календарь участника</option>}
          </select></label>
          <label>Время<input type="time" {...register('startTime')} /></label>
          <label>Тип<select {...register('kind')}><option value="task">Дело</option><option value="event">Событие</option><option value="reminder">Напоминание</option></select></label>
          <label>Статус<select {...register('status')}><option value="open">В работе</option><option value="done">Выполнено</option></select></label>
        </div>
        <label>Заметка<textarea rows={3} maxLength={5000} {...register('notes')} /></label>
        <fieldset className="color-picker"><legend>Цвет стикера</legend>
          {colors.map((color) => <button type="button" key={color} aria-label={`Цвет ${color}`} className={selectedColor === color ? 'selected' : ''} style={{ background: color }} onClick={() => setValue('color', color)} />)}
        </fieldset>
        {error && <div className="form-error" role="alert">{error}</div>}
        <div className="dialog-actions">
          {entry && onDelete && <button type="button" className="danger-button" onClick={async () => {
            if (!window.confirm('Удалить этот стикер? История изменений сохранится.')) return;
            try { await onDelete(); } catch (reason) { setError(reason instanceof Error ? reason.message : 'Не удалось удалить'); }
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
            <strong>{revision.actor}</strong> — {revision.action === 'create' ? 'создал(а)' : revision.action === 'delete' ? 'удалил(а)' : 'изменил(а)'}
            <time>{new Date(revision.createdAt).toLocaleString('ru-RU')}</time>
          </div>)}
        </div>}
      </section>}
    </Dialog>
  );
}

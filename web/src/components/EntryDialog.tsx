import { useState } from 'react';
import { useForm } from 'react-hook-form';
import { z } from 'zod';
import { zodResolver } from '@hookform/resolvers/zod';
import { api } from '../lib/api';
import { isoDate } from '../lib/dates';
import type { Entry, EntryInput, Revision } from '../lib/types';
import { Dialog } from './Dialog';

const colors = ['#fffcc4', '#ffcedb', '#aadcff', '#ffdbda', '#d8edc2', '#d9d1ef'];
const schema = z.object({
  title: z.string().trim().min(1, 'Введите название').max(160),
  notes: z.string().max(5000),
  entryDate: z.string().min(10),
  startTime: z.string(),
  kind: z.enum(['task', 'event', 'reminder']),
  status: z.enum(['open', 'done']),
  color: z.string(),
});
type Fields = z.infer<typeof schema>;

type Props = {
  familyId: number;
  entry?: Entry;
  initialDate: Date;
  onClose: () => void;
  onSave: (input: EntryInput) => Promise<void>;
  onDelete?: () => Promise<void>;
};

export function EntryDialog({ familyId, entry, initialDate, onClose, onSave, onDelete }: Props) {
  const [error, setError] = useState('');
  const [history, setHistory] = useState<Revision[] | null>(null);
  const { register, handleSubmit, watch, setValue, formState } = useForm<Fields>({
    resolver: zodResolver(schema),
    defaultValues: entry ? {
      title: entry.title, notes: entry.notes, entryDate: entry.entryDate, startTime: entry.startTime,
      kind: entry.kind, status: entry.status, color: entry.color,
    } : {
      title: '', notes: '', entryDate: isoDate(initialDate), startTime: '', kind: 'task', status: 'open', color: colors[0],
    },
  });
  const selectedColor = watch('color');

  const submit = handleSubmit(async (fields) => {
    setError('');
    try {
      await onSave({ ...fields, version: entry?.version ?? 1 });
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
        <label>Название<input autoFocus maxLength={160} {...register('title')} placeholder="Например, купить продукты" /></label>
        {formState.errors.title && <span className="field-error">{formState.errors.title.message}</span>}
        <div className="form-grid">
          <label>День<input type="date" {...register('entryDate')} required /></label>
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

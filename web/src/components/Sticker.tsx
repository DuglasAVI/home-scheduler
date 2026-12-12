import type { CSSProperties } from 'react';
import { Bell, Repeat, Clock3, GripVertical } from 'lucide-react';
import type { Entry } from '../lib/types';

export function Sticker({ entry, index, onClick, calendarName, drag }: { entry: Entry; drag?: React.ButtonHTMLAttributes<HTMLButtonElement>; calendarName?: string; index: number; onClick: () => void }) {
  const style = {
    '--sticker-color': entry.color,
    '--sticker-turn': `${((index % 5) - 2) * 0.45}deg`,
  } as CSSProperties;
  return (
    <button {...drag} className="sticker" style={style} onClick={drag?.onClick ?? onClick} aria-label={`Изменить: ${entry.title}, автор ${entry.createdBy}`}>
      <span className="tape" aria-hidden="true" />
      {drag && <GripVertical className="drag-grip" size={18} aria-label="Перенести" />}
      <span className="sticker-meta">
        {entry.startTime ? <><Clock3 size={13} />{entry.startTime}</> : 'Весь день'}
        {entry.remindMinutes != null && <Bell size={14} aria-label="Напоминание" />}
        {entry.seriesStart && <Repeat size={14} aria-label="Повтор" />}
      </span>
      {calendarName && <span className="sticker-calendar">{calendarName}</span>}
      {entry.endDate > entry.entryDate && <span className="sticker-dates">{entry.entryDate.split('-').reverse().join('.')} — {entry.endDate.split('-').reverse().join('.')}</span>}
      <strong>{entry.title}</strong>
      {entry.notes && <span className="sticker-notes">{entry.notes}</span>}
      <span className="sticker-author" title={entry.createdBy}><span>Автор · </span>{entry.createdBy}</span>
      {entry.updatedBy !== entry.createdBy && <span className="sticker-editor">Изменил(а): {entry.updatedBy}</span>}
    </button>
  );
}

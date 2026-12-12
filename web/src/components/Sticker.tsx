import type { CSSProperties } from 'react';
import { Bell, Check, Clock3 } from 'lucide-react';
import type { Entry } from '../lib/types';

export function Sticker({ entry, index, onClick, calendarName }: { entry: Entry; calendarName?: string; index: number; onClick: () => void }) {
  const style = {
    '--sticker-color': entry.color,
    '--sticker-turn': `${((index % 5) - 2) * 0.45}deg`,
  } as CSSProperties;
  return (
    <button className={`sticker ${entry.status === 'done' ? 'is-done' : ''}`} style={style} onClick={onClick} aria-label={`Изменить: ${entry.title}, автор ${entry.createdBy}`}>
      <span className="tape" aria-hidden="true" />
      <span className="sticker-meta">
        {entry.startTime ? <><Clock3 size={13} />{entry.startTime}</> : <><Bell size={13} />{entry.kind === 'reminder' ? 'Напоминание' : 'Весь день'}</>}
        {entry.status === 'done' && <Check size={15} aria-label="Выполнено" />}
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

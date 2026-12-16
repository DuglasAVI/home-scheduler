import { GripVertical, Plus } from 'lucide-react';
import { isoDate } from '../lib/dates';
import type { Entry } from '../lib/types';
import { Sticker } from './Sticker';

type Props = {
  days: Date[];
  month?: number;
  today: string;
  entries: Entry[];
  calendarName: (entry: Entry) => string | undefined;
  onDay: (day: Date) => void;
  onAdd: (day: Date) => void;
  onMove: (entry: Entry, day: string, copy: boolean) => void;
  onEdit: (entry: Entry) => void;
};

export function CalendarWeek({ days, month, today, entries, calendarName, onDay, onAdd, onEdit, onMove }: Props) {
  function drag(entry: Entry, open: () => void): React.ButtonHTMLAttributes<HTMLButtonElement> {
    let moved = false;
    return {
      onPointerDown(event) {
        if (event.button !== 0 || !event.isPrimary) return;
        const grip = (event.target as Element).closest('.drag-grip');
        if (event.pointerType === 'touch' && !grip) return;
        const source = event.currentTarget;
        const x = event.clientX, y = event.clientY;
        let target: HTMLElement | null = null;
        moved = false;
        function move(e: PointerEvent) {
          if (e.pointerId !== event.pointerId) return;
          if (!moved && Math.hypot(e.clientX - x, e.clientY - y) < 7) return;
          moved = true;
          source.classList.add('moving');
          target?.classList.remove('drop-date', 'copy-date');
          target = document.elementFromPoint(e.clientX, e.clientY)?.closest<HTMLElement>('[data-day]') ?? null;
          target?.classList.add('drop-date');
          target?.classList.toggle('copy-date', e.ctrlKey);
          if (e.clientY < 48 || e.clientY > window.innerHeight - 48) window.scrollBy(0, e.clientY < 48 ? -16 : 16);
        }
        function end(e: PointerEvent) {
          if (e.pointerId !== event.pointerId) return;
          window.removeEventListener('pointermove', move);
          window.removeEventListener('pointerup', end);
          window.removeEventListener('pointercancel', end);
          source.classList.remove('moving');
          target?.classList.remove('drop-date', 'copy-date');
          if (e.type === 'pointerup' && moved && target?.dataset.day) onMove(entry, target.dataset.day, e.ctrlKey);
        }
        window.addEventListener('pointermove', move);
        window.addEventListener('pointerup', end);
        window.addEventListener('pointercancel', end);
      },
      onClick(e) {
        if (!moved || !e.detail) open();
        moved = false;
      },
    };
  }
  const compact = month !== undefined;
  const dates = days.map(isoDate);
  const spans = entries.filter(e => e.endDate > e.entryDate && e.entryDate <= dates[6] && e.endDate >= dates[0]);
  const heading = (day: Date) => <div className={compact ? 'month-day-heading' : 'column-heading'}>
    <button onClick={() => onDay(day)}>{compact ? day.getDate() : day.toLocaleDateString('ru-RU', { weekday: 'short', day: 'numeric', month: 'short' })}</button>
    <button className="small-add" aria-label="Добавить на день" onClick={() => onAdd(day)}><Plus /></button>
  </div>;
  const cellClass = (i: number) => [
    compact ? 'month-cell' : 'week-column',
    dates[i] === today ? 'is-today' : '',
    compact && days[i].getMonth() !== month ? 'outside-month' : '',
  ].join(' ');
  return <div className={compact ? 'month-week' : 'week-grid'}>
    {days.map((day, i) => <div key={dates[i]} data-day={dates[i]} className={cellClass(i) + ' date-cell'}>{heading(day)}</div>)}
    {spans.length > 0 && <div className="range-grid">
      {!compact && days.map((day, i) => <span className="range-day" key={dates[i]}>{day.toLocaleDateString('ru-RU', { weekday: 'short' })} {day.getDate()}</span>)}
      {spans.map(entry => {
        const first = entry.entryDate < dates[0] ? 0 : dates.indexOf(entry.entryDate);
        const last = entry.endDate > dates[6] ? 6 : dates.indexOf(entry.endDate);
        const label = calendarName(entry);
        return <button key={entry.id + entry.entryDate} className="range-sticker" {...drag(entry, () => onEdit(entry))}
          style={{ gridColumn: (first + 1) + ' / ' + (last + 2), backgroundColor: entry.color }}
          title={entry.title + ' · ' + entry.entryDate + ' — ' + entry.endDate}
          >
          <GripVertical className="drag-grip" size={18} aria-label="Перенести" />
          <strong>{entry.entryDate < dates[0] && '← '}{entry.title}{entry.endDate > dates[6] && ' →'}</strong>
          <span>{entry.remindMinutes != null && '🔔 '}{entry.startTime && entry.startTime + ' · '}{entry.createdBy}{label && ' · ' + label}</span>
        </button>;
      })}
    </div>}
    {days.map((day, i) => <div key={'body' + dates[i]} data-day={dates[i]} className={cellClass(i) + ' entries-cell'}>
      {!compact && heading(day)}
      {entries.filter(e => e.entryDate === dates[i] && e.endDate === dates[i]).map((entry, index) =>
        <Sticker key={entry.id + entry.entryDate} drag={drag(entry, () => onEdit(entry))} entry={entry} calendarName={calendarName(entry)} index={index} onClick={() => onEdit(entry)} />)}
    </div>)}
  </div>;
}

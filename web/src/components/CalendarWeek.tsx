import { Plus } from 'lucide-react';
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
  onEdit: (entry: Entry) => void;
};

export function CalendarWeek({ days, month, today, entries, calendarName, onDay, onAdd, onEdit }: Props) {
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
    {days.map((day, i) => <div key={dates[i]} className={cellClass(i) + ' date-cell'}>{heading(day)}</div>)}
    {spans.length > 0 && <div className="range-grid">
      {!compact && days.map((day, i) => <span className="range-day" key={dates[i]}>{day.toLocaleDateString('ru-RU', { weekday: 'short' })} {day.getDate()}</span>)}
      {spans.map(entry => {
        const first = entry.entryDate < dates[0] ? 0 : dates.indexOf(entry.entryDate);
        const last = entry.endDate > dates[6] ? 6 : dates.indexOf(entry.endDate);
        const label = calendarName(entry);
        return <button key={entry.id} className={'range-sticker' + (entry.status === 'done' ? ' is-done' : '')}
          style={{ gridColumn: (first + 1) + ' / ' + (last + 2), backgroundColor: entry.color }}
          title={entry.title + ' · ' + entry.entryDate + ' — ' + entry.endDate}
          onClick={() => onEdit(entry)}>
          <strong>{entry.entryDate < dates[0] && '← '}{entry.title}{entry.endDate > dates[6] && ' →'}</strong>
          <span>{entry.startTime && entry.startTime + ' · '}{entry.createdBy}{label && ' · ' + label}</span>
        </button>;
      })}
    </div>}
    {days.map((day, i) => <div key={'body' + dates[i]} className={cellClass(i) + ' entries-cell'}>
      {!compact && heading(day)}
      {entries.filter(e => e.entryDate === dates[i] && e.endDate === dates[i]).map((entry, index) =>
        <Sticker key={entry.id} entry={entry} calendarName={calendarName(entry)} index={index} onClick={() => onEdit(entry)} />)}
    </div>)}
  </div>;
}

import { useId, useRef, useState } from 'react';
import { addMonths, isValid, parseISO } from 'date-fns';
import { CalendarDays, ChevronLeft, ChevronRight } from 'lucide-react';
import { isoDate, monthDays, viewTitle } from '../lib/dates';

type Props = {
  label: string;
  pickerLabel: string;
  value: string;
  onChange: (day: string) => void;
  min?: string;
  required?: boolean;
};

export function validDate(value: string) {
  return /^\d{4}-\d{2}-\d{2}$/.test(value) && !value.startsWith('0000') && isValid(parseISO(value));
}

export function DateField({ label, pickerLabel, value, onChange, min = '', required }: Props) {
  const id = useId();
  const trigger = useRef<HTMLButtonElement>(null);
  const [month, setMonth] = useState<Date>();
  const hasMin = validDate(min);
  const close = () => { setMonth(undefined); trigger.current?.focus(); };
  const open = () => {
    const start = validDate(value) ? value : min;
    setMonth(validDate(start) ? parseISO(start) : new Date());
  };
  return <div className="date-field" onBlur={event => {
    if (event.relatedTarget && !event.currentTarget.contains(event.relatedTarget)) setMonth(undefined);
  }} onKeyDown={event => {
    if (month && event.key === 'Escape') { event.preventDefault(); close(); }
  }}>
    <label htmlFor={id}>{label}</label>
    <div className="date-control">
      <input id={id} autoComplete="off" placeholder="ГГГГ-ММ-ДД" value={value} required={required}
        onChange={event => onChange(event.target.value)} onKeyDown={event => {
          if (event.key === 'ArrowDown') { event.preventDefault(); open(); }
        }} />
      <button ref={trigger} type="button" className="icon-button" aria-label={pickerLabel}
        aria-expanded={!!month} onClick={() => month ? close() : open()}><CalendarDays size={20}/></button>
    </div>
    {month && <div className="date-panel">
      <div className="date-nav">
        <button type="button" className="icon-button" aria-label="Предыдущий месяц" onClick={() => setMonth(addMonths(month, -1))}><ChevronLeft/></button>
        <strong aria-live="polite">{viewTitle(month, 'month')}</strong>
        <button type="button" className="icon-button" aria-label="Следующий месяц" onClick={() => setMonth(addMonths(month, 1))}><ChevronRight/></button>
      </div>
      <div className="date-weekdays">{['Пн','Вт','Ср','Чт','Пт','Сб','Вс'].map(d => <span key={d}>{d}</span>)}</div>
      <div className="date-days">{monthDays(month).map(day => {
        const date = isoDate(day);
        return <button key={date} type="button" data-date={date} disabled={hasMin && date < min}
          aria-label={viewTitle(day, 'day')} aria-pressed={date === value}
          className={month.getMonth() === day.getMonth() ? '' : 'adjacent'}
          onClick={() => { onChange(date); close(); }}>{day.getDate()}</button>;
      })}</div>
      {!required && <button className="text-button" type="button" onClick={() => { onChange(''); close(); }}>Очистить</button>}
    </div>}
  </div>;
}

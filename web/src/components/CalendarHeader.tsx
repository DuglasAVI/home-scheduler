import { ShoppingCart, CalendarDays, ChevronLeft, ChevronRight, Plus, Settings, LogOut } from 'lucide-react';
import { moveAnchor, viewTitle } from '../lib/dates';
import type { Family, User, View } from '../lib/types';

type Props = {
  families: Family[];
  family: Family;
  user: User;
  anchor: Date;
  view: View;
  shopping: boolean;
  onShopping: () => void;
  onFamily: (id: number) => void;
  onAnchor: (date: Date | null) => void;
  onView: (view: View) => void;
  onAdd: () => void;
  onSettings: () => void;
  onLogout: () => void;
};

export function CalendarHeader(props: Props) {
  return (
    <header className="calendar-header">
      <div className="topline">
        <div className="wordmark"><CalendarDays aria-hidden="true" /><span>Домашний холодильник</span></div>
        <div className="account-actions">
          {props.families.length > 1 && (
            <select aria-label="Семья" value={props.family.id} onChange={(event) => props.onFamily(Number(event.target.value))}>
              {props.families.map((family) => <option key={family.id} value={family.id}>{family.name}</option>)}
            </select>
          )}
          <span className="username">{props.user.username}</span>
          <button className="icon-button" title="Настройки" aria-label="Настройки" onClick={props.onSettings}><Settings /></button>
          <button className="icon-button" title="Выйти" aria-label="Выйти" onClick={props.onLogout}><LogOut /></button>
        </div>
      </div>
      <div className="calendar-toolbar">
        {props.shopping ? <h1 className="shopping-heading"><ShoppingCart />Покупки</h1> : <div className="date-navigation">
          <button className="icon-button" aria-label="Назад" onClick={() => props.onAnchor(moveAnchor(props.anchor, props.view, -1))}><ChevronLeft /></button>
          <button className="today-button" onClick={() => props.onAnchor(null)}>Сегодня</button>
          <button className="icon-button" aria-label="Вперёд" onClick={() => props.onAnchor(moveAnchor(props.anchor, props.view, 1))}><ChevronRight /></button>
          <h1>{viewTitle(props.anchor, props.view)}</h1>
        </div>}
        <div className="view-actions">
          <div className="view-switch" aria-label="Раздел">
            {(['day', 'week', 'month'] as View[]).map((view) => (
              <button key={view} className={!props.shopping && props.view === view ? 'active' : ''} onClick={() => props.onView(view)}>
                {view === 'day' ? 'День' : view === 'week' ? 'Неделя' : 'Месяц'}
              </button>
            ))}
            <button className={props.shopping ? "active" : ""} onClick={props.onShopping}>Покупки</button>
          </div>
          {!props.shopping && <button className="primary-button add-button" onClick={props.onAdd}><Plus size={19} />Добавить</button>}
        </div>
      </div>
    </header>
  );
}

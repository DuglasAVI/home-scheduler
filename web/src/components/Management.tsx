import { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { api, jsonOptions } from '../lib/api';
import type { Family, MemberCalendar } from '../lib/types';
import { calendarLabel } from './CalendarFilters';

type Member = { userId: number; username: string; role: string };

export function Management({ family, userId, calendars }: { family: Family; userId: number; calendars: MemberCalendar[] }) {
  const base = '/api/families/' + family.id;
  const client = useQueryClient();
  const members = useQuery({ queryKey: ['members', family.id], queryFn: () => api<{ members: Member[] }>(base + '/members') });
  const health = useQuery({ queryKey: ['health'], queryFn: () => api<{database: boolean; worker: boolean; telegram: boolean}>('/healthz'), refetchInterval: 30000 });
  const [error, setError] = useState('');
  const [passwordMessage, setPasswordMessage] = useState('');
  const owner = members.data?.members.some(m => m.userId === userId && m.role === 'owner');
  async function change(path: string, values: object) {
    setError('');
    try {
      await api(base + path, jsonOptions('PATCH', values));
      await Promise.all(['members','entries','browse','calendars','families'].map(k => client.invalidateQueries({queryKey: [k]})));
    } catch (reason) { setError(reason instanceof Error ? reason.message : 'Изменение не сохранено'); }
  }
  return <>
    <section>
      <h3>Участники семьи</h3>
      {members.isError && <p>Не удалось загрузить участников</p>}
      {members.data?.members.map(m => <div className="manage-row" key={m.userId}>
        <strong>{m.username}{m.userId === userId && ' (вы)'}</strong>
        {owner && m.userId !== userId ? <>
          <select aria-label={'Роль ' + m.username} value={m.role} onChange={event => {
            if (window.confirm('Изменить права участника ' + m.username + '?')) change('/members/' + m.userId, {role: event.target.value});
          }}><option value="owner">Владелец</option><option value="member">Участник</option></select>
          <button type="button" className="danger-button" onClick={() => {
            if (window.confirm('Исключить ' + m.username + '? Личные календари перейдут в архив. Неиспользованные приглашения станут недействительными.')) change('/members/' + m.userId, {role: 'remove'});
          }}>Исключить</button>
        </> : <span>{m.role === 'owner' ? 'Владелец' : 'Участник'}</span>}
      </div>)}
      {error && <p className="form-error" role="alert">{error}</p>}
    </section>
    <section>
      <h3>Личные календари</h3>
      <small>Архив и удалённые календари скрыты с доски и не отправляют напоминания. Их можно вернуть вместе с записями.</small>
      {calendars.filter(c => c.id && (owner || c.ownerId === userId)).map(c => {
        const path = '/calendars/' + c.id;
        return <div key={c.id} className="manage-row">
          <strong>{calendarLabel(c)}{c.state === 'archived' ? ' · архив' : c.state === 'deleted' ? ' · удалён' : ''}</strong>
          <button className="text-button" onClick={() => {
            const name = window.prompt('Название календаря', c.name)?.trim();
            if (name && name !== c.name) change(path, {name});
          }}>Переименовать</button>
          <button className="text-button" onClick={() => change(path, {state: c.state === 'active' ? 'archived' : 'active'})}>
            {c.state === 'active' ? 'В архив' : 'Вернуть'}
          </button>
          {c.state !== 'deleted' && <button className="danger-button" onClick={() => {
            if (window.confirm('Удалить календарь «' + c.name + '» со всеми записями? Его можно восстановить здесь.')) change(path, {state: 'deleted'});
          }}>Удалить</button>}
        </div>;
      })}
    </section>
    <section>
      <h3>Смена пароля</h3>
      <form className="entry-form" onSubmit={async event => {
        event.preventDefault();
        const form = event.currentTarget;
        const data = new FormData(form);
        if (data.get('next') !== data.get('confirm')) { setPasswordMessage('Пароли не совпадают'); return; }
        try {
          await api('/api/password', jsonOptions('POST', { current: data.get('current'), next: data.get('next') }));
          form.reset();
          setPasswordMessage('Пароль изменён. Другие сеансы завершены.');
        } catch (reason) { setPasswordMessage(reason instanceof Error ? reason.message : 'Ошибка'); }
      }}>
        <label>Текущий пароль<input type="password" autoComplete="current-password" name="current" required /></label>
        <label>Новый пароль<input type="password" autoComplete="new-password" name="next" required minLength={8} /></label>
        <label>Повторите пароль<input type="password" autoComplete="new-password" name="confirm" required /></label>
        <button className="secondary-button">Сменить пароль</button>
        {passwordMessage && <span role="status">{passwordMessage}</span>}
      </form>
    </section>
    <section><h3>Состояние сервисов</h3>
      {health.isLoading ? 'Проверяем…' : health.isError ? 'Ошибка проверки сервера или базы данных' :
        <p>PostgreSQL подключён · {health.data?.worker ? 'Планировщик активен' : 'Планировщик выключен или не отвечает'} · {health.data?.telegram ? 'Telegram отвечает' : 'Нет связи с Telegram'}</p>}
    </section>
  </>;
}

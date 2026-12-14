import { HomeSettings } from './Shopping';
import { DictationSettings } from './DictationSettings';
import { ServiceInvite } from './ServiceInvite';
import { useEffect, useState } from 'react';
import { api, jsonOptions } from '../lib/api';
import type { Family, MemberCalendar, TelegramSettings } from '../lib/types';
import { CalendarColor } from './CalendarColor';
import { Management } from './Management';
import { Dialog } from './Dialog';

export function SettingsDialog({ family, userId, calendars, onClose, onFamily }: { family: Family; userId: number; calendars: MemberCalendar[]; onClose: () => void; onFamily: (family: Family) => void }) {
  const [name, setName] = useState(family.name);
  const [timezone, setTimezone] = useState(family.timezone);
  const [color, setColor] = useState(family.color);
  const [background, setBackground] = useState(family.background);
  const [invite, setInvite] = useState('');
  const [connectCode, setConnectCode] = useState('');
  const [chats, setChats] = useState<TelegramSettings[]>([]);
  const [message, setMessage] = useState('');
  const [error, setError] = useState('');

  const loadChats = async () => {
    const result = await api<{ chats: TelegramSettings[] }>(`/api/families/${family.id}/telegram`);
    setChats(result.chats);
    setError('');
  };
  useEffect(() => { loadChats().catch((reason) => setError(reason.message)); }, [family.id]);

  const saveFamily = async (event: React.FormEvent) => {
    event.preventDefault();
    setError('');
    try {
      const result = await api<{ family: Family }>(`/api/families/${family.id}`, jsonOptions('PATCH', { name, timezone, background, color }));
      onFamily(result.family);
      setMessage('Оформление сохранено');
    } catch (reason) { setError(reason instanceof Error ? reason.message : 'Не удалось сохранить'); }
  };

  const createInvite = async () => {
    const result = await api<{ code: string }>(`/api/families/${family.id}/invites`, jsonOptions('POST', {}));
    setInvite(result.code);
  };

  const createConnectCode = async () => {
    const result = await api<{ code: string }>(`/api/families/${family.id}/telegram/connect-code`, jsonOptions('POST', {}));
    setConnectCode(result.code);
  };

  const saveChat = async (chat: TelegramSettings) => {
    setError('');
    try {
      await api(`/api/families/${family.id}/telegram/${chat.id}`, jsonOptions('PUT', chat));
      setMessage('Расписание Telegram сохранено');
    } catch (reason) { setError(reason instanceof Error ? reason.message : 'Не удалось сохранить'); }
  };

  return (
    <Dialog title="Настройки семьи" onClose={onClose} wide>
      <div className="settings-layout">
        <section>
          <h3>Холодильник</h3>
          <form onSubmit={saveFamily} className="entry-form">
            <label>Название<input value={name} onChange={(event) => setName(event.target.value)} maxLength={80} required /></label>
            <label>Часовой пояс<input value={timezone} onChange={(event) => setTimezone(event.target.value)} placeholder="Europe/Moscow" required /></label>
            <label>Фон<select value={background} onChange={(event) => setBackground(event.target.value)}>
              <option value="metal">Светлый металл</option><option value="cream">Тёплая бумага</option><option value="sage">Тёмный зелёный</option>
            </select></label>
            <CalendarColor label="Цвет карточек семейного календаря" value={color} onChange={setColor} />
            <button className="primary-button">Сохранить оформление</button>
          </form>
        </section>
        <section>
          <h3>Пригласить в семью</h3>
          <p>Для тех, у кого уже есть аккаунт. Одноразовый код семьи действует 7 дней.</p>
          <button className="secondary-button" onClick={() => createInvite().catch(reason => setError(reason.message))}>Создать код семьи</button>
          {invite && <div className="secret-code"><span>Код семьи</span><output>{invite}</output></div>}
        </section>
        <ServiceInvite />
        <HomeSettings key={family.id} familyId={family.id} userId={userId} />
        <Management family={family} userId={userId} calendars={calendars} />
        <DictationSettings key={family.id} family={family} />
        <section className="telegram-settings">
          <h3>Telegram</h3>
          <ol className="connect-steps">
            <li>Добавьте общего бота календаря в семейный чат.</li>
            <li>Создайте код. Администратор группы должен отправить команду <code>/connect КОД</code>.</li>
            <li>Проверьте привязку через /status и обновите список чатов. Для смены семьи используйте /disconnect.</li>
          </ol>
          <button className="secondary-button" onClick={() => createConnectCode().catch(reason => setError(reason.message))}>Создать код подключения</button>
          <button className="text-button refresh-chats" onClick={() => loadChats().catch(reason => setError(reason.message))}>Обновить список чатов</button>
          {connectCode && <div className="secret-code"><span>Действует 15 минут</span><output>/connect {connectCode}</output></div>}
          {chats.map((chat, index) => <div className="chat-config" key={chat.id}>
            <h4>{chat.title || `Семейный чат ${index + 1}`}</h4>
            <label className="check-label"><input type="checkbox" checked={chat.dailyEnabled} onChange={(event) => setChats(chats.map((item) => item.id === chat.id ? { ...item, dailyEnabled: event.target.checked } : item))} />Дела на сегодня, ежедневно</label>
            <label>Время<input type="time" value={chat.dailyTime} onChange={(event) => setChats(chats.map((item) => item.id === chat.id ? { ...item, dailyTime: event.target.value } : item))} /></label>
            <label className="check-label"><input type="checkbox" checked={chat.weeklyEnabled} onChange={(event) => setChats(chats.map((item) => item.id === chat.id ? { ...item, weeklyEnabled: event.target.checked } : item))} />Дела на неделю, по понедельникам</label>
            <label>Время<input type="time" value={chat.weeklyTime} onChange={(event) => setChats(chats.map((item) => item.id === chat.id ? { ...item, weeklyTime: event.target.value } : item))} /></label>
            <label>Часовой пояс<input value={chat.timezone} onChange={(event) => setChats(chats.map((item) => item.id === chat.id ? { ...item, timezone: event.target.value } : item))} /></label>
            <label className="check-label"><input type="checkbox" checked={chat.includePersonal} onChange={(event) => setChats(chats.map(item => item.id === chat.id ? { ...item, includePersonal: event.target.checked } : item))} />Включать личные календари всех участников</label>
            <label className="check-label"><input type="checkbox" checked={chat.skipEmpty} onChange={(event) => setChats(chats.map((item) => item.id === chat.id ? { ...item, skipEmpty: event.target.checked } : item))} />Не отправлять сообщение, если дел нет</label>
            <button className="secondary-button" onClick={() => saveChat(chat)}>Сохранить расписание</button>
          </div>)}
        </section>
        {message && <p className="success-message" role="status">{message}</p>}
        {error && <p className="form-error" role="alert">{error}</p>}
      </div>
    </Dialog>
  );
}

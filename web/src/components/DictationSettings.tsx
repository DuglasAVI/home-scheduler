import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { api, jsonOptions } from '../lib/api';
import type { Family } from '../lib/types';

export function DictationSettings({ family }: { family: Family }) {
  const path = '/api/families/' + family.id + '/dictation';
  const [code, setCode] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [copied, setCopied] = useState(false);
  const { data, isError, refetch } = useQuery({
    queryKey: ['dictation', family.id],
    queryFn: () => api<{ familyId: number }>(path),
    refetchInterval: code ? 4000 : false,
  });
  const linked = Boolean(data?.familyId);
  async function change(disconnect: boolean) {
    setError('');
    setBusy(true);
    setCopied(false);
    try {
      if (disconnect) {
        await api(path, { method: 'DELETE' });
        setCode('');
        await refetch();
      } else {
        const result = await api<{ code: string }>(path, jsonOptions('POST', {}));
        setCode(result.code);
      }
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Не удалось изменить привязку');
    } finally { setBusy(false); }
  }
  return <section>
    <h3>Диктовка в Telegram</h3>
    <p>Отправьте боту в личный чат текст или голосовое сообщение до 30 секунд. Простые текстовые команды бот разбирает сам. Голос и неоднозначный текст обрабатывает Яндекс. При указании календаря сервис может получить названия ваших активных личных календарей. Бот сохранит изменения после подтверждения.</p>
    {isError && <p role="alert">Не удалось проверить подключение</p>}
    {data && (linked ? <>
      <p role="status">{data.familyId === family.id ? 'Подключено для семьи «' + family.name + '».' : 'Подключена другая семья. Чтобы сменить её, отключите диктовку и привяжите заново.'}</p>
      <button type="button" className="text-button" disabled={busy} onClick={() => change(true)}>Отключить диктовку</button>
    </> : <>
      <button type="button" className="secondary-button" disabled={busy} onClick={() => change(false)}>{code ? 'Обновить код диктовки' : 'Подключить диктовку'}</button>
      {code && <div className="secret-code">
        <span>Отправьте команду боту в личку в течение 15 минут. Не пересылайте код другим людям.</span>
        <output>/link {code}</output>
        <button type="button" className="secondary-button" onClick={async () => {
          try { await navigator.clipboard.writeText('/link ' + code); setCopied(true); }
          catch { setError('Скопируйте команду вручную.'); }
        }}>{copied ? 'Скопировано' : 'Скопировать команду'}</button>
        <button type="button" className="text-button" disabled={busy} onClick={() => change(true)}>Отозвать код</button>
      </div>}
    </>)}
    {error && <p className="form-error" role="alert">{error}</p>}
  </section>;
}

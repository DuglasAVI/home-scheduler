import { ServiceInvite } from './ServiceInvite';
import { useState } from 'react';
import { api, jsonOptions } from '../lib/api';
import type { Family } from '../lib/types';

export function FamilyOnboarding({ onReady }: { onReady: (family: Family) => void }) {
  const [mode, setMode] = useState<'create' | 'join'>('create');
  const [name, setName] = useState('Наша семья');
  const [code, setCode] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);

  const submit = async (event: React.FormEvent) => {
    event.preventDefault();
    setBusy(true);
    setError('');
    try {
      const result = mode === 'create'
        ? await api<{ family: Family }>('/api/families', jsonOptions('POST', { name, timezone: Intl.DateTimeFormat().resolvedOptions().timeZone || 'Europe/Moscow' }))
        : await api<{ family: Family }>('/api/families/join', jsonOptions('POST', { code }));
      onReady(result.family);
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : 'Проверьте введённые данные');
    } finally {
      setBusy(false);
    }
  };

  return (
    <main className="auth-page">
      <section className="auth-note">
        <p className="brand-kicker">Первый шаг</p>
        <h1>Где будет ваш холодильник?</h1>
        <div className="mode-switch">
          <button className={mode === 'create' ? 'active' : ''} onClick={() => setMode('create')}>Создать семью</button>
          <button className={mode === 'join' ? 'active' : ''} onClick={() => setMode('join')}>Есть код семьи</button>
        </div>
        <form onSubmit={submit} className="line-form">
          {mode === 'create' ? (
            <label>Название семьи<input value={name} onChange={(event) => setName(event.target.value)} minLength={1} maxLength={80} required /></label>
          ) : (
            <label>Код семьи<input value={code} onChange={(event) => setCode(event.target.value.toUpperCase())} minLength={8} maxLength={32} required /></label>
          )}
          {error && <div className="form-error" role="alert">{error}</div>}
          <button className="primary-button" disabled={busy}>{busy ? 'Сохраняем…' : mode === 'create' ? 'Создать' : 'Вступить'}</button>
        </form>
        <ServiceInvite />
      </section>
    </main>
  );
}

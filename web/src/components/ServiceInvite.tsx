import { useState } from 'react';
import { api, jsonOptions } from '../lib/api';

export function ServiceInvite() {
  const [code, setCode] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [copied, setCopied] = useState(false);

  async function create() {
    setBusy(true);
    setError('');
    setCopied(false);
    try {
      const result = await api<{ code: string }>('/api/service-invites', jsonOptions('POST', {}));
      setCode(result.code);
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : 'Не удалось создать код');
    } finally {
      setBusy(false);
    }
  }

  async function copy() {
    try {
      await navigator.clipboard.writeText(code);
      setCopied(true);
      setError('');
    } catch {
      setError('Выделите и скопируйте код вручную.');
    }
  }

  return (
    <section className="service-invite">
      <h3>Пригласить в сервис</h3>
      <p>Код для одного нового аккаунта действует 24 часа. Доступ к вашей семье он не даёт.</p>
      <button type="button" className="secondary-button" disabled={busy} onClick={create}>
        {code ? 'Создать ещё один код' : 'Создать код регистрации'}
      </button>
      {code && <div className="secret-code">
        <span>Код регистрации</span>
        <output>{code}</output>
        <button type="button" className="secondary-button" onClick={copy}>{copied ? 'Скопировано' : 'Скопировать код'}</button>
      </div>}
      {error && <p className="form-error" role="alert">{error}</p>}
    </section>
  );
}

import { useState } from 'react';
import { useForm } from 'react-hook-form';
import { z } from 'zod';
import { zodResolver } from '@hookform/resolvers/zod';
import { Refrigerator } from 'lucide-react';
import { api, jsonOptions } from '../lib/api';
import type { User } from '../lib/types';

const schema = z.object({
  code: z.string().trim().optional(),
  username: z.string().trim().min(2, 'Минимум 2 символа').max(40),
  password: z.string().min(8, 'Минимум 8 символов').max(128),
});
type Fields = z.infer<typeof schema>;

export function AuthScreen({ onLogin }: { onLogin: (user: User) => void }) {
  const [mode, setMode] = useState<'login' | 'register'>('login');
  const [error, setError] = useState('');
  const { register, handleSubmit, formState } = useForm<Fields>({ shouldUnregister: true, resolver: zodResolver(schema) });

  const submit = handleSubmit(async (fields) => {
    setError('');
    try {
      const result = await api<{ user: User }>(`/api/${mode}`, jsonOptions('POST', fields));
      onLogin(result.user);
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : 'Не удалось войти');
    }
  });

  return (
    <main className="auth-page">
      <section className="auth-note" aria-labelledby="auth-title">
        <Refrigerator size={42} strokeWidth={1.6} aria-hidden="true" />
        <p className="brand-kicker">Семейный календарь</p>
        <h1 id="auth-title">Домашний холодильник</h1>
        <p className="auth-lead">Дела, события и напоминания — на стикерах, которые видит вся семья.</p>
        <div className="mode-switch" aria-label="Режим входа">
          <button className={mode === 'login' ? 'active' : ''} onClick={() => { setError(''); setMode('login'); }}>Вход</button>
          <button className={mode === 'register' ? 'active' : ''} onClick={() => { setError(''); setMode('register'); }}>Регистрация</button>
        </div>
        <form onSubmit={submit} className="line-form">
          {mode === 'register' && <label>Код регистрации
            <input autoComplete="off" spellCheck={false} required {...register('code')} />
          </label>}
          <label>Имя
            <input autoComplete="username" autoFocus {...register('username')} />
          </label>
          {formState.errors.username && <span className="field-error">{formState.errors.username.message}</span>}
          <label>Пароль
            <input type="password" autoComplete={mode === 'login' ? 'current-password' : 'new-password'} {...register('password')} />
          </label>
          {formState.errors.password && <span className="field-error">{formState.errors.password.message}</span>}
          {error && <div className="form-error" role="alert">{error}</div>}
          <button className="primary-button" disabled={formState.isSubmitting}>
            {formState.isSubmitting ? 'Подождите…' : mode === 'login' ? 'Войти' : 'Создать аккаунт'}
          </button>
        </form>
        <p className="auth-hint">Для регистрации попросите код у любого пользователя сервиса. Для вступления в семью нужен отдельный код.</p>
      </section>
    </main>
  );
}

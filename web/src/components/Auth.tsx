'use client';

import { type FormEvent, useState } from 'react';
import { api, explain, type User } from '../lib/api';

export default function Auth({ onSignedIn }: { onSignedIn: (user: User) => void }) {
  const [creating, setCreating] = useState(false);
  const [driving, setDriving] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const { model, plate, ...form } = Object.fromEntries(new FormData(event.currentTarget));
    setBusy(true);
    setError('');
    try {
      const role = driving ? { role: 'driver', vehicle: { model, plate } } : { role: 'rider' };
      onSignedIn(creating
        ? await api<User>('core/auth/register', { ...form, ...role })
        : await api<User>('core/auth/login', form));
    } catch (problem) {
      setError(explain(problem));
    } finally {
      setBusy(false);
    }
  }

  return (
    <main className="auth">
      <form onSubmit={submit}>
        <h1>Glide</h1>
        <p>{creating ? 'Create your account' : 'Sign in to ride or drive'}</p>
        {creating && (
          <div className="choices">
            <button type="button" className={driving ? 'secondary' : 'primary'} aria-pressed={!driving} onClick={() => setDriving(false)}>Ride</button>
            <button type="button" className={driving ? 'primary' : 'secondary'} aria-pressed={driving} onClick={() => setDriving(true)}>Drive</button>
          </div>
        )}
        {creating && <input name="name" placeholder="Your name" aria-label="Your name" required maxLength={60} />}
        {creating && driving && (
          <>
            <input name="model" placeholder="Car model" aria-label="Car model" required maxLength={60} />
            <input name="plate" placeholder="Number plate" aria-label="Number plate" required maxLength={20} />
          </>
        )}
        <input name="email" type="email" placeholder="Email" aria-label="Email" autoComplete="email" required />
        <input name="password" type="password" placeholder="Password" aria-label="Password" required
          minLength={creating ? 10 : undefined} autoComplete={creating ? 'new-password' : 'current-password'} />
        {error && <p className="error" role="alert">{error}</p>}
        <button className="primary" disabled={busy}>{creating ? 'Create account' : 'Sign in'}</button>
        <button type="button" className="link" onClick={() => { setCreating(!creating); setError(''); }}>
          {creating ? 'I already have an account' : 'Create an account'}
        </button>
      </form>
    </main>
  );
}

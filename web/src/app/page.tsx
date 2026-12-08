'use client';

import { useCallback, useEffect, useState } from 'react';
import Auth from '../components/Auth';
import Rider from '../components/Rider';
import { api, type User } from '../lib/api';

export default function Home() {
  const [user, setUser] = useState<User | null>(); // undefined: still checking
  const signOut = useCallback(() => setUser(null), []);

  useEffect(() => {
    api<User>('core/me').then(setUser, () => setUser(null));
  }, []);

  if (user === undefined) return null;
  if (user === null) return <Auth onSignedIn={setUser} />;
  if (user.role !== 'rider') {
    return (
      <main className="auth">
        <div>
          <h1>Glide</h1>
          <p>This is a driver account. The driver screen is not built yet.</p>
          <button className="primary" onClick={() => api('core/auth/logout', undefined, 'POST').then(signOut)}>Sign out</button>
        </div>
      </main>
    );
  }
  return <Rider user={user} onSignOut={signOut} />;
}

'use client';

import { useCallback, useEffect, useState } from 'react';
import Auth from '../components/Auth';
import Driver from '../components/Driver';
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
  const Screen = user.role === 'driver' ? Driver : Rider;
  return <Screen user={user} onSignOut={signOut} />;
}

import { createContext } from 'react';
import type { User } from 'oidc-client-ts';

export type AuthStatus = 'checking' | 'signed-in' | 'signed-out' | 'misconfigured' | 'error';

export type AuthContextValue = {
  status: AuthStatus;
  user: User | null;
  error: string | null;
  login: () => Promise<void>;
  logout: () => Promise<void>;
};

export const AuthContext = createContext<AuthContextValue | null>(null);

import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { UserManager, WebStorageStateStore, type User } from 'oidc-client-ts';
import { AuthContext, type AuthContextValue, type AuthStatus } from './auth-context';

function configuredManager(): UserManager | null {
  const issuer = import.meta.env.VITE_OIDC_ISSUER?.trim();
  const clientId = import.meta.env.VITE_OIDC_CLIENT_ID?.trim();
  if (!issuer || !clientId) return null;

  let issuerURL: URL;
  try {
    issuerURL = new URL(issuer);
  } catch {
    return null;
  }

  const localHTTP = issuerURL.protocol === 'http:' && ['localhost', '127.0.0.1'].includes(issuerURL.hostname);
  if (issuerURL.protocol !== 'https:' && !localHTTP) return null;

  return new UserManager({
    authority: issuerURL.toString().replace(/\/$/, ''),
    client_id: clientId,
    redirect_uri: `${window.location.origin}/auth/callback`,
    post_logout_redirect_uri: `${window.location.origin}/login`,
    response_type: 'code',
    disablePKCE: false,
    scope: import.meta.env.VITE_OIDC_SCOPE?.trim() || 'openid profile email funding:read',
    automaticSilentRenew: false,
    loadUserInfo: false,
    userStore: new WebStorageStateStore({ store: window.sessionStorage }),
    stateStore: new WebStorageStateStore({ store: window.sessionStorage, prefix: 'oidc.state.' }),
  });
}

function safeReturnPath(value: unknown): string {
  if (typeof value !== 'string' || !value.startsWith('/') || value.startsWith('//')) return '/overview';
  try {
    const target = new URL(value, window.location.origin);
    if (target.origin !== window.location.origin) return '/overview';
    return `${target.pathname}${target.search}${target.hash}`;
  } catch {
    return '/overview';
  }
}

function createNonce(): string {
  const bytes = window.crypto.getRandomValues(new Uint8Array(32));
  return window.btoa(String.fromCharCode(...bytes))
    .replace(/\+/g, '-')
    .replace(/\//g, '_')
    .replace(/=+$/g, '');
}

export function AuthProvider({ children }: { children: ReactNode }) {
  const manager = useMemo(configuredManager, []);
  const callbackUserPromise = useRef<Promise<User> | null>(null);
  const signoutCallbackPromise = useRef<Promise<unknown> | null>(null);
  const [status, setStatus] = useState<AuthStatus>('checking');
  const [user, setUser] = useState<User | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (!manager) {
      setStatus('misconfigured');
      return;
    }

    let active = true;
    const loaded = (nextUser: User) => {
      if (!active) return;
      setUser(nextUser);
      setStatus(nextUser.expired ? 'signed-out' : 'signed-in');
    };
    const unloaded = () => {
      if (!active) return;
      setUser(null);
      setStatus('signed-out');
    };
    const expired = () => {
      if (!active) return;
      setUser(null);
      setStatus('signed-out');
      setError('Sua sessão expirou. Entre novamente para continuar.');
    };

    manager.events.addUserLoaded(loaded);
    manager.events.addUserUnloaded(unloaded);
    manager.events.addAccessTokenExpired(expired);

    const initialize = async () => {
      try {
        if (window.location.pathname === '/auth/callback') {
          callbackUserPromise.current ??= manager.signinRedirectCallback();
          const callbackUser = await callbackUserPromise.current;
          if (!callbackUser.access_token) throw new Error('Missing access token');
          const returnPath = safeReturnPath(callbackUser.state);
          window.history.replaceState({}, '', returnPath);
          window.dispatchEvent(new PopStateEvent('popstate'));
          loaded(callbackUser);
          return;
        }

        if (window.location.pathname === '/login' && window.location.search) {
          signoutCallbackPromise.current ??= manager.signoutRedirectCallback();
          await signoutCallbackPromise.current;
          window.history.replaceState({}, '', '/login');
          window.dispatchEvent(new PopStateEvent('popstate'));
        }

        const currentUser = await manager.getUser();
        if (currentUser && !currentUser.expired && currentUser.access_token) {
          loaded(currentUser);
        } else {
          if (currentUser) await manager.removeUser();
          unloaded();
        }
      } catch {
        if (!active) return;
        setUser(null);
        setStatus('error');
        setError('Não foi possível concluir a autenticação. Tente novamente.');
      }
    };

    void initialize();
    return () => {
      active = false;
      manager.events.removeUserLoaded(loaded);
      manager.events.removeUserUnloaded(unloaded);
      manager.events.removeAccessTokenExpired(expired);
    };
  }, [manager]);

  const value: AuthContextValue = {
    status,
    user,
    error,
    login: async () => {
      if (!manager) return;
      const returnPath = `${window.location.pathname}${window.location.search}`;
      try {
        await manager.signinRedirect({ state: safeReturnPath(returnPath), nonce: createNonce() });
      } catch {
        setStatus('error');
        setError('Não foi possível iniciar a autenticação. Tente novamente.');
      }
    },
    logout: async () => {
      if (!manager) return;
      try {
        await manager.signoutRedirect({ state: '/login' });
      } catch {
        await manager.removeUser();
        setUser(null);
        setStatus('signed-out');
      }
    },
  };

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

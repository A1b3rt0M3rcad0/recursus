import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { App } from './App';

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.unstubAllEnvs();
  window.history.replaceState({}, '', '/');
});

describe('App authentication boundary', () => {
  it('explains when the organization has not configured an identity provider', async () => {
    vi.stubEnv('VITE_OIDC_ISSUER', '');
    vi.stubEnv('VITE_OIDC_CLIENT_ID', '');
    const fetchStub = vi.fn();
    vi.stubGlobal('fetch', fetchStub as unknown as typeof fetch);

    render(<App />);

    expect(await screen.findByRole('heading', { name: 'Entrar no RECURSUS' })).toBeTruthy();
    expect(screen.getByRole('status').textContent).toContain('ainda não foi configurada');
    expect(screen.getByRole('button', { name: 'Entrar com minha conta' })).toHaveProperty('disabled', true);
    expect(fetchStub).not.toHaveBeenCalled();
  });
});

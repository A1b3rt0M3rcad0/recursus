import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { App } from './App';

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe('App', () => {
  it('shows the API status returned by its health endpoint', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(null, { status: 200 })) as unknown as typeof fetch);

    render(<App />);

    expect(screen.getByRole('heading', { name: 'RECURSUS' })).toBeTruthy();
    expect((await screen.findByRole('status')).textContent).toBe('Disponível');
  });

  it('shows the API as unavailable when the health endpoint fails', async () => {
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new Error('offline')) as unknown as typeof fetch);

    render(<App />);

    expect((await screen.findByRole('status')).textContent).toBe('Indisponível');
  });
});

import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { AmendmentDetailPage } from './AmendmentDetailPage';

const detail = {
  item: {
    id: 'e00b0c5c-6c5a-4cb2-90d9-82f6ad933877',
    origin_sphere: 'state',
    origin_jurisdiction: 'SC',
    budget_year: 2025,
    official_code: 'SYN-2025-001',
    object_original: 'Hospital municipal',
    status: 'authorized',
    authorized_amount: '125000.00',
    completeness: 'partial',
    authors: [],
    allocations: [],
    destined_amount: '50000.00',
  },
  as_of: '2026-12-06T12:00:00Z',
};

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  window.history.replaceState({}, '', '/overview');
});

describe('AmendmentDetailPage', () => {
  it('retries a transient detail failure and renders the returned record', async () => {
    let requests = 0;
    const fetchStub = vi.fn(async () => {
      requests += 1;
      if (requests === 1) return new Response('{}', { status: 503 });
      return new Response(JSON.stringify(detail), { status: 200, headers: { 'Content-Type': 'application/json' } });
    });
    vi.stubGlobal('fetch', fetchStub as unknown as typeof fetch);
    render(<AmendmentDetailPage amendmentId={detail.item.id} accessToken="synthetic-access-token" onSignIn={vi.fn()} />);

    expect(await screen.findByRole('heading', { name: 'Não foi possível abrir esta emenda' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Tentar novamente' }));
    expect(await screen.findByRole('heading', { name: 'SYN-2025-001' })).toBeTruthy();
    expect(requests).toBe(2);
  });
});

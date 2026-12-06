import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { AmendmentsPage } from './AmendmentsPage';

const listResponse = {
  items: [], total: 0, next_cursor: '', as_of: '2026-12-06T12:00:00Z',
  metrics: {
    amendment_count: 0, author_count: 0, allocation_count: 0,
    authorized: { value: null, currency: 'BRL', completeness: 'unknown', known_records: 0, eligible_records: 0, attribution: 'unknown' },
    destined: { value: null, currency: 'BRL', completeness: 'unknown', known_records: 0, eligible_records: 0, attribution: 'unknown' },
    origin_paid: { value: null, currency: 'BRL', completeness: 'unknown', known_records: 0, eligible_records: 0, attribution: 'unknown' },
    local_received: { value: null, currency: 'BRL', completeness: 'unknown', known_records: 0, eligible_records: 0, attribution: 'unknown' },
    local_paid: { value: null, currency: 'BRL', completeness: 'unknown', known_records: 0, eligible_records: 0, attribution: 'unknown' },
    estimated_balance: { value: null, currency: 'BRL', completeness: 'unknown', known_records: 0, eligible_records: 0, attribution: 'unknown' },
  },
  coverage: { eligible_allocations: 0, origin_paid_complete_allocations: 0, origin_paid_partial_allocations: 0, origin_paid_unknown_allocations: 0, received_complete_allocations: 0, received_partial_allocations: 0, received_unknown_allocations: 0, paid_complete_allocations: 0, paid_partial_allocations: 0, paid_unknown_allocations: 0, source_namespaces: [] },
};

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  window.history.replaceState({}, '', '/overview');
});

describe('AmendmentsPage export', () => {
  it('downloads the signed CSV for the filters currently in the URL', async () => {
    window.history.replaceState({}, '', '/amendments?uf=SC');
    const requests: { url: string; authorization: string | null }[] = [];
    vi.stubGlobal('fetch', vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      requests.push({ url, authorization: new Headers(init?.headers).get('Authorization') });
      if (url.includes('/export.csv')) return new Response('\uFEFFid,status\n', { status: 200, headers: { 'Content-Type': 'text/csv' } });
      return new Response(JSON.stringify(listResponse), { status: 200, headers: { 'Content-Type': 'application/json' } });
    }) as unknown as typeof fetch);
    const createObjectURL = vi.fn(() => 'blob:synthetic-csv');
    const revokeObjectURL = vi.fn();
    vi.stubGlobal('URL', { createObjectURL, revokeObjectURL } as unknown as typeof URL);
    vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {});

    render(<AmendmentsPage accessToken="signed-token" onSignIn={vi.fn()} />);
    await screen.findByRole('heading', { name: 'Emendas' });
    fireEvent.click(screen.getByRole('button', { name: 'Exportar CSV' }));

    expect((await screen.findByRole('status')).textContent).toContain('O CSV dos filtros atuais foi baixado');
    expect(requests).toContainEqual({ url: '/api/v1/amendments/export.csv?uf=SC', authorization: 'Bearer signed-token' });
    expect(createObjectURL).toHaveBeenCalledOnce();
    expect(HTMLAnchorElement.prototype.click).toHaveBeenCalledOnce();
  });

  it('shows a permission message when the CSV export is forbidden', async () => {
    window.history.replaceState({}, '', '/amendments');
    vi.stubGlobal('fetch', vi.fn(async (input: RequestInfo | URL) => String(input).includes('/export.csv')
      ? new Response('{}', { status: 403 })
      : new Response(JSON.stringify(listResponse), { status: 200 })) as unknown as typeof fetch);
    render(<AmendmentsPage accessToken="reader-token" onSignIn={vi.fn()} />);

    await screen.findByRole('heading', { name: 'Emendas' });
    fireEvent.click(screen.getByRole('button', { name: 'Exportar CSV' }));
    expect(await screen.findByText('Seu perfil não tem permissão de exportação.')).toBeTruthy();
  });
});

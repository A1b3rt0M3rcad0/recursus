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
  metrics: {
    amendment_count: 1, author_count: 0, allocation_count: 0,
    authorized: { value: '125000.00', currency: 'BRL', completeness: 'complete', known_records: 1, eligible_records: 1, attribution: 'synthetic' },
    destined: { value: '50000.00', currency: 'BRL', completeness: 'complete', known_records: 1, eligible_records: 1, attribution: 'synthetic' },
    origin_paid: { value: null, currency: 'BRL', completeness: 'unknown', known_records: 0, eligible_records: 0, attribution: 'synthetic' },
    local_received: { value: null, currency: 'BRL', completeness: 'unknown', known_records: 0, eligible_records: 0, attribution: 'synthetic' },
    local_paid: { value: null, currency: 'BRL', completeness: 'unknown', known_records: 0, eligible_records: 0, attribution: 'synthetic' },
    estimated_balance: { value: null, currency: 'BRL', completeness: 'unknown', known_records: 0, eligible_records: 0, attribution: 'synthetic' },
  },
  coverage: {
    eligible_allocations: 0, origin_paid_complete_allocations: 0, origin_paid_partial_allocations: 0, origin_paid_unknown_allocations: 0,
    received_complete_allocations: 0, received_partial_allocations: 0, received_unknown_allocations: 0,
    paid_complete_allocations: 0, paid_partial_allocations: 0, paid_unknown_allocations: 0, source_namespaces: [],
  },
  trace: {
    authors: [{ id: 'b00b0c5c-6c5a-4cb2-90d9-82f6ad933877', name: 'Autora de teste', kind: 'person', role: 'author', mandate: { id: 'a00b0c5c-6c5a-4cb2-90d9-82f6ad933877', start_year: 2023, party: 'PDT' } }],
    instruments: [{ id: 'c00b0c5c-6c5a-4cb2-90d9-82f6ad933877', namespace: 'synthetic', code: 'CONV-1', kind: 'agreement', status: 'active', funding: [], accountability: [] }],
    transfers: [{ id: 'f00b0c5c-6c5a-4cb2-90d9-82f6ad933877', namespace: 'synthetic', amount: '100.00' }],
    events: [{ id: 'd00b0c5c-6c5a-4cb2-90d9-82f6ad933877', stage: 'paid', phase: 'local', amount: '100.00', attributions: [] }],
    documents: [
      { id: 'e00b0c5c-6c5a-4cb2-90d9-82f6ad933877', entity_type: 'amendment', entity_id: 'e00b0c5c-6c5a-4cb2-90d9-82f6ad933877', role: 'award', origin_namespace: 'synthetic', title: 'Ato sintético', type: 'publication' },
      { id: 'a10b0c5c-6c5a-4cb2-90d9-82f6ad933877', entity_type: 'financial_event', entity_id: 'd00b0c5c-6c5a-4cb2-90d9-82f6ad933877', role: 'receipt', origin_namespace: 'synthetic', title: 'Comprovante do evento', type: 'receipt' },
      { id: 'a20b0c5c-6c5a-4cb2-90d9-82f6ad933877', entity_type: 'transfer', entity_id: 'f00b0c5c-6c5a-4cb2-90d9-82f6ad933877', role: 'receipt', origin_namespace: 'synthetic', title: 'Comprovante da transferência', type: 'receipt' },
    ],
    history: [{ entity_type: 'amendment', entity_id: 'e00b0c5c-6c5a-4cb2-90d9-82f6ad933877', version: 1, change_kind: 'created', recorded_at: '2026-12-06T12:00:00Z' }],
    sources: [],
  },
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
    expect(screen.getByRole('heading', { name: 'Autores e bancadas' })).toBeTruthy();
    expect(screen.getByText(/Mandato 2023–atual · PDT/)).toBeTruthy();
    expect(screen.getByRole('heading', { name: 'Instrumentos vinculados' })).toBeTruthy();
    expect(screen.getByRole('heading', { name: 'Eventos financeiros' })).toBeTruthy();
    expect(screen.getByText(/não são somados entre estágios/i)).toBeTruthy();
    expect(screen.getByText('Ato sintético')).toBeTruthy();
    expect(screen.getAllByText('Comprovante do evento').length).toBeGreaterThan(0);
    expect(screen.getAllByText('Comprovante da transferência').length).toBeGreaterThan(0);
    expect(requests).toBe(2);
  });
});

import { cleanup, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { TraceCatalogPage } from './TraceCatalogPage';

const instrumentID = 'c00b0c5c-6c5a-4cb2-90d9-82f6ad933877';
const amendmentID = 'e00b0c5c-6c5a-4cb2-90d9-82f6ad933877';
const asOf = '2026-12-06T12:00:00Z';

const instrumentCatalog = {
  kind: 'instruments',
  as_of: asOf,
  next_cursor: '',
  items: [{
    id: instrumentID, relation_id: 'd00b0c5c-6c5a-4cb2-90d9-82f6ad933877', label: 'CONV-1', kind: 'agreement', namespace: 'synthetic',
    amendment_id: amendmentID, amendment_code: 'SYN-2025-001', budget_year: 2025, municipality_ibge: '4207304', status: 'active',
    date: '2027-12-31T00:00:00Z', amount: '120000.00', related_id: instrumentID, related_label: 'Órgão concedente → Município',
    source_id: 'SYNTHETIC', source_observation_id: 'a00b0c5c-6c5a-4cb2-90d9-82f6ad933877',
  }],
};

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  window.history.replaceState({}, '', '/overview');
});

describe('TraceCatalogPage', () => {
  it('keeps the territory and status filters on the instrument catalog request', async () => {
    window.history.replaceState({}, '', '/agreements?municipality_ibge=4207304&status=active&source_id=SYNTHETIC');
    const fetchStub = vi.fn().mockResolvedValue(new Response(JSON.stringify(instrumentCatalog), { status: 200, headers: { 'Content-Type': 'application/json' } }));
    vi.stubGlobal('fetch', fetchStub as unknown as typeof fetch);

    render(<TraceCatalogPage accessToken="signed-token" onSignIn={vi.fn()} kind="instruments" />);

    expect(await screen.findByRole('link', { name: /CONV-1/ })).toBeTruthy();
    const [path, request] = fetchStub.mock.calls[0] as unknown as [string, RequestInit];
    expect(path).toBe('/api/v1/catalog/instruments?municipality_ibge=4207304&source_id=SYNTHETIC&status=active&limit=50');
    expect(new Headers(request.headers).get('Authorization')).toBe('Bearer signed-token');
    expect(screen.getByRole('link', { name: /SYN-2025-001/ }).getAttribute('href')).toBe(`/amendments/${amendmentID}?municipality_ibge=4207304&source_id=SYNTHETIC#instrument-${instrumentID}`);
  });

  it('shows a direct event detail and links back to its amendment evidence', async () => {
    const eventID = 'f00b0c5c-6c5a-4cb2-90d9-82f6ad933877';
    window.history.replaceState({}, '', `/financial/${eventID}?uf=SC`);
    const eventCatalog = {
      kind: 'events', as_of: asOf, next_cursor: '', items: [{
        id: eventID, relation_id: eventID, label: 'Empenho 001', kind: 'committed', namespace: 'synthetic', amendment_id: amendmentID,
        amendment_code: 'SYN-2025-001', budget_year: 2025, municipality_ibge: '4207304', status: 'committed', phase: 'origin', stage: 'committed',
        date: '2026-06-12T00:00:00Z', amount: '500.00', source_id: 'SYNTHETIC', source_observation_id: eventID,
      }],
    };
    const fetchStub = vi.fn().mockResolvedValue(new Response(JSON.stringify(eventCatalog), { status: 200, headers: { 'Content-Type': 'application/json' } }));
    vi.stubGlobal('fetch', fetchStub as unknown as typeof fetch);

    render(<TraceCatalogPage accessToken="signed-token" onSignIn={vi.fn()} kind="events" resourceID={eventID} />);

    expect(await screen.findByRole('heading', { name: 'Execução financeira: detalhe' })).toBeTruthy();
    expect(screen.getByText('Empenho 001')).toBeTruthy();
    expect(screen.getByRole('link', { name: /SYN-2025-001/ }).getAttribute('href')).toBe(`/amendments/${amendmentID}?uf=SC#event-${eventID}`);
    await waitFor(() => expect(fetchStub).toHaveBeenCalledOnce());
    expect(String(fetchStub.mock.calls[0][0])).toBe(`/api/v1/catalog/events/${eventID}?uf=SC&limit=50`);
  });

  it('offers sign-in after a scoped catalog request expires', async () => {
    const onSignIn = vi.fn();
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response('{}', { status: 401 })) as unknown as typeof fetch);
    render(<TraceCatalogPage accessToken="expired-token" onSignIn={onSignIn} kind="authors" />);

    expect(await screen.findByRole('heading', { name: 'Não foi possível carregar os registros' })).toBeTruthy();
    screen.getByRole('button', { name: 'Entrar novamente' }).click();
    expect(onSignIn).toHaveBeenCalledOnce();
  });
});

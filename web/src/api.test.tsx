import { afterEach, describe, expect, it, vi } from 'vitest';
import { exportAmendmentsCSV, getAmendments, getSummarySeries, getTraceCatalog } from './api';

afterEach(() => vi.unstubAllGlobals());

describe('canonical API requests', () => {
  it('passes the exact filter query, page size, cursor, and bearer token', async () => {
    const fetchStub = vi.fn().mockResolvedValue(new Response('{"items":[]}', { status: 200 }));
    vi.stubGlobal('fetch', fetchStub as unknown as typeof fetch);

    await getAmendments('signed-token', { uf: 'SC', exercise_from: '2025', exercise_to: '2025' }, { limit: 50, cursor: 'next-page' });

    expect(fetchStub).toHaveBeenCalledWith('/api/v1/amendments?exercise_from=2025&exercise_to=2025&uf=SC&limit=50&cursor=next-page', expect.objectContaining({
      headers: expect.objectContaining({ Authorization: 'Bearer signed-token', Accept: 'application/json' }),
    }));
  });

  it('requests the canonical overview series with the same filters and bearer token', async () => {
    const fetchStub = vi.fn().mockResolvedValue(new Response('{"items":[]}', { status: 200 }));
    vi.stubGlobal('fetch', fetchStub as unknown as typeof fetch);

    await getSummarySeries('signed-token', { uf: 'SC', exercise_from: '2025', exercise_to: '2025' });

    expect(fetchStub).toHaveBeenCalledWith('/api/v1/summary/series?exercise_from=2025&exercise_to=2025&uf=SC', expect.objectContaining({
      headers: expect.objectContaining({ Authorization: 'Bearer signed-token', Accept: 'application/json' }),
    }));
  });

  it('requests a scoped catalog detail with the resource status, search and bearer token', async () => {
    const fetchStub = vi.fn().mockResolvedValue(new Response('{"kind":"instruments","items":[]}', { status: 200 }));
    vi.stubGlobal('fetch', fetchStub as unknown as typeof fetch);

    await getTraceCatalog('signed-token', 'instruments', { municipality_ibge: '4207304', query: 'hospital', source_id: 'SYNTHETIC' }, {
      resourceID: 'e00b0c5c-6c5a-4cb2-90d9-82f6ad933877', status: 'active', limit: 25,
    });

    expect(fetchStub).toHaveBeenCalledWith('/api/v1/catalog/instruments/e00b0c5c-6c5a-4cb2-90d9-82f6ad933877?municipality_ibge=4207304&query=hospital&source_id=SYNTHETIC&status=active&limit=25', expect.objectContaining({
      headers: expect.objectContaining({ Authorization: 'Bearer signed-token', Accept: 'application/json' }),
    }));
  });

  it('downloads a filtered CSV with the signed token', async () => {
    const fetchStub = vi.fn().mockResolvedValue(new Response('\uFEFFid,status\n1,authorized', { status: 200, headers: { 'Content-Type': 'text/csv' } }));
    vi.stubGlobal('fetch', fetchStub as unknown as typeof fetch);

    const result = await exportAmendmentsCSV('signed-token', { uf: 'SC', exercise_from: '2025', exercise_to: '2025' });

    expect(result.type).toBe('text/csv');
    expect(fetchStub).toHaveBeenCalledWith('/api/v1/amendments/export.csv?exercise_from=2025&exercise_to=2025&uf=SC', expect.objectContaining({
      headers: expect.objectContaining({ Authorization: 'Bearer signed-token', Accept: 'text/csv' }),
    }));
  });
});

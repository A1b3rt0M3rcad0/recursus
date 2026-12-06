import { afterEach, describe, expect, it, vi } from 'vitest';
import { getAmendments, getSummarySeries } from './api';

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
});

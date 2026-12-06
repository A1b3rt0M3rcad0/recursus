import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { OverviewPage } from './OverviewPage';

const complete = (value: string | null, completeness = 'complete') => ({
  value,
  currency: 'BRL',
  completeness,
  known_records: value === null ? 0 : 1,
  eligible_records: 1,
  attribution: 'direct',
});

const summary = {
  total: 1,
  as_of: '2026-12-06T12:00:00Z',
  metrics: {
    amendment_count: 1,
    author_count: 1,
    allocation_count: 1,
    authorized: complete('125000.00'),
    destined: complete('50000.00'),
    origin_paid: complete(null, 'unknown'),
    local_received: complete('0.00'),
    local_paid: complete(null, 'partial'),
    estimated_balance: complete('-250.00', 'partial'),
  },
  coverage: {
    eligible_allocations: 1,
    origin_paid_complete_allocations: 0,
    origin_paid_partial_allocations: 0,
    origin_paid_unknown_allocations: 1,
    received_complete_allocations: 1,
    received_partial_allocations: 0,
    received_unknown_allocations: 0,
    paid_complete_allocations: 0,
    paid_partial_allocations: 0,
    paid_unknown_allocations: 1,
    source_namespaces: ['synthetic-fixture'],
  },
};

const series = {
  as_of: '2026-12-06T12:00:00Z',
  items: [
    { dimension: 'year', key: '2025', label: '2025', amendment_count: 1, authorized: complete('125000.00'), destined: complete('50000.00') },
    { dimension: 'origin', key: 'state', label: 'Estadual', amendment_count: 1, authorized: complete('125000.00'), destined: complete('50000.00') },
    { dimension: 'area', key: 'unknown', label: 'Área não classificada', amendment_count: 1, authorized: complete('125000.00'), destined: complete('50000.00') },
  ],
};

const amendments = {
  items: [{
    id: 'e00b0c5c-6c5a-4cb2-90d9-82f6ad933877',
    origin_sphere: 'state',
    origin_jurisdiction: 'SC',
    budget_year: 2025,
    official_code: 'SYN-2025-001',
    type: 'transfer',
    object_original: 'Hospital municipal',
    status: 'authorized',
    authorized_amount: '125000.00',
    completeness: 'partial',
    authors: [{ id: 'AUTHOR-1', name: 'Pessoa de teste', role: 'author' }],
    allocations: [],
    destined_amount: '50000.00',
    sources: ['SYNTHETIC'],
  }],
  total: 1,
  next_cursor: '',
  as_of: '2026-12-06T12:00:00Z',
  metrics: summary.metrics,
  coverage: summary.coverage,
};

function installApiStub() {
  const requests: { url: string; authorization: string | null }[] = [];
  const fetchStub = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(String(input), window.location.origin);
    requests.push({ url: `${url.pathname}${url.search}`, authorization: new Headers(init?.headers).get('Authorization') });
    const body = url.pathname.endsWith('/summary/series') ? series : url.pathname.endsWith('/summary') ? summary : amendments;
    return new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } });
  });
  vi.stubGlobal('fetch', fetchStub as unknown as typeof fetch);
  return { requests, fetchStub };
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  window.history.replaceState({}, '', '/overview');
});

describe('OverviewPage', () => {
  it('renders unknown financial amounts differently from a reported zero', async () => {
    installApiStub();
    render(<OverviewPage accessToken="synthetic-access-token" onSignIn={vi.fn()} />);

    const unknownCard = await screen.findByRole('article', { name: /Repassado na origem: Sem dados para este recorte/ });
    expect(within(unknownCard).getByText('Sem dados para este recorte')).toBeTruthy();
    expect(within(unknownCard).getByText('Cobertura desconhecida')).toBeTruthy();

    const zeroCard = screen.getByRole('article', { name: /Recebido localmente/ });
    expect(zeroCard.querySelector('.metric-value')?.textContent).toBe('R$\u00a00,00');
    expect(screen.getByRole('heading', { name: 'Valores por etapa' })).toBeTruthy();
    expect(screen.getByRole('table', { name: 'Valores por etapa do fluxo financeiro' })).toBeTruthy();
    expect(await screen.findByRole('heading', { name: 'Valor autorizado por dimensão' })).toBeTruthy();
    expect(screen.getAllByText('Área não classificada').length).toBeGreaterThan(0);
    expect(screen.getByText(/não existe como classificação no cadastro atual/)).toBeTruthy();
    expect(screen.getByRole('img', { name: /Gráfico de valores financeiros por etapa/ }).querySelector('.chart-fill--negative')?.getAttribute('style')).toContain('width:');
  });

  it('uses signed API requests and keeps filters in the URL through drilldown', async () => {
    window.history.replaceState({}, '', '/overview?uf=SC&exercise_from=2025&exercise_to=2025');
    const { requests } = installApiStub();
    render(<OverviewPage accessToken="synthetic-access-token" onSignIn={vi.fn()} />);

    await screen.findByRole('heading', { name: 'Indicadores financeiros' });
    expect(requests.some((request) => request.url.startsWith('/api/v1/summary?exercise_from=2025&exercise_to=2025&uf=SC'))).toBe(true);
    expect(requests.every((request) => request.authorization === 'Bearer synthetic-access-token')).toBe(true);

    fireEvent.change(screen.getByRole('combobox', { name: 'UF' }), { target: { value: 'RS' } });
    await waitFor(() => expect(window.location.search).toContain('uf=RS'));
    await waitFor(() => expect(requests.some((request) => request.url.includes('uf=RS'))).toBe(true));

    const listLink = screen.getByRole('link', { name: /Ver lista completa/ });
    expect(listLink.getAttribute('href')).toContain('uf=RS');
    expect(listLink.getAttribute('href')).toContain('exercise_from=2025');
  });

  it('waits for a complete IBGE code before applying the municipality filter', async () => {
    const { requests } = installApiStub();
    render(<OverviewPage accessToken="synthetic-access-token" onSignIn={vi.fn()} />);
    await screen.findByRole('heading', { name: 'Indicadores financeiros' });
    const initialRequestCount = requests.length;
    const municipality = screen.getByRole('textbox', { name: /Município IBGE/ });

    fireEvent.change(municipality, { target: { value: '42073' } });
    expect(municipality.getAttribute('aria-invalid')).toBe('true');
    expect(window.location.search).not.toContain('municipality_ibge');
    expect(requests).toHaveLength(initialRequestCount);

    fireEvent.change(municipality, { target: { value: '4207304' } });
    await waitFor(() => expect(window.location.search).toContain('municipality_ibge=4207304'));
    await waitFor(() => expect(requests).toHaveLength(initialRequestCount + 3));
    expect(requests.every((request) => !request.url.includes('municipality_ibge=') || /municipality_ibge=\d{7}/.test(request.url))).toBe(true);
  });

  it('provides retry messaging for failed API responses', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response('{}', { status: 503 })) as unknown as typeof fetch);
    render(<OverviewPage accessToken="synthetic-access-token" onSignIn={vi.fn()} />);

    expect(await screen.findByRole('heading', { name: 'Não foi possível abrir o painel' })).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Tentar novamente' })).toBeTruthy();
  });

  it('can retry a failed amendment list without hiding available summary metrics', async () => {
    let amendmentRequests = 0;
    const fetchStub = vi.fn(async (input: RequestInfo | URL) => {
      const url = new URL(String(input), window.location.origin);
      if (url.pathname.endsWith('/summary')) {
        return new Response(JSON.stringify(summary), { status: 200, headers: { 'Content-Type': 'application/json' } });
      }
      if (url.pathname.endsWith('/summary/series')) {
        return new Response(JSON.stringify(series), { status: 200, headers: { 'Content-Type': 'application/json' } });
      }
      amendmentRequests += 1;
      if (amendmentRequests === 1) return new Response('{}', { status: 503 });
      return new Response(JSON.stringify(amendments), { status: 200, headers: { 'Content-Type': 'application/json' } });
    });
    vi.stubGlobal('fetch', fetchStub as unknown as typeof fetch);
    render(<OverviewPage accessToken="synthetic-access-token" onSignIn={vi.fn()} />);

    expect(await screen.findByRole('heading', { name: 'Emendas indisponíveis' })).toBeTruthy();
    expect(screen.getByRole('heading', { name: 'Indicadores financeiros' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Tentar novamente' }));
    expect(await screen.findByRole('link', { name: /SYN-2025-001/ })).toBeTruthy();
    expect(amendmentRequests).toBe(2);
  });

  it('asks for a new sign-in after a 401 and keeps private data hidden', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response('{}', { status: 401 })) as unknown as typeof fetch);
    const onSignIn = vi.fn();
    render(<OverviewPage accessToken="expired-synthetic-token" onSignIn={onSignIn} />);

    expect(await screen.findByText('Sua sessão expirou ou não foi reconhecida. Entre novamente para consultar os dados.')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Entrar novamente' })).toBeTruthy();
    expect(screen.queryByRole('heading', { name: 'Indicadores financeiros' })).toBeNull();

    fireEvent.click(screen.getByRole('button', { name: 'Entrar novamente' }));
    expect(onSignIn).toHaveBeenCalledOnce();
  });

  it('hides overview metrics if the amendment list returns 401', async () => {
    const fetchStub = vi.fn(async (input: RequestInfo | URL) => {
      const url = new URL(String(input), window.location.origin);
      if (url.pathname.endsWith('/summary/series')) return new Response(JSON.stringify(series), { status: 200, headers: { 'Content-Type': 'application/json' } });
      return url.pathname.endsWith('/summary')
        ? new Response(JSON.stringify(summary), { status: 200, headers: { 'Content-Type': 'application/json' } })
        : new Response('{}', { status: 401 });
    });
    vi.stubGlobal('fetch', fetchStub as unknown as typeof fetch);
    const onSignIn = vi.fn();
    render(<OverviewPage accessToken="expired-synthetic-token" onSignIn={onSignIn} />);

    expect(await screen.findByRole('heading', { name: 'Não foi possível abrir o painel' })).toBeTruthy();
    expect(screen.queryByRole('heading', { name: 'Indicadores financeiros' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Entrar novamente' }));
    expect(onSignIn).toHaveBeenCalledOnce();
  });

  it('shows a permission-specific 403 without offering an ineffective retry', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response('{}', { status: 403 })) as unknown as typeof fetch);
    render(<OverviewPage accessToken="synthetic-reader-token" onSignIn={vi.fn()} />);

    expect(await screen.findByText('Seu perfil não tem o escopo de leitura de recursos para este recorte.')).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Tentar novamente' })).toBeNull();
    expect(screen.queryByRole('heading', { name: 'Indicadores financeiros' })).toBeNull();
  });
});

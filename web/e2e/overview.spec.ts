import AxeBuilder from '@axe-core/playwright';
import { expect, test, type Page, type Route } from '@playwright/test';
import { createHash, generateKeyPairSync, sign } from 'node:crypto';

const amendmentID = 'e00b0c5c-6c5a-4cb2-90d9-82f6ad933877';
const issuer = 'https://identity.test';
const clientID = 'recursus-web-e2e';
const corsHeaders = {
  'access-control-allow-origin': '*',
  'access-control-allow-methods': 'GET,POST,OPTIONS',
  'access-control-allow-headers': 'Authorization,Content-Type',
  'cache-control': 'no-store',
  'content-type': 'application/json',
};

const metric = (value: string | null, completeness = 'complete', known = value === null ? 0 : 1, eligible = 1) => ({
  value,
  currency: 'BRL',
  completeness,
  known_records: known,
  eligible_records: eligible,
  attribution: 'direct',
});

const metrics = {
  amendment_count: 1,
  author_count: 1,
  allocation_count: 1,
  authorized: metric('125000.00'),
  destined: metric('50000.00'),
  origin_paid: metric(null, 'unknown', 0, 1),
  local_received: metric('0.00'),
  local_paid: metric(null, 'partial', 0, 1),
  estimated_balance: metric(null, 'unknown', 0, 1),
};

const coverage = {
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
  source_namespaces: ['r025-synthetic-fixture'],
};

const asOf = '2026-12-06T12:00:00Z';
const item = {
  id: amendmentID,
  origin_sphere: 'state',
  origin_jurisdiction: 'SC',
  budget_year: 2025,
  official_code: 'SYN-2025-001',
  type: 'transfer',
  object_original: 'Hospital municipal',
  status: 'authorized',
  authorized_amount: '125000.00',
  completeness: 'partial',
  authors: [{ id: 'b00b0c5c-6c5a-4cb2-90d9-82f6ad933877', name: 'Pessoa de teste', role: 'author' }],
  allocations: [{
    id: 'ALLOCATION-1',
    municipality_ibge: '4207304',
    municipality_name: 'Imbituba',
    beneficiary_name: 'Fundo Municipal de Saúde',
    uf: 'SC',
    territory_role: 'beneficiary',
    object_original: 'Hospital municipal',
    allocated_amount: '50000.00',
    status: 'allocated',
  }],
  destined_amount: '50000.00',
  sources: ['r025-synthetic-fixture'],
};

const summaryResponse = { total: 1, as_of: asOf, metrics, coverage };
const seriesResponse = {
  as_of: asOf,
  items: [
    { dimension: 'year', key: '2025', label: '2025', amendment_count: 1, authorized: metric('125000.00'), destined: metric('50000.00') },
    { dimension: 'origin', key: 'state', label: 'Estadual', amendment_count: 1, authorized: metric('125000.00'), destined: metric('50000.00') },
    { dimension: 'area', key: 'unknown', label: 'Área não classificada', amendment_count: 1, authorized: metric('125000.00'), destined: metric('50000.00') },
  ],
};
const listResponse = { items: [item], total: 1, next_cursor: '', as_of: asOf, metrics, coverage };
const instrumentID = 'c00b0c5c-6c5a-4cb2-90d9-82f6ad933877';
const transferID = 'f00b0c5c-6c5a-4cb2-90d9-82f6ad933877';
const eventID = 'd00b0c5c-6c5a-4cb2-90d9-82f6ad933877';
const sourceObservationID = 'a00b0c5c-6c5a-4cb2-90d9-82f6ad933877';
const trace = {
  authors: [{ id: item.authors[0].id, name: item.authors[0].name, kind: 'person', role: 'author', source_observation_id: sourceObservationID }],
  instruments: [{ id: instrumentID, namespace: 'r025-synthetic-fixture', code: 'CONV-TEST-001', kind: 'agreement', status: 'active', total_amount: '50000.00', planned_transfer: '50000.00', source_observation_id: sourceObservationID, funding: [], accountability: [] }],
  transfers: [{ id: transferID, namespace: 'r025-synthetic-fixture', instrument_id: instrumentID, sender: 'Concedente sintético', receiver: 'Município sintético', transfer_date: '2026-02-01T00:00:00Z', amount: '100.00', source_observation_id: sourceObservationID }],
  events: [{ id: eventID, stage: 'paid', phase: 'local', event_date: '2026-02-02T00:00:00Z', amount: '100.00', source_observation_id: sourceObservationID, attributions: [{ allocation_id: 'ALLOCATION-1', amount: '100.00', evidence_observation_id: sourceObservationID }] }],
  documents: [],
  history: [],
  sources: [{ observation_id: sourceObservationID, source_id: 'R025-SYNTHETIC', dataset_id: 'fixture', entity_type: 'financial_event', municipality_ibge: '4207304', observed_at: asOf, content_sha256: 'a'.repeat(64) }],
};
const detailResponse = { item, as_of: asOf, metrics, coverage, trace };

function base64url(value: string | Buffer): string {
  return Buffer.from(value).toString('base64url');
}

function response(route: Route, body: unknown, headers = corsHeaders) {
  return route.fulfill({ status: 200, headers, body: JSON.stringify(body) });
}

async function configureOIDC(page: Page) {
  const { privateKey, publicKey } = generateKeyPairSync('rsa', { modulusLength: 2048 });
  const publicJWK = publicKey.export({ format: 'jwk' });
  Object.assign(publicJWK, { kid: 'r025-e2e-key', alg: 'RS256', use: 'sig' });
  let expectedNonce = '';
  let expectedChallenge = '';

  await page.route(`${issuer}/.well-known/openid-configuration`, (route) => response(route, {
    issuer,
    authorization_endpoint: `${issuer}/authorize`,
    token_endpoint: `${issuer}/token`,
    userinfo_endpoint: `${issuer}/userinfo`,
    jwks_uri: `${issuer}/jwks`,
    end_session_endpoint: `${issuer}/logout`,
    response_types_supported: ['code'],
    response_modes_supported: ['query'],
    subject_types_supported: ['public'],
    id_token_signing_alg_values_supported: ['RS256'],
    grant_types_supported: ['authorization_code'],
    token_endpoint_auth_methods_supported: ['none'],
    code_challenge_methods_supported: ['S256'],
  }));

  await page.route(`${issuer}/jwks`, (route) => response(route, { keys: [publicJWK] }));

  await page.route(`${issuer}/authorize**`, async (route) => {
    const requestURL = new URL(route.request().url());
    const redirectURI = requestURL.searchParams.get('redirect_uri');
    const state = requestURL.searchParams.get('state');
    expectedNonce = requestURL.searchParams.get('nonce') ?? '';
    expectedChallenge = requestURL.searchParams.get('code_challenge') ?? '';
    if (!redirectURI || !state || !expectedNonce || !expectedChallenge) {
      await route.fulfill({ status: 400, body: 'Missing OIDC authorization parameters' });
      return;
    }
    await route.fulfill({ status: 302, headers: { location: `${redirectURI}?code=synthetic-code&state=${encodeURIComponent(state)}` } });
  });

  await page.route(`${issuer}/token`, async (route) => {
    const form = new URLSearchParams(route.request().postData() ?? '');
    const verifier = form.get('code_verifier') ?? '';
    const actualChallenge = createHash('sha256').update(verifier).digest('base64url');
    expect(form.get('grant_type')).toBe('authorization_code');
    expect(actualChallenge).toBe(expectedChallenge);

    const now = Math.floor(Date.now() / 1000);
    const header = base64url(JSON.stringify({ alg: 'RS256', kid: 'r025-e2e-key', typ: 'JWT' }));
    const payload = base64url(JSON.stringify({
      iss: issuer,
      aud: clientID,
      sub: 'synthetic-reader',
      iat: now,
      exp: now + 3600,
      nonce: expectedNonce,
      name: 'Leitora de teste',
      email: 'reader@example.test',
    }));
    const signingInput = `${header}.${payload}`;
    const signature = sign('RSA-SHA256', Buffer.from(signingInput), privateKey).toString('base64url');
    const idToken = `${signingInput}.${signature}`;
    await response(route, {
      access_token: 'synthetic-access-token',
      token_type: 'Bearer',
      expires_in: 3600,
      scope: 'openid profile email funding:read',
      id_token: idToken,
    });
  });

  await page.route(`${issuer}/logout**`, async (route) => {
    const requestURL = new URL(route.request().url());
    const postLogoutURI = requestURL.searchParams.get('post_logout_redirect_uri');
    const state = requestURL.searchParams.get('state');
    if (!postLogoutURI || !state) {
      await route.fulfill({ status: 400, body: 'Missing OIDC logout parameters' });
      return;
    }
    await route.fulfill({ status: 302, headers: { location: `${postLogoutURI}?state=${encodeURIComponent(state)}` } });
  });
}

async function configureAPI(page: Page) {
  await page.route('**/api/v1/summary**', async (route) => {
    expect(route.request().headers().authorization).toBe('Bearer synthetic-access-token');
    const requestURL = new URL(route.request().url());
    await response(route, requestURL.pathname.endsWith('/summary/series') ? seriesResponse : summaryResponse, { 'content-type': 'application/json' });
  });
  await page.route('**/api/v1/amendments**', async (route) => {
    expect(route.request().headers().authorization).toBe('Bearer synthetic-access-token');
    const requestURL = new URL(route.request().url());
    await response(route, requestURL.pathname.endsWith(`/${amendmentID}`) ? detailResponse : listResponse, { 'content-type': 'application/json' });
  });
  await page.route('**/api/v1/amendments/export.csv**', async (route) => {
    expect(route.request().headers().authorization).toBe('Bearer synthetic-access-token');
    await route.fulfill({ status: 200, headers: { 'content-type': 'text/csv; charset=utf-8' }, body: '\uFEFFid,status\nSYN-2025-001,authorized\n' });
  });
  await page.route('**/api/v1/catalog/**', async (route) => {
    expect(route.request().headers().authorization).toBe('Bearer synthetic-access-token');
    const requestURL = new URL(route.request().url());
    const [kind, resourceID] = requestURL.pathname.split('/').slice(4);
    const catalogItems: Record<string, Record<string, unknown>> = {
      instruments: { id: instrumentID, relation_id: instrumentID, label: 'CONV-TEST-001', kind: 'agreement', namespace: 'r025-synthetic-fixture', related_label: 'Concedente sintético → Município sintético', amount: '50000.00', status: 'active' },
      authors: { id: item.authors[0].id, relation_id: 'b10b0c5c-6c5a-4cb2-90d9-82f6ad933877', label: 'Pessoa de teste', kind: 'person', namespace: 'synthetic', related_label: 'Mandato 2023–atual · PDT', amount: null, status: 'author' },
      transfers: { id: transferID, relation_id: transferID, label: 'SYN-TRANSFER-1', kind: 'transfer', namespace: 'r025-synthetic-fixture', related_label: 'Concedente sintético → Município sintético', amount: '100.00', status: 'reported' },
      events: { id: eventID, relation_id: eventID, label: 'SYN-EVENT-1', kind: 'paid', namespace: 'r025-synthetic-fixture', related_label: 'local / paid', amount: '100.00', status: 'paid', stage: 'paid', phase: 'local' },
    };
    const catalogItem = {
      ...catalogItems[kind], amendment_id: amendmentID, amendment_code: 'SYN-2025-001', budget_year: 2025,
      municipality_ibge: '4207304', date: '2026-02-02T00:00:00Z', source_id: 'R025-SYNTHETIC', source_observation_id: sourceObservationID,
    };
    expect(catalogItem.id).toBeTruthy();
    expect(resourceID === undefined || resourceID === catalogItem.id).toBe(true);
    await response(route, { kind, items: [catalogItem], next_cursor: '', as_of: asOf }, { 'content-type': 'application/json' });
  });
}

test('OIDC login, URL filters, API values, drilldown, keyboard, and accessible states', async ({ page }) => {
  await configureOIDC(page);
  await configureAPI(page);

  await page.goto('/overview?uf=SC&exercise_from=2025&exercise_to=2025');
  await expect(page.getByRole('heading', { name: 'Entrar no RECURSUS' })).toBeVisible();
  await page.getByRole('button', { name: 'Entrar com minha conta' }).click();
  await page.waitForURL((url) => url.pathname === '/overview' && url.searchParams.get('uf') === 'SC');

  await expect(page.getByRole('heading', { name: 'Visão geral' })).toBeVisible();
  await expect(page.getByRole('article', { name: /Autorizado/ }).getByText('R$ 125.000,00')).toBeVisible();
  await expect(page.getByText('Sem dados para este recorte').first()).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Valores por etapa' })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Valor autorizado por dimensão' })).toBeVisible();
  await expect(page.getByRole('table', { name: 'Valores autorizados por exercício' })).toContainText('R$ 125.000,00');
  await expect(page.getByText('Área não classificada').first()).toBeVisible();

  await page.getByLabel('UF').selectOption('RS');
  await expect(page).toHaveURL(/uf=RS/);
  await expect(page).toHaveURL(/exercise_from=2025/);
  await expect(page.getByRole('link', { name: 'Emendas', exact: true })).toHaveAttribute('href', '/amendments?exercise_from=2025&exercise_to=2025&uf=RS');

  const overviewAccessibility = await new AxeBuilder({ page }).analyze();
  expect(overviewAccessibility.violations).toEqual([]);

  await page.setViewportSize({ width: 390, height: 844 });
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
  await page.setViewportSize({ width: 1440, height: 1000 });

  await page.getByRole('link', { name: /Ver lista completa/ }).click();
  await expect(page).toHaveURL(/\/amendments\?exercise_from=2025&exercise_to=2025&uf=RS/);
  await expect(page.getByRole('heading', { name: 'Emendas' })).toBeVisible();
  await page.getByRole('link', { name: /SYN-2025-001/ }).click();
  await expect(page).toHaveURL(new RegExp(`/amendments/${amendmentID}`));
  await expect(page.getByRole('heading', { name: 'SYN-2025-001' })).toBeVisible();
  await expect(page.getByText('Hospital municipal').first()).toBeVisible();
  await expect(page.getByRole('cell', { name: 'R$ 50.000,00' })).toBeVisible();

  const detailAccessibility = await new AxeBuilder({ page }).analyze();
  expect(detailAccessibility.violations).toEqual([]);

  await page.keyboard.press('Tab');
  await expect(page.locator('.skip-link')).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(page.locator('#main-content')).toBeFocused();

  await page.getByRole('link', { name: 'Instrumentos', exact: true }).click();
  await expect(page).toHaveURL(/\/agreements\?/);
  await expect(page.getByRole('heading', { name: 'Instrumentos e convênios' })).toBeVisible();
  await page.getByRole('link', { name: /CONV-TEST-001/ }).click();
  await expect(page.getByRole('heading', { name: 'Instrumentos e convênios: detalhe' })).toBeVisible();
  await page.getByRole('link', { name: /SYN-2025-001/ }).click();
  await expect(page).toHaveURL(new RegExp(`/amendments/${amendmentID}.*#instrument-${instrumentID}$`));
  await expect(page.locator(`#instrument-${instrumentID}`)).toBeVisible();

  await page.getByRole('link', { name: 'Transferências', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Transferências' })).toBeVisible();
  await page.getByRole('link', { name: 'Execução', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Execução financeira' })).toBeVisible();
  await page.getByRole('link', { name: 'Autores', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Autores' })).toBeVisible();

  await page.goto('/agreements?uf=SC&status=active');
  await expect(page.getByRole('heading', { name: 'Instrumentos e convênios' })).toBeVisible();
  await expect(page).toHaveURL('/agreements?uf=SC&status=active');
  await page.getByRole('link', { name: 'Autores', exact: true }).click();
  await expect(page).toHaveURL('/authors?uf=SC');
  await page.getByRole('link', { name: 'Emendas', exact: true }).click();
  await page.getByRole('button', { name: 'Exportar CSV' }).click();
  await expect(page.getByText(/O CSV dos filtros atuais foi baixado/)).toBeVisible();

  await page.getByRole('button', { name: 'Sair' }).click();
  await expect(page).toHaveURL(/\/login$/);
  await expect(page.getByRole('heading', { name: 'Entrar no RECURSUS' })).toBeVisible();
  await expect(page.getByRole('alert')).toHaveCount(0);
});

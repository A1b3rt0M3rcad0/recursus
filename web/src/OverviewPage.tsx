import { useEffect, useMemo, useState } from 'react';
import { ApiError, getAmendments, getSummary, getSummarySeries, type Amendment, type AmountMetric, type SummaryResponse, type SummarySeriesResponse } from './api';
import { completenessLabel } from './money';
import { formatAmount } from './money';
import { filtersToSearch, type DashboardFilters } from './filters';
import { useDashboardFilters } from './useDashboardFilters';

type Resource<T> =
  | { status: 'loading' }
  | { status: 'error'; error: unknown }
  | { status: 'ready'; value: T };

type AmountMetricKey = 'authorized' | 'destined' | 'origin_paid' | 'local_received' | 'local_paid' | 'estimated_balance';

const metricCards: { key: AmountMetricKey; label: string }[] = [
  { key: 'authorized', label: 'Autorizado' },
  { key: 'destined', label: 'Destinado' },
  { key: 'origin_paid', label: 'Repassado na origem' },
  { key: 'local_received', label: 'Recebido localmente' },
  { key: 'local_paid', label: 'Executado localmente' },
  { key: 'estimated_balance', label: 'Saldo estimado' },
];

const exerciseYears = Array.from({ length: 12 }, (_, index) => String(new Date().getUTCFullYear() - index));

function formatDate(value: string): string {
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return 'Data de atualização não informada';
  return `${new Intl.DateTimeFormat('pt-BR', { dateStyle: 'medium', timeStyle: 'short', timeZone: 'UTC' }).format(date)} UTC`;
}

function formatCount(value: number): string {
  return new Intl.NumberFormat('pt-BR', { maximumFractionDigits: 0 }).format(value);
}

function amountMetric(value?: AmountMetric): AmountMetric {
  return value ?? { value: null, currency: 'BRL', completeness: 'unknown', known_records: 0, eligible_records: 0, attribution: 'unknown' };
}

function amountInMinorUnits(value: string | null): bigint | null {
  if (!value || !/^-?\d+(?:\.\d{1,2})?$/.test(value)) return null;
  const negative = value.startsWith('-');
  const [whole, fraction = ''] = (negative ? value.slice(1) : value).split('.');
  const result = BigInt(whole) * 100n + BigInt(fraction.padEnd(2, '0'));
  return negative ? -result : result;
}

function coverageText(metric: AmountMetric): string {
  if (metric.eligible_records <= 0) return 'Cobertura não informada';
  return `${formatCount(metric.known_records)} de ${formatCount(metric.eligible_records)} registros com valor conhecido`;
}

function displayAmendmentCode(amendment: Amendment): string {
  return amendment.official_code || amendment.provisional_key || 'Código não informado';
}

function updateParams(filters: DashboardFilters, pathname: string): string {
  return `${pathname}${filtersToSearch(filters)}`;
}

function MetricCard({ label, metric }: { label: string; metric: AmountMetric }) {
  const completeness = completenessLabel(metric.completeness);
  const isUnknown = metric.value === null;

  return (
    <article className={`metric-card${isUnknown ? ' metric-card--unknown' : ''}`} aria-label={`${label}: ${formatAmount(metric.value, metric.currency || 'BRL')}`}>
      <h3>{label}</h3>
      <p className="metric-value">{formatAmount(metric.value, metric.currency || 'BRL')}</p>
      <p className={`coverage-pill coverage-pill--${metric.completeness}`}>
        <span aria-hidden="true" className="coverage-mark">{metric.completeness === 'complete' ? '✓' : metric.completeness === 'partial' ? '◒' : '?'}</span>
        {completeness}
      </p>
      <p className="metric-coverage">{coverageText(metric)}</p>
    </article>
  );
}

function StageChart({ summary }: { summary: SummaryResponse }) {
  const stages = metricCards.map(({ key, label }) => ({ label, metric: amountMetric(summary.metrics[key]) }));
  const values = stages.map(({ metric }) => amountInMinorUnits(metric.value)).filter((value): value is bigint => value !== null);
  const maximum = values.reduce((current, value) => {
    const magnitude = value < 0n ? -value : value;
    return magnitude > current ? magnitude : current;
  }, 0n);

  return (
    <figure className="chart-card">
      <figcaption>
        <div>
          <p className="section-kicker">Visão financeira</p>
          <h2>Valores por etapa</h2>
        </div>
        <p className="chart-caption">Cada barra mostra o valor reportado pela API para o mesmo recorte.</p>
      </figcaption>
      <div className="stage-chart" role="img" aria-label="Gráfico de valores financeiros por etapa; dados ausentes aparecem identificados como desconhecidos">
        {stages.map(({ label, metric }) => {
          const value = amountInMinorUnits(metric.value);
          const magnitude = value === null ? 0n : value < 0n ? -value : value;
          const rawWidth = magnitude > 0n && maximum > 0n ? Number((magnitude * 50n) / maximum) : 0;
          const width = magnitude > 0n ? Math.max(1, rawWidth) : 0;
          return (
            <div className="chart-row" key={label}>
              <span className="chart-label">{label}</span>
              <div className="chart-track" aria-hidden="true">
                {value === null ? <span className="chart-unknown">Sem dados</span> : <span className={`chart-fill${value < 0n ? ' chart-fill--negative' : ' chart-fill--positive'}`} style={{ width: `${width}%` }} />}
              </div>
              <span className="chart-value">{formatAmount(metric.value, metric.currency || 'BRL')}</span>
            </div>
          );
        })}
      </div>
      <table className="sr-only">
        <caption>Valores por etapa do fluxo financeiro</caption>
        <thead><tr><th scope="col">Etapa</th><th scope="col">Valor</th><th scope="col">Cobertura</th></tr></thead>
        <tbody>{stages.map(({ label, metric }) => <tr key={label}><th scope="row">{label}</th><td>{formatAmount(metric.value, metric.currency || 'BRL')}</td><td>{coverageText(metric)}</td></tr>)}</tbody>
      </table>
    </figure>
  );
}

const seriesDimensions = [
  { key: 'year', heading: 'por exercício', description: 'O exercício do orçamento informado pela fonte.' },
  { key: 'origin', heading: 'por esfera de origem', description: 'A esfera que destinou o recurso.' },
  { key: 'area', heading: 'por área funcional', description: 'Área funcional não disponível no cadastro canônico aparece sem classificação.' },
] as const;

function SeriesPanel({ data, onRetry }: { data: Resource<SummarySeriesResponse>; onRetry: () => void }) {
  if (data.status === 'loading') return <section className="state-panel" aria-busy="true" aria-live="polite"><span className="loading-dot" aria-hidden="true" />Carregando séries por exercício, origem e área…</section>;
  if (data.status === 'error') return (
    <section className="state-panel state-panel--error" role="alert">
      <div><p className="section-kicker">Séries indisponíveis</p><h2>Não foi possível carregar as séries</h2><p>Os indicadores principais seguem disponíveis. Tente carregar as séries novamente.</p></div>
      <div className="state-actions"><button className="button button--primary" onClick={onRetry}>Tentar novamente</button></div>
    </section>
  );

  return (
    <section className="series-section" aria-labelledby="series-title">
      <div className="section-heading"><div><p className="section-kicker">Distribuição do recorte</p><h2 id="series-title">Valor autorizado por dimensão</h2></div><span className="result-count">Séries da API</span></div>
      <div className="series-grid">
        {seriesDimensions.map(({ key, heading, description }) => {
          const points = data.value.items.filter((point) => point.dimension === key);
          const values = points.map((point) => amountInMinorUnits(point.authorized.value)).filter((value): value is bigint => value !== null);
          const maximum = values.reduce((current, value) => {
            const magnitude = value < 0n ? -value : value;
            return magnitude > current ? magnitude : current;
          }, 0n);
          return (
            <figure className="chart-card series-card" key={key}>
              <figcaption><div><p className="section-kicker">{heading}</p><h3>Emendas agrupadas</h3></div><p className="chart-caption">{description}</p></figcaption>
              {points.length === 0 ? <p className="series-empty">Não há registros agrupados neste recorte.</p> : (
                <div className="series-chart" role="img" aria-label={`Gráfico de valor autorizado ${heading}`}>
                  {points.map((point) => {
                    const amount = amountInMinorUnits(point.authorized.value);
                    const magnitude = amount === null ? 0n : amount < 0n ? -amount : amount;
                    const rawWidth = magnitude > 0n && maximum > 0n ? Number((magnitude * 100n) / maximum) : 0;
                    const width = magnitude > 0n ? Math.max(1, rawWidth) : 0;
                    return <div className="series-row" key={`${point.dimension}:${point.key}`}>
                      <span className="chart-label">{point.label}</span>
                      <div className="series-track" aria-hidden="true">{amount === null ? <span className="chart-unknown">Sem dados</span> : <span className={`series-fill${amount < 0n ? ' series-fill--negative' : ''}`} style={{ width: `${width}%` }} />}</div>
                      <span className="chart-value">{formatAmount(point.authorized.value, point.authorized.currency || 'BRL')}</span>
                    </div>;
                  })}
                </div>
              )}
              <table className="sr-only">
                <caption>Valores autorizados {heading}</caption>
                <thead><tr><th scope="col">Grupo</th><th scope="col">Emendas</th><th scope="col">Autorizado</th><th scope="col">Destinado</th><th scope="col">Cobertura autorizada</th></tr></thead>
                <tbody>{points.map((point) => <tr key={`${point.dimension}:${point.key}`}><th scope="row">{point.label}</th><td>{formatCount(point.amendment_count)}</td><td>{formatAmount(point.authorized.value, point.authorized.currency || 'BRL')}</td><td>{formatAmount(point.destined.value, point.destined.currency || 'BRL')}</td><td>{coverageText(point.authorized)}</td></tr>)}</tbody>
              </table>
            </figure>
          );
        })}
      </div>
      <p className="series-note">A área funcional não existe como classificação no cadastro atual; por isso a série mostra “Área não classificada” sem inferir a partir do objeto da emenda.</p>
    </section>
  );
}

function LoadingPanel() {
  return <section className="state-panel" aria-busy="true" aria-live="polite"><span className="loading-dot" aria-hidden="true" />Carregando dados do recorte…</section>;
}

function ErrorPanel({ error, onRetry, onSignIn }: { error: unknown; onRetry: () => void; onSignIn: () => void }) {
  const status = error instanceof ApiError ? error.status : 0;
  const message = status === 401
    ? 'Sua sessão expirou ou não foi reconhecida. Entre novamente para consultar os dados.'
    : status === 403
      ? 'Seu perfil não tem o escopo de leitura de recursos para este recorte.'
      : 'Não foi possível carregar esta consulta. Tente novamente.';

  return (
    <section className="state-panel state-panel--error" role="alert">
      <div><p className="section-kicker">Consulta indisponível</p><h2>Não foi possível abrir o painel</h2><p>{message}</p></div>
      <div className="state-actions">
        {status === 401 ? <button className="button button--primary" onClick={onSignIn}>Entrar novamente</button> : status !== 403 && <button className="button button--primary" onClick={onRetry}>Tentar novamente</button>}
      </div>
    </section>
  );
}

export function FilterBar({ filters, onChange, onClear, statusOptions }: { filters: DashboardFilters; onChange: (changes: DashboardFilters) => void; onClear: () => void; statusOptions?: { value: string; label: string }[] }) {
  const selectedExercise = filters.exercise_from && filters.exercise_from === filters.exercise_to ? filters.exercise_from : '';
  const [query, setQuery] = useState(filters.query ?? '');
  const [municipality, setMunicipality] = useState(filters.municipality_ibge ?? '');

  useEffect(() => setQuery(filters.query ?? ''), [filters.query]);
  useEffect(() => setMunicipality(filters.municipality_ibge ?? ''), [filters.municipality_ibge]);

  return (
    <section className="filter-panel" aria-label="Filtros do painel">
      <form className="filter-grid" onSubmit={(event) => { event.preventDefault(); onChange({ query }); }}>
        <label className="filter-field filter-field--wide">
          <span>Buscar</span>
          <input type="search" value={query} onChange={(event) => setQuery(event.target.value)} placeholder="Objeto, beneficiário ou código" />
        </label>
        <label className="filter-field">
          <span>Exercício</span>
          <select value={selectedExercise} onChange={(event) => onChange({ exercise_from: event.target.value, exercise_to: event.target.value })}>
            <option value="">Todos</option>
            {exerciseYears.map((year) => <option key={year} value={year}>{year}</option>)}
          </select>
        </label>
        <label className="filter-field">
          <span>UF</span>
          <select value={filters.uf ?? ''} onChange={(event) => onChange({ uf: event.target.value })}>
            <option value="">Todas</option>
            {['AC', 'AL', 'AM', 'AP', 'BA', 'CE', 'DF', 'ES', 'GO', 'MA', 'MG', 'MS', 'MT', 'PA', 'PB', 'PE', 'PI', 'PR', 'RJ', 'RN', 'RO', 'RR', 'RS', 'SC', 'SE', 'SP', 'TO'].map((uf) => <option key={uf} value={uf}>{uf}</option>)}
          </select>
        </label>
        <label className="filter-field">
          <span>Município IBGE</span>
          <input inputMode="numeric" pattern="[0-9]{7}" maxLength={7} value={municipality} aria-invalid={municipality.length > 0 && municipality.length !== 7} aria-describedby="municipality-help" onChange={(event) => {
            const value = event.target.value.replace(/\D/g, '').slice(0, 7);
            setMunicipality(value);
            if (value.length === 7 || value === '') onChange({ municipality_ibge: value });
          }} placeholder="7 dígitos" />
          <small id="municipality-help" className="filter-hint">{municipality.length > 0 && municipality.length !== 7 ? 'Digite os sete dígitos para aplicar o filtro.' : 'Código IBGE com sete dígitos.'}</small>
        </label>
        <label className="filter-field">
          <span>Origem</span>
          <select value={filters.origin_sphere ?? ''} onChange={(event) => onChange({ origin_sphere: event.target.value })}>
            <option value="">Todas</option><option value="federal">Federal</option><option value="state">Estadual</option><option value="municipal">Municipal</option>
          </select>
        </label>
        <details className="filter-advanced">
          <summary>Mais filtros</summary>
          <div className="filter-advanced-grid">
            <label className="filter-field"><span>Exercício inicial</span><input type="number" min="1800" max="9999" value={filters.exercise_from ?? ''} onChange={(event) => onChange({ exercise_from: event.target.value })} /></label>
            <label className="filter-field"><span>Exercício final</span><input type="number" min="1800" max="9999" value={filters.exercise_to ?? ''} onChange={(event) => onChange({ exercise_to: event.target.value })} /></label>
            <label className="filter-field"><span>Status</span><select value={filters.status ?? ''} onChange={(event) => onChange({ status: event.target.value })}><option value="">Todos</option>{(statusOptions ?? [
              { value: 'proposed', label: 'Proposta' }, { value: 'authorized', label: 'Autorizada' }, { value: 'blocked', label: 'Bloqueada' }, { value: 'cancelled', label: 'Cancelada' }, { value: 'unknown', label: 'Desconhecida' },
            ]).map((status) => <option value={status.value} key={status.value}>{status.label}</option>)}</select></label>
            <label className="filter-field"><span>Tipo de emenda</span><input value={filters.amendment_type ?? ''} onChange={(event) => onChange({ amendment_type: event.target.value })} /></label>
            <label className="filter-field"><span>Beneficiário</span><input value={filters.beneficiary ?? ''} onChange={(event) => onChange({ beneficiary: event.target.value })} /></label>
            <label className="filter-field"><span>Órgão</span><input value={filters.organization ?? ''} onChange={(event) => onChange({ organization: event.target.value })} /></label>
            <label className="filter-field"><span>Objeto</span><input value={filters.object ?? ''} onChange={(event) => onChange({ object: event.target.value })} /></label>
            <label className="filter-field"><span>ID do autor</span><input value={filters.author_id ?? ''} onChange={(event) => onChange({ author_id: event.target.value })} /></label>
            <label className="filter-field"><span>Fonte</span><input value={filters.source_id ?? ''} onChange={(event) => onChange({ source_id: event.target.value })} /></label>
            <label className="filter-field"><span>Período inicial</span><input type="date" value={filters.period_from ?? ''} onChange={(event) => {
              const from = event.target.value;
              const to = !from ? '' : filters.period_to && filters.period_to >= from ? filters.period_to : from;
              onChange({ period_from: from, period_to: to });
            }} /></label>
            <label className="filter-field"><span>Período final</span><input type="date" value={filters.period_to ?? ''} onChange={(event) => {
              const to = event.target.value;
              const from = !to ? '' : filters.period_from && filters.period_from <= to ? filters.period_from : to;
              onChange({ period_from: from, period_to: to });
            }} /></label>
            <label className="filter-field"><span>Atualizado desde</span><input type="date" value={filters.updated_since?.slice(0, 10) ?? ''} onChange={(event) => onChange({ updated_since: event.target.value ? new Date(`${event.target.value}T00:00:00.000Z`).toISOString() : '' })} /></label>
          </div>
        </details>
        <button className="button button--quiet filter-reset" type="button" onClick={() => { setMunicipality(''); onClear(); }}>Limpar filtros</button>
        <button className="button button--primary filter-submit" type="submit">Aplicar busca</button>
      </form>
    </section>
  );
}

export function RecentAmendments({ data, filters, onRetry, onSignIn }: { data: Resource<Awaited<ReturnType<typeof getAmendments>>>; filters: DashboardFilters; onRetry?: () => void; onSignIn?: () => void }) {
  if (data.status === 'loading') return <LoadingPanel />;
  if (data.status === 'error') {
    const status = data.error instanceof ApiError ? data.error.status : 0;
    const message = status === 401
      ? 'Sua sessão expirou ou não foi reconhecida. Entre novamente para consultar as emendas.'
      : status === 403
        ? 'Seu perfil não tem o escopo de leitura de recursos para este recorte.'
        : 'Tente novamente depois de atualizar a consulta.';
    const signInRequired = status === 401;
    const action = signInRequired ? onSignIn : status === 403 ? undefined : onRetry;
    return <section className="state-panel state-panel--error" role="alert"><div><h2>Emendas indisponíveis</h2><p>{message}</p></div>{action && <button className="button button--primary" onClick={action}>{signInRequired ? 'Entrar novamente' : 'Tentar novamente'}</button>}</section>;
  }
  if (data.value.items.length === 0) return <section className="state-panel state-panel--empty"><p className="section-kicker">Nenhum resultado</p><h2>Nenhuma emenda neste recorte</h2><p>Altere os filtros para consultar outro conjunto de dados.</p></section>;

  return (
    <div className="table-wrap">
      <table className="amendment-table">
        <caption className="sr-only">Emendas encontradas para os filtros selecionados</caption>
        <thead><tr><th scope="col">Emenda</th><th scope="col">Exercício</th><th scope="col">Origem</th><th scope="col">Autores</th><th scope="col">Beneficiários</th><th scope="col">Municípios</th><th scope="col">Autorizado</th><th scope="col">Destinado</th><th scope="col">Status</th><th scope="col">Fontes</th></tr></thead>
        <tbody>{data.value.items.map((item) => (
          <tr key={item.id}>
            <th scope="row"><a className="table-link" href={updateParams(filters, `/amendments/${encodeURIComponent(item.id)}`)}>{displayAmendmentCode(item)}<span className="sr-only">, abrir detalhes</span></a><small>{item.object_original || 'Objeto não informado'}</small></th>
            <td>{item.budget_year || 'Não informado'}</td><td>{item.origin_jurisdiction || item.origin_sphere || 'Não informada'}</td>
            <td>{item.authors.length ? item.authors.map((author) => author.name).join(', ') : 'Não informado'}</td>
            <td>{item.allocations.map((allocation) => allocation.beneficiary_name).filter((name): name is string => Boolean(name)).join(', ') || 'Não informado'}</td>
            <td>{item.allocations.map((allocation) => allocation.municipality_name || allocation.municipality_ibge).filter((name): name is string => Boolean(name)).join(', ') || 'Não informado'}</td>
            <td>{formatAmount(item.authorized_amount, 'BRL')}</td><td>{formatAmount(item.destined_amount, 'BRL')}</td><td><span className="status-chip">{item.status || 'Não informado'}</span></td>
            <td>{item.sources.length ? item.sources.join(', ') : 'Não informada'}</td>
          </tr>
        ))}</tbody>
      </table>
      <p className="table-footnote">Mostrando {formatCount(data.value.items.length)} de {formatCount(data.value.total)} registros. Use a busca e os filtros para refinar o recorte.</p>
    </div>
  );
}

function CoveragePanel({ summary }: { summary: SummaryResponse }) {
  const coverage = summary.coverage;
  const counts = [
    { label: 'Repasses na origem', complete: coverage.origin_paid_complete_allocations, partial: coverage.origin_paid_partial_allocations, unknown: coverage.origin_paid_unknown_allocations },
    { label: 'Recebimento local', complete: coverage.received_complete_allocations, partial: coverage.received_partial_allocations, unknown: coverage.received_unknown_allocations },
    { label: 'Execução local', complete: coverage.paid_complete_allocations, partial: coverage.paid_partial_allocations, unknown: coverage.paid_unknown_allocations },
  ];

  return (
    <section className="coverage-card" aria-labelledby="coverage-title">
      <div className="section-heading"><div><p className="section-kicker">Qualidade do dado</p><h2 id="coverage-title">Cobertura neste recorte</h2></div><span className="coverage-total">{formatCount(coverage.eligible_allocations)} elegíveis</span></div>
      <div className="coverage-grid">
        {counts.map((item) => <div className="coverage-row" key={item.label}><h3>{item.label}</h3><p><strong>{formatCount(item.complete)}</strong> completas <span aria-hidden="true">·</span> <strong>{formatCount(item.partial)}</strong> parciais <span aria-hidden="true">·</span> <strong>{formatCount(item.unknown)}</strong> desconhecidas</p></div>)}
      </div>
      <p className="coverage-note">Desconhecido significa que a fonte não informou um valor confiável para o estágio; não representa valor zero.</p>
    </section>
  );
}

export function OverviewPage({ accessToken, onSignIn }: { accessToken: string; onSignIn: () => void }) {
  const { filters, updateFilters, clearFilters } = useDashboardFilters();
  const query = useMemo(() => filtersToSearch(filters), [filters]);
  const [retry, setRetry] = useState(0);
  const [summary, setSummary] = useState<Resource<SummaryResponse>>({ status: 'loading' });
  const [series, setSeries] = useState<Resource<SummarySeriesResponse>>({ status: 'loading' });
  const [amendments, setAmendments] = useState<Resource<Awaited<ReturnType<typeof getAmendments>>>>({ status: 'loading' });

  useEffect(() => {
    const controller = new AbortController();
    setSummary({ status: 'loading' });
    setSeries({ status: 'loading' });
    setAmendments({ status: 'loading' });

    void getSummary(accessToken, filters, controller.signal)
      .then((value) => setSummary({ status: 'ready', value }))
      .catch((error: unknown) => { if (!controller.signal.aborted) setSummary({ status: 'error', error }); });
    void getSummarySeries(accessToken, filters, controller.signal)
      .then((value) => setSeries({ status: 'ready', value }))
      .catch((error: unknown) => { if (!controller.signal.aborted) setSeries({ status: 'error', error }); });
    void getAmendments(accessToken, filters, { signal: controller.signal, limit: 10 })
      .then((value) => setAmendments({ status: 'ready', value }))
      .catch((error: unknown) => { if (!controller.signal.aborted) setAmendments({ status: 'error', error }); });

    return () => controller.abort();
  }, [accessToken, filters, query, retry]);

  if (summary.status === 'loading') return <LoadingPanel />;
  if (summary.status === 'error') return <ErrorPanel error={summary.error} onRetry={() => setRetry((value) => value + 1)} onSignIn={onSignIn} />;
  if (amendments.status === 'error' && amendments.error instanceof ApiError && amendments.error.status === 401) {
    return <ErrorPanel error={amendments.error} onRetry={() => setRetry((value) => value + 1)} onSignIn={onSignIn} />;
  }
  if (series.status === 'error' && series.error instanceof ApiError && (series.error.status === 401 || series.error.status === 403)) {
    return <ErrorPanel error={series.error} onRetry={() => setRetry((value) => value + 1)} onSignIn={onSignIn} />;
  }

  const snapshot = summary.value;
  return (
    <>
      <header className="page-heading">
        <div><p className="section-kicker">Painel de recursos públicos</p><h1>Visão geral</h1><p className="page-description">Acompanhe valores e qualidade da informação no mesmo recorte de consulta.</p></div>
        <p className="data-as-of"><span className="live-dot" aria-hidden="true" />Atualizado em <strong>{formatDate(snapshot.as_of)}</strong></p>
      </header>

      <FilterBar filters={filters} onChange={updateFilters} onClear={clearFilters} />

      {snapshot.total === 0 && <section className="notice notice--empty" role="status"><strong>Não há emendas para este recorte.</strong><span>Os indicadores abaixo continuam refletindo o que a API informou; campos ausentes seguem como desconhecidos.</span></section>}

      <section aria-labelledby="metrics-title" className="metrics-section">
        <div className="section-heading"><div><p className="section-kicker">Resumo do recorte</p><h2 id="metrics-title">Indicadores financeiros</h2></div><span className="result-count">{formatCount(snapshot.total)} emendas encontradas</span></div>
        <div className="metric-grid">{metricCards.map(({ key, label }) => <MetricCard key={key} label={label} metric={amountMetric(snapshot.metrics[key])} />)}</div>
      </section>

      <div className="overview-grid">
        <StageChart summary={snapshot} />
        <CoveragePanel summary={snapshot} />
      </div>

      <SeriesPanel data={series} onRetry={() => setRetry((value) => value + 1)} />

      <section className="recent-section" aria-labelledby="recent-title">
        <div className="section-heading"><div><p className="section-kicker">Drilldown</p><h2 id="recent-title">Emendas do recorte</h2></div><a className="text-link" href={updateParams(filters, '/amendments')}>Ver lista completa <span aria-hidden="true">→</span></a></div>
        <RecentAmendments data={amendments} filters={filters} onRetry={() => setRetry((value) => value + 1)} onSignIn={onSignIn} />
      </section>
    </>
  );
}

export type AmendmentListResource = Resource<Awaited<ReturnType<typeof getAmendments>>>;

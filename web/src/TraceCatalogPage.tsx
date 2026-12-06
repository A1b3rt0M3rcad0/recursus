import { useEffect, useMemo, useState } from 'react';
import { ApiError, getTraceCatalog, type TraceCatalogKind, type TraceCatalogResponse } from './api';
import { FilterBar } from './OverviewPage';
import { filtersToSearch, filtersToSearchWithoutStatus } from './filters';
import { useDashboardFilters } from './useDashboardFilters';
import { formatAmount } from './money';

type Resource<T> = { status: 'loading' } | { status: 'error'; error: unknown } | { status: 'ready'; value: T };

type CatalogConfig = {
  kind: TraceCatalogKind;
  path: string;
  title: string;
  description: string;
  statuses: { value: string; label: string }[];
  dateLabel: string;
};

const catalogConfigs: Record<TraceCatalogKind, CatalogConfig> = {
  instruments: {
    kind: 'instruments', path: '/agreements', title: 'Instrumentos e convênios',
    description: 'Acompanhe instrumentos, valores informados e vínculos com emendas e alocações.',
    statuses: [
      { value: 'proposed', label: 'Proposto' }, { value: 'signed', label: 'Assinado' }, { value: 'active', label: 'Ativo' },
      { value: 'expired', label: 'Vencido' }, { value: 'closed', label: 'Encerrado' }, { value: 'cancelled', label: 'Cancelado' }, { value: 'unknown', label: 'Desconhecido' },
    ], dateLabel: 'Vigência',
  },
  authors: {
    kind: 'authors', path: '/authors', title: 'Autores',
    description: 'Consulte autoria e mandatos vinculados às emendas no recorte selecionado.',
    statuses: [], dateLabel: 'Mandato',
  },
  transfers: {
    kind: 'transfers', path: '/transfers', title: 'Transferências',
    description: 'Consulte parcelas, datas, valores reportados e a relação com as emendas.',
    statuses: [], dateLabel: 'Data da transferência',
  },
  events: {
    kind: 'events', path: '/financial', title: 'Execução financeira',
    description: 'Consulte eventos por fase e estágio sem somar valores de etapas diferentes.',
    statuses: [
      { value: 'planned', label: 'Planejado' }, { value: 'committed', label: 'Empenhado' }, { value: 'liquidated', label: 'Liquidado' },
      { value: 'paid', label: 'Pago' }, { value: 'received', label: 'Recebido' }, { value: 'reversed', label: 'Estornado' }, { value: 'unknown', label: 'Desconhecido' },
    ], dateLabel: 'Data do evento',
  },
};

function showField(value: string | number | null | undefined): string {
  if (value === null || value === undefined || value === '') return 'Não informado';
  return String(value);
}

function formatDate(value: string | null | undefined): string {
  if (!value) return 'Não informada';
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : new Intl.DateTimeFormat('pt-BR', { dateStyle: 'medium', timeZone: 'UTC' }).format(date);
}

function traceAnchor(kind: TraceCatalogKind, id: string): string {
  const prefixes: Record<TraceCatalogKind, string> = { instruments: 'instrument', authors: 'author', transfers: 'transfer', events: 'event' };
  return `${prefixes[kind]}-${id}`;
}

function CatalogRows({ value, config, filters }: { value: TraceCatalogResponse; config: CatalogConfig; filters: ReturnType<typeof useDashboardFilters>['filters'] }) {
  if (value.items.length === 0) return <section className="state-panel state-panel--empty"><p className="section-kicker">Nenhum resultado</p><h2>Nenhum registro neste recorte</h2><p>Ajuste os filtros para consultar outros dados publicados.</p></section>;
  return (
    <div className="table-wrap">
      <table className="amendment-table">
        <caption className="sr-only">{config.title} encontrados para os filtros selecionados</caption>
        <thead><tr><th scope="col">Registro</th><th scope="col">Tipo / namespace</th><th scope="col">Emenda</th><th scope="col">Município</th><th scope="col">Status / fase</th><th scope="col">{config.dateLabel}</th><th scope="col">Valor informado</th><th scope="col">Fonte</th></tr></thead>
        <tbody>{value.items.map((item) => (
          <tr key={item.relation_id}>
            <th scope="row"><a className="table-link" href={`${config.path}/${encodeURIComponent(item.id)}${filtersToSearch(filters)}`}>{showField(item.label)}<span className="sr-only">, abrir detalhes</span></a><small>{showField(item.related_label)}</small></th>
            <td>{showField(item.kind)} · {showField(item.namespace)}</td>
            <td><a href={`/amendments/${encodeURIComponent(item.amendment_id)}${filtersToSearchWithoutStatus(filters)}#${traceAnchor(config.kind, item.id)}`}>{showField(item.amendment_code)} · {showField(item.budget_year)}</a></td>
            <td>{showField(item.municipality_ibge)}</td>
            <td>{showField(item.status)}{item.phase ? ` · ${item.phase}` : ''}{item.stage ? ` · ${item.stage}` : ''}</td>
            <td>{formatDate(item.date)}</td>
            <td>{formatAmount(item.amount ?? null, 'BRL')}</td>
            <td>{showField(item.source_id)}{item.source_observation_id && <small>Obs. {item.source_observation_id}</small>}</td>
          </tr>
        ))}</tbody>
      </table>
    </div>
  );
}

export function TraceCatalogPage({ accessToken, onSignIn, kind, resourceID }: { accessToken: string; onSignIn: () => void; kind: TraceCatalogKind; resourceID?: string }) {
  const config = catalogConfigs[kind];
  const { filters, updateFilters, clearFilters } = useDashboardFilters();
  const query = useMemo(() => filtersToSearchWithoutStatus(filters), [filters]);
  const cursor = new URLSearchParams(window.location.search).get('cursor') ?? '';
  const activeStatus = config.statuses.some((option) => option.value === filters.status) ? filters.status : '';
  const [retry, setRetry] = useState(0);
  const [data, setData] = useState<Resource<TraceCatalogResponse>>({ status: 'loading' });

  useEffect(() => {
    if (filters.status && !activeStatus) updateFilters({ status: '' });
  }, [activeStatus, filters.status, updateFilters]);

  useEffect(() => {
    const controller = new AbortController();
    setData({ status: 'loading' });
    void getTraceCatalog(accessToken, kind, filters, {
      resourceID, status: activeStatus, cursor: resourceID ? undefined : cursor, limit: 50, signal: controller.signal,
    }).then((value) => setData({ status: 'ready', value }))
      .catch((error: unknown) => { if (!controller.signal.aborted) setData({ status: 'error', error }); });
    return () => controller.abort();
  }, [accessToken, activeStatus, cursor, filters, kind, query, resourceID, retry]);

  const listHref = `${config.path}${filtersToSearch(filters)}`;
  const isDetail = Boolean(resourceID);
  const status = data.status === 'error' && data.error instanceof ApiError ? data.error.status : 0;

  return (
    <>
      <header className="page-heading">
        <div><p className="section-kicker">{isDetail ? 'Registro rastreável' : 'Drilldown · dados canônicos'}</p><h1>{isDetail ? `${config.title}: detalhe` : config.title}</h1><p className="page-description">{config.description}</p></div>
        <a className="text-link" href={isDetail ? listHref : `/overview${filtersToSearchWithoutStatus(filters)}`}>{isDetail ? '← Voltar ao catálogo' : '← Voltar à visão geral'}</a>
      </header>
      {!isDetail && <FilterBar filters={filters} onChange={updateFilters} onClear={clearFilters} statusOptions={config.statuses} />}
      <section className="recent-section" aria-labelledby="catalog-title">
        <div className="section-heading"><div><p className="section-kicker">{isDetail ? 'Vínculos e evidências' : 'Dados publicados'}</p><h2 id="catalog-title">{isDetail ? 'Dados do registro' : 'Registros encontrados'}</h2></div>{data.status === 'ready' && <span className="result-count">{data.value.items.length} nesta página</span>}</div>
        {data.status === 'loading' && <section className="state-panel" role="status" aria-busy="true"><span className="loading-dot" aria-hidden="true" />Carregando {config.title.toLocaleLowerCase('pt-BR')}…</section>}
        {data.status === 'error' && <section className="state-panel state-panel--error" role="alert"><div><p className="section-kicker">Catálogo indisponível</p><h2>{status === 404 ? 'Registro não encontrado' : 'Não foi possível carregar os registros'}</h2><p>{status === 401 ? 'Sua sessão expirou. Entre novamente para consultar os dados.' : status === 403 ? 'Seu perfil não tem acesso a este recorte.' : status === 404 ? 'O registro não está disponível no recorte autorizado.' : 'Tente novamente depois de atualizar a consulta.'}</p></div>{status === 401 ? <button className="button button--primary" onClick={onSignIn}>Entrar novamente</button> : status !== 403 && status !== 404 && <button className="button button--primary" onClick={() => setRetry((value) => value + 1)}>Tentar novamente</button>}</section>}
        {data.status === 'ready' && (isDetail
          ? <CatalogDetail value={data.value} config={config} filters={filters} resourceID={resourceID ?? ''} />
          : <CatalogRows value={data.value} config={config} filters={filters} />)}
        {!isDetail && data.status === 'ready' && data.value.next_cursor && <div className="pagination"><p>Exibindo uma página de até 50 registros.</p><a className="button button--secondary" href={`${filtersToSearch(filters)}${filtersToSearch(filters) ? '&' : '?'}cursor=${encodeURIComponent(data.value.next_cursor)}`}>Próxima página <span aria-hidden="true">→</span></a></div>}
      </section>
    </>
  );
}

function CatalogDetail({ value, config, filters, resourceID }: { value: TraceCatalogResponse; config: CatalogConfig; filters: ReturnType<typeof useDashboardFilters>['filters']; resourceID: string }) {
  const returnedItems = value.items.filter((item) => item.id === resourceID);
  if (returnedItems.length === 0) return <section className="state-panel state-panel--empty"><h2>Registro não encontrado</h2><p>O recurso pode estar fora do seu escopo ou não existir no catálogo.</p></section>;
  return <div className="catalog-detail-list">{returnedItems.map((item) => (
    <article className="detail-card" key={item.relation_id} id={traceAnchor(config.kind, item.id)}>
      <div className="section-heading"><div><p className="section-kicker">{showField(item.kind)} · {showField(item.namespace)}</p><h3>{showField(item.label)}</h3></div><span className="status-chip">{showField(item.status)}</span></div>
      <dl className="trace-catalog-details">
        <div><dt>Identificador</dt><dd>{item.id}</dd></div>
        <div><dt>Emenda vinculada</dt><dd><a href={`/amendments/${encodeURIComponent(item.amendment_id)}${filtersToSearchWithoutStatus(filters)}#${traceAnchor(config.kind, item.id)}`}>{showField(item.amendment_code)} · {showField(item.budget_year)}</a></dd></div>
        <div><dt>Município no recorte</dt><dd>{showField(item.municipality_ibge)}</dd></div>
        <div><dt>Tipo / namespace</dt><dd>{showField(item.kind)} · {showField(item.namespace)}</dd></div>
        <div><dt>Fase / estágio</dt><dd>{[item.phase, item.stage].filter(Boolean).join(' · ') || 'Não informado'}</dd></div>
        <div><dt>Data</dt><dd>{formatDate(item.date)}</dd></div>
        <div><dt>Valor informado</dt><dd>{formatAmount(item.amount ?? null, 'BRL')}</dd></div>
        <div><dt>Vínculo relacionado</dt><dd>{showField(item.related_label)}{item.related_id ? ` · ${item.related_id}` : ''}</dd></div>
        <div><dt>Fonte e observação</dt><dd>{showField(item.source_id)}{item.source_observation_id ? ` · ${item.source_observation_id}` : ''}</dd></div>
      </dl>
    </article>
  ))}</div>;
}

import { useEffect, useMemo, useState } from 'react';
import { getAmendments } from './api';
import { FilterBar, RecentAmendments, type AmendmentListResource } from './OverviewPage';
import { filtersToSearch } from './filters';
import { useDashboardFilters } from './useDashboardFilters';

export function AmendmentsPage({ accessToken, onSignIn }: { accessToken: string; onSignIn: () => void }) {
  const { filters, updateFilters, clearFilters } = useDashboardFilters();
  const query = useMemo(() => filtersToSearch(filters), [filters]);
  const [retry, setRetry] = useState(0);
  const [data, setData] = useState<AmendmentListResource>({ status: 'loading' });
  const cursor = new URLSearchParams(window.location.search).get('cursor') ?? '';

  useEffect(() => {
    const controller = new AbortController();
    setData({ status: 'loading' });
    void getAmendments(accessToken, filters, { signal: controller.signal, cursor, limit: 50 })
      .then((value) => setData({ status: 'ready', value }))
      .catch((error: unknown) => { if (!controller.signal.aborted) setData({ status: 'error', error }); });
    return () => controller.abort();
  }, [accessToken, cursor, filters, query, retry]);

  return (
    <>
      <header className="page-heading">
        <div><p className="section-kicker">Drilldown</p><h1>Emendas</h1><p className="page-description">Consulte os registros canônicos com os mesmos filtros da visão geral.</p></div>
        <a className="text-link" href={`/overview${filtersToSearch(filters)}`}>← Voltar à visão geral</a>
      </header>
      <FilterBar filters={filters} onChange={updateFilters} onClear={clearFilters} />
      <section className="recent-section" aria-labelledby="amendments-title">
        <div className="section-heading"><div><p className="section-kicker">Dados canônicos</p><h2 id="amendments-title">Registros encontrados</h2></div>{data.status === 'ready' && <span className="result-count">{new Intl.NumberFormat('pt-BR').format(data.value.total)} emendas</span>}</div>
        <RecentAmendments data={data} filters={filters} onRetry={() => setRetry((value) => value + 1)} onSignIn={onSignIn} />
        {data.status === 'ready' && data.value.next_cursor && <div className="pagination"><p>Exibindo uma página de até 50 registros.</p><a className="button button--secondary" href={`${filtersToSearch(filters)}${filtersToSearch(filters) ? '&' : '?'}cursor=${encodeURIComponent(data.value.next_cursor)}`}>Próxima página <span aria-hidden="true">→</span></a></div>}
      </section>
    </>
  );
}

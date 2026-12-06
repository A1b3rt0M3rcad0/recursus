import { useEffect, useMemo, useState } from 'react';
import { ApiError, exportAmendmentsCSV, getAmendments } from './api';
import { FilterBar, RecentAmendments, type AmendmentListResource } from './OverviewPage';
import { filtersToSearch } from './filters';
import { useDashboardFilters } from './useDashboardFilters';

export function AmendmentsPage({ accessToken, onSignIn }: { accessToken: string; onSignIn: () => void }) {
  const { filters, updateFilters, clearFilters } = useDashboardFilters();
  const query = useMemo(() => filtersToSearch(filters), [filters]);
  const [retry, setRetry] = useState(0);
  const [data, setData] = useState<AmendmentListResource>({ status: 'loading' });
  const [exportState, setExportState] = useState<'idle' | 'loading' | 'ready' | 'error'>('idle');
  const [exportError, setExportError] = useState<unknown>(null);
  const cursor = new URLSearchParams(window.location.search).get('cursor') ?? '';

  useEffect(() => {
    const controller = new AbortController();
    setData({ status: 'loading' });
    void getAmendments(accessToken, filters, { signal: controller.signal, cursor, limit: 50 })
      .then((value) => setData({ status: 'ready', value }))
      .catch((error: unknown) => { if (!controller.signal.aborted) setData({ status: 'error', error }); });
    return () => controller.abort();
  }, [accessToken, cursor, filters, query, retry]);

  const downloadCSV = async () => {
    setExportState('loading');
    setExportError(null);
    try {
      const blob = await exportAmendmentsCSV(accessToken, filters);
      const url = URL.createObjectURL(blob);
      const link = document.createElement('a');
      link.href = url;
      link.download = `emendas-${new Date().toISOString().slice(0, 10)}.csv`;
      document.body.append(link);
      link.click();
      link.remove();
      window.setTimeout(() => URL.revokeObjectURL(url), 0);
      setExportState('ready');
    } catch (error) {
      setExportError(error);
      setExportState('error');
    }
  };

  return (
    <>
      <header className="page-heading">
        <div><p className="section-kicker">Drilldown</p><h1>Emendas</h1><p className="page-description">Consulte os registros canônicos com os mesmos filtros da visão geral.</p></div>
        <div className="page-heading-actions"><button className="button button--secondary" onClick={() => { void downloadCSV(); }} disabled={exportState === 'loading'}>{exportState === 'loading' ? 'Preparando CSV…' : 'Exportar CSV'}</button><a className="text-link" href={`/overview${filtersToSearch(filters)}`}>← Voltar à visão geral</a></div>
      </header>
      {exportState === 'ready' && <p className="notice notice--success" role="status">O CSV dos filtros atuais foi baixado. A API informa a próxima página quando o recorte tiver mais de 100 registros.</p>}
      {exportState === 'error' && <section className="state-panel state-panel--error" role="alert"><div><p className="section-kicker">Exportação indisponível</p><h2>Não foi possível exportar o CSV</h2><p>{exportError instanceof ApiError && exportError.status === 401 ? 'Sua sessão expirou. Entre novamente para exportar.' : exportError instanceof ApiError && exportError.status === 403 ? 'Seu perfil não tem permissão de exportação.' : 'Tente novamente depois de atualizar a consulta.'}</p></div>{exportError instanceof ApiError && exportError.status === 401 ? <button className="button button--primary" onClick={onSignIn}>Entrar novamente</button> : <button className="button button--primary" onClick={() => { void downloadCSV(); }}>Tentar novamente</button>}</section>}
      <FilterBar filters={filters} onChange={updateFilters} onClear={clearFilters} />
      <section className="recent-section" aria-labelledby="amendments-title">
        <div className="section-heading"><div><p className="section-kicker">Dados canônicos</p><h2 id="amendments-title">Registros encontrados</h2></div>{data.status === 'ready' && <span className="result-count">{new Intl.NumberFormat('pt-BR').format(data.value.total)} emendas</span>}</div>
        <RecentAmendments data={data} filters={filters} onRetry={() => setRetry((value) => value + 1)} onSignIn={onSignIn} />
        {data.status === 'ready' && data.value.next_cursor && <div className="pagination"><p>Exibindo uma página de até 50 registros.</p><a className="button button--secondary" href={`${filtersToSearch(filters)}${filtersToSearch(filters) ? '&' : '?'}cursor=${encodeURIComponent(data.value.next_cursor)}`}>Próxima página <span aria-hidden="true">→</span></a></div>}
      </section>
    </>
  );
}

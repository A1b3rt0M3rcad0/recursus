import { useEffect, useState } from 'react';
import { ApiError, getAmendment, type AmendmentDetailResponse } from './api';
import { completenessLabel, formatAmount } from './money';
import { filtersFromSearch, filtersToSearch } from './filters';

type Resource<T> = { status: 'loading' } | { status: 'error'; error: unknown } | { status: 'ready'; value: T };

function showField(value: string | null | undefined): string {
  return value?.trim() ? value : 'Não informado';
}

export function AmendmentDetailPage({ amendmentId, accessToken, onSignIn }: { amendmentId: string; accessToken: string; onSignIn: () => void }) {
  const [data, setData] = useState<Resource<AmendmentDetailResponse>>({ status: 'loading' });
  const [retry, setRetry] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    setData({ status: 'loading' });
    void getAmendment(accessToken, amendmentId, controller.signal)
      .then((value) => setData({ status: 'ready', value }))
      .catch((error: unknown) => { if (!controller.signal.aborted) setData({ status: 'error', error }); });
    return () => controller.abort();
  }, [accessToken, amendmentId, retry]);

  const backToList = `/amendments${filtersToSearch(filtersFromSearch(window.location.search))}`;
  if (data.status === 'loading') return <section className="state-panel" aria-busy="true" aria-live="polite"><span className="loading-dot" aria-hidden="true" />Carregando detalhes…</section>;
  if (data.status === 'error') {
    const status = data.error instanceof ApiError ? data.error.status : 0;
    const retryable = status === 0 || [408, 425, 429, 500, 502, 503, 504].includes(status);
    return <section className="state-panel state-panel--error" role="alert"><div><p className="section-kicker">Detalhe indisponível</p><h1>Não foi possível abrir esta emenda</h1><p>{status === 401 ? 'Sua sessão expirou. Entre novamente para consultar os dados.' : status === 403 ? 'Seu perfil não tem acesso a este recorte.' : 'O registro não está disponível ou a consulta falhou.'}</p></div>{status === 401 && <button className="button button--primary" onClick={onSignIn}>Entrar novamente</button>}{retryable && <button className="button button--primary" onClick={() => setRetry((value) => value + 1)}>Tentar novamente</button>}<a className="text-link" href={backToList}>Voltar para a lista</a></section>;
  }

  const { item, as_of: asOf } = data.value;
  const code = item.official_code || item.provisional_key || 'Código não informado';
  return (
    <>
      <header className="page-heading">
        <div><p className="section-kicker">Detalhe canônico · {item.budget_year || 'Exercício não informado'}</p><h1>{code}</h1><p className="page-description">{showField(item.object_original)}</p></div>
        <a className="text-link" href={backToList}>← Voltar para emendas</a>
      </header>
      <section className="detail-summary" aria-label="Resumo da emenda">
        <div className="detail-stat"><span>Status</span><strong>{showField(item.status)}</strong></div>
        <div className="detail-stat"><span>Origem</span><strong>{showField(item.origin_jurisdiction || item.origin_sphere)}</strong></div>
        <div className="detail-stat"><span>Valor autorizado</span><strong>{formatAmount(item.authorized_amount, 'BRL')}</strong></div>
        <div className="detail-stat"><span>Valor destinado</span><strong>{formatAmount(item.destined_amount, 'BRL')}</strong></div>
      </section>
      <section className="detail-card" aria-labelledby="allocation-title">
        <div className="section-heading"><div><p className="section-kicker">Destinações</p><h2 id="allocation-title">Alocações registradas</h2></div><span className="status-chip">{completenessLabel(item.completeness)}</span></div>
        {item.allocations.length === 0 ? <p className="empty-inline">Nenhuma alocação informada para este registro.</p> : <div className="table-wrap"><table className="amendment-table"><thead><tr><th scope="col">Município</th><th scope="col">UF</th><th scope="col">Papel territorial</th><th scope="col">Objeto</th><th scope="col">Valor alocado</th><th scope="col">Status</th></tr></thead><tbody>{item.allocations.map((allocation) => <tr key={allocation.id}><th scope="row">{showField(allocation.municipality_name || allocation.municipality_ibge)}</th><td>{showField(allocation.uf)}</td><td>{showField(allocation.territory_role)}</td><td>{showField(allocation.object_original)}</td><td>{formatAmount(allocation.allocated_amount, 'BRL')}</td><td>{showField(allocation.status)}</td></tr>)}</tbody></table></div>}
        <p className="table-footnote">Consulta capturada em {new Intl.DateTimeFormat('pt-BR', { dateStyle: 'medium', timeStyle: 'short', timeZone: 'UTC' }).format(new Date(asOf))} UTC.</p>
      </section>
    </>
  );
}

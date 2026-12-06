import { useEffect, useState } from 'react';
import { ApiError, getAmendment, type AmendmentDetailResponse, type AmendmentTrace } from './api';
import { completenessLabel, formatAmount } from './money';
import { filtersFromSearch, filtersToSearch, filtersToSearchWithoutStatus } from './filters';

type Resource<T> = { status: 'loading' } | { status: 'error'; error: unknown } | { status: 'ready'; value: T };

function showField(value: string | null | undefined): string {
  return value?.trim() ? value : 'Não informado';
}

function showDate(value: string | null | undefined): string {
  if (!value) return 'Não informado';
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : new Intl.DateTimeFormat('pt-BR', { dateStyle: 'medium', timeZone: 'UTC' }).format(date);
}

function traceSourceLabel(trace: AmendmentTrace, observationId: string | null | undefined): string {
  if (!observationId) return 'Origem não informada';
  const source = trace.sources.find((item) => item.observation_id === observationId);
  return source ? `${source.source_id}/${source.dataset_id} · município ${source.municipality_ibge || 'não informado'}` : `Evidência ${observationId}`;
}

function TraceEvidence({ trace, entityType, entityID }: { trace: AmendmentTrace; entityType: string; entityID: string }) {
  const documents = trace.documents.filter((item) => item.entity_type === entityType && item.entity_id === entityID);
  if (documents.length === 0) return <>Sem documento vinculado</>;
  return <ul className="inline-documents">{documents.map((document) => <li key={document.id}>{document.url ? <a href={document.url} target="_blank" rel="noreferrer">{document.title}</a> : document.title}</li>)}</ul>;
}

function AmendmentTraceSections({ trace }: { trace: AmendmentTrace }) {
  return (
    <>
      <section className="detail-card" aria-labelledby="instrument-title">
        <div className="section-heading"><div><p className="section-kicker">Destinação → instrumento</p><h2 id="instrument-title">Instrumentos vinculados</h2></div><span className="result-count">{trace.instruments.length}</span></div>
        {trace.instruments.length === 0 ? <p className="empty-inline">Nenhum instrumento está ligado às alocações desta emenda.</p> : trace.instruments.map((instrument) => (
          <article className="detail-card" id={`instrument-${instrument.id}`} key={instrument.id} aria-label={`Instrumento ${instrument.code}`}>
            <div className="section-heading"><div><p className="section-kicker">{showField(instrument.kind)} · {showField(instrument.namespace)}</p><h3>{showField(instrument.code)}</h3><small>{traceSourceLabel(trace, instrument.source_observation_id)}</small></div><span className="status-chip">{showField(instrument.status)}</span></div>
            <p className="page-description">{showField(instrument.object_original)}</p>
            <div className="detail-summary">
              <div className="detail-stat"><span>Concedente</span><strong>{showField(instrument.grantor)}</strong></div>
              <div className="detail-stat"><span>Beneficiário</span><strong>{showField(instrument.grantee)}</strong></div>
              <div className="detail-stat"><span>Valor global</span><strong>{formatAmount(instrument.total_amount, 'BRL')}</strong></div>
              <div className="detail-stat"><span>Repasse previsto</span><strong>{formatAmount(instrument.planned_transfer, 'BRL')}</strong></div>
            </div>
            <h4>Vínculo com alocações</h4>
            {instrument.funding.length === 0 ? <p className="empty-inline">Nenhuma alocação foi atribuída a este instrumento.</p> : <div className="table-wrap"><table className="amendment-table"><thead><tr><th scope="col">Município</th><th scope="col">Alocação</th><th scope="col">Valor atribuído</th><th scope="col">Valor alocado</th><th scope="col">Estado do vínculo</th><th scope="col">Fonte</th></tr></thead><tbody>{instrument.funding.map((funding) => <tr key={funding.id}><td>{showField(funding.municipality_ibge)}</td><td><a href={`#allocation-${funding.allocation_id}`}>{funding.allocation_id}</a></td><td>{formatAmount(funding.attributed_amount, 'BRL')}</td><td>{formatAmount(funding.allocated_amount, 'BRL')}</td><td>{showField(funding.status)}</td><td>{traceSourceLabel(trace, funding.source_observation_id)}</td></tr>)}</tbody></table></div>}
            {instrument.accountability.length > 0 && <><h4>Prestação de contas</h4><ul className="trace-list">{instrument.accountability.map((cycle) => <li key={cycle.id}><div><strong>{cycle.cycle_key}</strong><span>{showField(cycle.status)} · prazo {showDate(cycle.due_at)} · envio {showDate(cycle.submitted_at)}</span></div><small>{traceSourceLabel(trace, cycle.source_observation_id)}</small></li>)}</ul></>}
          </article>
        ))}
      </section>

      <section className="detail-card" aria-labelledby="financial-trace-title">
        <div className="section-heading"><div><p className="section-kicker">Execução e repasses</p><h2 id="financial-trace-title">Eventos financeiros</h2></div><span className="result-count">{trace.events.length}</span></div>
        <p className="table-footnote">Cada linha representa um estágio publicado pela fonte. Os valores não são somados entre estágios; reversões aparecem como registros próprios.</p>
        {trace.events.length === 0 ? <p className="empty-inline">Nenhum evento financeiro foi informado para este recorte.</p> : <div className="table-wrap"><table className="amendment-table"><thead><tr><th scope="col">Data</th><th scope="col">Fase / estágio</th><th scope="col">Valor do evento</th><th scope="col">Atribuição</th><th scope="col">Documento</th><th scope="col">Fonte</th></tr></thead><tbody>{trace.events.map((event) => <tr id={`event-${event.id}`} key={event.id}><td>{showDate(event.event_date)}</td><td>{event.phase} / {event.stage}{event.reverses_id ? ` · reversão de ${event.reverses_id}` : ''}</td><td>{formatAmount(event.amount, 'BRL')}</td><td>{event.attributions.length ? event.attributions.map((entry) => `${formatAmount(entry.amount, 'BRL')} · ${entry.allocation_id} · ${traceSourceLabel(trace, entry.evidence_observation_id)}`).join('; ') : 'Sem atribuição'}</td><td><TraceEvidence trace={trace} entityType="financial_event" entityID={event.id} /></td><td>{traceSourceLabel(trace, event.source_observation_id)}</td></tr>)}</tbody></table></div>}
        <h3>Transferências</h3>
        {trace.transfers.length === 0 ? <p className="empty-inline">Nenhuma transferência ligada a instrumento ou evento foi encontrada.</p> : <div className="table-wrap"><table className="amendment-table"><thead><tr><th scope="col">Data</th><th scope="col">Origem → destino</th><th scope="col">Valor</th><th scope="col">Instrumento</th><th scope="col">Documento</th><th scope="col">Fonte</th></tr></thead><tbody>{trace.transfers.map((transfer) => <tr id={`transfer-${transfer.id}`} key={transfer.id}><td>{showDate(transfer.transfer_date)}</td><td>{showField(transfer.sender)} → {showField(transfer.receiver)}{transfer.reverses_id ? ` · reversão de ${transfer.reverses_id}` : ''}</td><td>{formatAmount(transfer.amount, 'BRL')}</td><td>{transfer.instrument_id ? <a href={`#instrument-${transfer.instrument_id}`}>{transfer.instrument_id}</a> : 'Não vinculado'}</td><td><TraceEvidence trace={trace} entityType="transfer" entityID={transfer.id} /></td><td>{traceSourceLabel(trace, transfer.source_observation_id)}</td></tr>)}</tbody></table></div>}
      </section>

      <section className="detail-card" aria-labelledby="documents-title">
        <div className="section-heading"><div><p className="section-kicker">Evidências e alterações</p><h2 id="documents-title">Documentos e fontes</h2></div><span className="result-count">{trace.documents.length}</span></div>
        {trace.documents.length === 0 ? <p className="empty-inline">Nenhum documento público foi vinculado a esta emenda, alocação ou instrumento.</p> : <ul className="trace-list">{trace.documents.map((document) => <li key={`${document.entity_type}:${document.entity_id}:${document.id}:${document.role}`}><div><strong>{document.url ? <a href={document.url} target="_blank" rel="noreferrer">{document.title}</a> : document.title}</strong><span>{document.type} · {document.role} · {document.entity_type} {document.entity_id}</span></div><small>{traceSourceLabel(trace, document.document_source_observation_id || document.link_source_observation_id)}</small></li>)}</ul>}
        <h3>Histórico canônico</h3>
        {trace.history.length === 0 ? <p className="empty-inline">Ainda não há revisões registradas para os vínculos desta emenda.</p> : <ul className="trace-list">{trace.history.map((revision) => <li key={`${revision.entity_type}:${revision.entity_id}:${revision.version}`}><div><strong>{revision.entity_type} · v{revision.version} · {revision.change_kind}</strong><span>{showDate(revision.recorded_at)} · {revision.entity_id}</span></div><small>{traceSourceLabel(trace, revision.source_observation_id)}</small></li>)}</ul>}
        {trace.sources.length > 0 && <><h3>Observações de origem</h3><ul className="trace-list">{trace.sources.map((source) => <li key={source.observation_id}><div><strong>{source.source_id}/{source.dataset_id} · {source.entity_type}</strong><span>Município {source.municipality_ibge || 'não informado'} · observado em {showDate(source.observed_at)} · hash {source.content_sha256.slice(0, 12)}</span></div><small>{source.observation_id}</small></li>)}</ul></>}
      </section>
    </>
  );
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
  const authors = data.value.trace?.authors ?? item.authors.map((author) => ({ ...author, kind: '', mandate: undefined }));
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
        <div className="detail-stat"><span>Pago na origem</span><strong>{formatAmount(data.value.metrics.origin_paid.value, 'BRL')} · {completenessLabel(data.value.metrics.origin_paid.completeness)}</strong></div>
        <div className="detail-stat"><span>Recebido local</span><strong>{formatAmount(data.value.metrics.local_received.value, 'BRL')} · {completenessLabel(data.value.metrics.local_received.completeness)}</strong></div>
        <div className="detail-stat"><span>Pago local</span><strong>{formatAmount(data.value.metrics.local_paid.value, 'BRL')} · {completenessLabel(data.value.metrics.local_paid.completeness)}</strong></div>
        <div className="detail-stat"><span>Saldo estimado</span><strong>{formatAmount(data.value.metrics.estimated_balance.value, 'BRL')} · {completenessLabel(data.value.metrics.estimated_balance.completeness)}</strong></div>
      </section>
      <section className="detail-card" aria-labelledby="authors-title">
        <div className="section-heading"><div><p className="section-kicker">Autoria</p><h2 id="authors-title">Autores e bancadas</h2></div><span className="result-count">{item.authors.length}</span></div>
        {authors.length === 0 ? <p className="empty-inline">Nenhum autor foi identificado para este registro.</p> : <ul className="trace-list">{authors.map((author) => <li id={`author-${author.id}`} key={`${author.id}:${author.role}`}><div><strong><a href={`/authors/${encodeURIComponent(author.id)}${filtersToSearchWithoutStatus(filtersFromSearch(window.location.search))}`}>{author.name}</a></strong><span>{author.role}{author.kind ? ` · ${author.kind}` : ''}</span><span>{author.mandate ? `Mandato ${author.mandate.start_year}–${author.mandate.end_year ?? 'atual'}${author.mandate.party ? ` · ${author.mandate.party}` : ''}` : 'Mandato e partido não informados'}</span></div><small>{traceSourceLabel(data.value.trace, author.source_observation_id)} · {author.id}</small></li>)}</ul>}
      </section>
      <section className="detail-card" aria-labelledby="allocation-title">
        <div className="section-heading"><div><p className="section-kicker">Destinações</p><h2 id="allocation-title">Alocações registradas</h2></div><span className="status-chip">{completenessLabel(item.completeness)}</span></div>
        {item.allocations.length === 0 ? <p className="empty-inline">Nenhuma alocação informada para este registro.</p> : <div className="table-wrap"><table className="amendment-table"><thead><tr><th scope="col">Município</th><th scope="col">UF</th><th scope="col">Papel territorial</th><th scope="col">Objeto</th><th scope="col">Valor alocado</th><th scope="col">Status</th></tr></thead><tbody>{item.allocations.map((allocation) => <tr key={allocation.id}><th scope="row">{showField(allocation.municipality_name || allocation.municipality_ibge)}</th><td>{showField(allocation.uf)}</td><td>{showField(allocation.territory_role)}</td><td>{showField(allocation.object_original)}</td><td>{formatAmount(allocation.allocated_amount, 'BRL')}</td><td>{showField(allocation.status)}</td></tr>)}</tbody></table></div>}
        <p className="table-footnote">Consulta capturada em {new Intl.DateTimeFormat('pt-BR', { dateStyle: 'medium', timeStyle: 'short', timeZone: 'UTC' }).format(new Date(asOf))} UTC.</p>
        {item.allocations.map((allocation) => <span className="visually-hidden" id={`allocation-${allocation.id}`} key={allocation.id}>{allocation.id}</span>)}
      </section>
      {data.value.trace && <AmendmentTraceSections trace={data.value.trace} />}
    </>
  );
}

import { filtersToSearch, type DashboardFilters } from './filters';

export type AmountMetric = {
  value: string | null;
  currency: string;
  completeness: string;
  known_records: number;
  eligible_records: number;
  attribution: string;
};

export type FinancialMetrics = {
  amendment_count: number;
  author_count: number;
  allocation_count: number;
  authorized: AmountMetric;
  destined: AmountMetric;
  origin_paid: AmountMetric;
  local_received: AmountMetric;
  local_paid: AmountMetric;
  estimated_balance: AmountMetric;
};

export type Coverage = {
  eligible_allocations: number;
  origin_paid_complete_allocations: number;
  origin_paid_partial_allocations: number;
  origin_paid_unknown_allocations: number;
  received_complete_allocations: number;
  received_partial_allocations: number;
  received_unknown_allocations: number;
  paid_complete_allocations: number;
  paid_partial_allocations: number;
  paid_unknown_allocations: number;
  period_from?: string | null;
  period_to?: string | null;
  source_namespaces: string[];
};

export type SummaryResponse = {
  total: number;
  as_of: string;
  metrics: FinancialMetrics;
  coverage: Coverage;
};

export type SummarySeriesPoint = {
  dimension: 'year' | 'origin' | 'area';
  key: string;
  label: string;
  amendment_count: number;
  authorized: AmountMetric;
  destined: AmountMetric;
};

export type SummarySeriesResponse = {
  items: SummarySeriesPoint[];
  as_of: string;
};

export type Amendment = {
  id: string;
  origin_sphere: string;
  origin_jurisdiction: string;
  budget_year: number;
  official_code?: string | null;
  provisional_key?: string | null;
  type?: string | null;
  object_original?: string | null;
  status: string;
  authorized_amount?: string | null;
  completeness: string;
  authors: { id: string; name: string; role: string }[];
  allocations: {
    id: string;
    municipality_ibge?: string | null;
    municipality_name?: string | null;
    beneficiary_name?: string | null;
    uf?: string | null;
    territory_role: string;
    object_original?: string | null;
    allocated_amount?: string | null;
    status: string;
  }[];
  destined_amount?: string | null;
  sources: string[];
};

export type AmendmentListResponse = {
  items: Amendment[];
  total: number;
  next_cursor: string;
  as_of: string;
  metrics: FinancialMetrics;
  coverage: Coverage;
};

export type AmendmentDetailResponse = {
  item: Amendment;
  as_of: string;
  metrics: FinancialMetrics;
  coverage: Coverage;
  trace: AmendmentTrace;
};

export type AmendmentTrace = {
  authors: {
    id: string;
    name: string;
    kind: string;
    role: string;
    source_observation_id?: string | null;
    mandate?: { id: string; start_year: number; end_year?: number | null; party?: string | null } | null;
  }[];
  instruments: {
    id: string;
    namespace: string;
    code: string;
    kind: string;
    proposal_code?: string | null;
    object_original?: string | null;
    valid_from?: string | null;
    valid_until?: string | null;
    total_amount?: string | null;
    planned_transfer?: string | null;
    documented_counterpart?: string | null;
    status: string;
    grantor?: string | null;
    grantee?: string | null;
    source_observation_id?: string | null;
    funding: {
      id: string;
      allocation_id: string;
      attributed_amount?: string | null;
      allocated_amount?: string | null;
      municipality_ibge?: string | null;
      status: string;
      evidence_document_id?: string | null;
      source_observation_id?: string | null;
    }[];
    accountability: { id: string; cycle_key: string; due_at?: string | null; submitted_at?: string | null; status: string; source_observation_id?: string | null }[];
  }[];
  transfers: {
    id: string;
    namespace: string;
    instrument_id?: string | null;
    sender?: string | null;
    receiver?: string | null;
    transfer_date?: string | null;
    amount: string;
    reverses_id?: string | null;
    source_observation_id?: string | null;
  }[];
  events: {
    id: string;
    stage: string;
    phase: string;
    transfer_id?: string | null;
    instrument_id?: string | null;
    event_date?: string | null;
    amount: string;
    reverses_id?: string | null;
    source_observation_id?: string | null;
    attributions: { allocation_id: string; amount: string; evidence_observation_id?: string | null }[];
  }[];
  documents: {
    id: string;
    entity_type: string;
    entity_id: string;
    role: string;
    origin_namespace: string;
    official_id?: string | null;
    content_sha256?: string | null;
    title: string;
    type: string;
    url?: string | null;
    edition?: string | null;
    page?: string | null;
    link_source_observation_id?: string | null;
    document_source_observation_id?: string | null;
  }[];
  history: { entity_type: string; entity_id: string; version: number; change_kind: string; source_observation_id?: string | null; recorded_at: string }[];
  sources: { observation_id: string; source_id: string; dataset_id: string; entity_type: string; municipality_ibge: string; observed_at: string; content_sha256: string }[];
};

export type TraceCatalogKind = 'instruments' | 'authors' | 'transfers' | 'events';

export type TraceCatalogItem = {
  id: string;
  relation_id: string;
  label: string;
  kind: string;
  namespace: string;
  amendment_id: string;
  amendment_code: string;
  budget_year: number;
  municipality_ibge?: string | null;
  status: string;
  phase?: string;
  stage?: string;
  date?: string | null;
  amount?: string | null;
  related_id?: string | null;
  related_label?: string | null;
  source_observation_id?: string | null;
  source_id?: string | null;
};

export type TraceCatalogResponse = {
  kind: TraceCatalogKind;
  items: TraceCatalogItem[];
  next_cursor: string;
  as_of: string;
};

export class ApiError extends Error {
  constructor(readonly status: number) {
    super(`API request failed with status ${status}`);
    this.name = 'ApiError';
  }
}

async function getJSON<T>(path: string, accessToken: string, signal?: AbortSignal): Promise<T> {
  const response = await fetch(`/api${path}`, {
    headers: {
      Accept: 'application/json',
      Authorization: `Bearer ${accessToken}`,
    },
    signal,
  });

  if (!response.ok) throw new ApiError(response.status);
  return response.json() as Promise<T>;
}

export function getSummary(accessToken: string, filters: DashboardFilters, signal?: AbortSignal): Promise<SummaryResponse> {
  return getJSON<SummaryResponse>(`/v1/summary${filtersToSearch(filters)}`, accessToken, signal);
}

export function getSummarySeries(accessToken: string, filters: DashboardFilters, signal?: AbortSignal): Promise<SummarySeriesResponse> {
  return getJSON<SummarySeriesResponse>(`/v1/summary/series${filtersToSearch(filters)}`, accessToken, signal);
}

export function getAmendments(
  accessToken: string,
  filters: DashboardFilters,
  options: { signal?: AbortSignal; cursor?: string; limit?: number } = {},
): Promise<AmendmentListResponse> {
  const search = filtersToSearch(filters);
  const params = new URLSearchParams(search.startsWith('?') ? search.slice(1) : search);
  params.set('limit', String(options.limit ?? 50));
  if (options.cursor) params.set('cursor', options.cursor);
  return getJSON<AmendmentListResponse>(`/v1/amendments?${params.toString()}`, accessToken, options.signal);
}

export function getAmendment(accessToken: string, id: string, signal?: AbortSignal): Promise<AmendmentDetailResponse> {
  return getJSON<AmendmentDetailResponse>(`/v1/amendments/${encodeURIComponent(id)}`, accessToken, signal);
}

export function getTraceCatalog(
  accessToken: string,
  kind: TraceCatalogKind,
  filters: DashboardFilters,
  options: { resourceID?: string; status?: string; cursor?: string; limit?: number; signal?: AbortSignal } = {},
): Promise<TraceCatalogResponse> {
  const catalogFilters = { ...filters, status: '' };
  const params = new URLSearchParams(filtersToSearch(catalogFilters).replace(/^\?/, ''));
  if (options.status) params.set('status', options.status);
  params.set('limit', String(options.limit ?? 50));
  if (options.cursor) params.set('cursor', options.cursor);
  const detail = options.resourceID ? `/${encodeURIComponent(options.resourceID)}` : '';
  return getJSON<TraceCatalogResponse>(`/v1/catalog/${kind}${detail}?${params.toString()}`, accessToken, options.signal);
}

export async function exportAmendmentsCSV(accessToken: string, filters: DashboardFilters, signal?: AbortSignal): Promise<Blob> {
  const response = await fetch(`/api/v1/amendments/export.csv${filtersToSearch(filters)}`, {
    headers: { Accept: 'text/csv', Authorization: `Bearer ${accessToken}` },
    signal,
  });
  if (!response.ok) throw new ApiError(response.status);
  return response.blob();
}

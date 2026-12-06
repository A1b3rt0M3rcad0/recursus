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
    uf?: string | null;
    territory_role: string;
    object_original?: string | null;
    allocated_amount?: string | null;
    status: string;
  }[];
  destined_amount?: string | null;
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

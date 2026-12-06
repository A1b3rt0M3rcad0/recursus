export const FILTER_KEYS = [
  'amendment_type',
  'author_id',
  'beneficiary',
  'exercise_from',
  'exercise_to',
  'municipality_ibge',
  'object',
  'origin_sphere',
  'organization',
  'period_from',
  'period_to',
  'query',
  'source_id',
  'status',
  'uf',
  'updated_since',
] as const;

export const LOCATION_CHANGE_EVENT = 'recursus:locationchange';

export type FilterKey = (typeof FILTER_KEYS)[number];
export type DashboardFilters = Partial<Record<FilterKey, string>>;

export function filtersFromSearch(search: string): DashboardFilters {
  const params = new URLSearchParams(search);
  const filters: DashboardFilters = {};

  for (const key of FILTER_KEYS) {
    const values = params.getAll(key);
    if (values.length !== 1) continue;

    const value = values[0].trim();
    if (value !== '') filters[key] = value;
    if (key === 'municipality_ibge' && !/^\d{7}$/.test(value)) delete filters[key];
  }

  return filters;
}

export function filtersToSearch(filters: DashboardFilters): string {
  const params = new URLSearchParams();

  for (const key of FILTER_KEYS) {
    const value = filters[key]?.trim();
    if (value) params.set(key, value);
  }

  const search = params.toString();
  return search ? `?${search}` : '';
}

export function filtersToSearchWithoutStatus(filters: DashboardFilters): string {
  return filtersToSearch({ ...filters, status: '' });
}

import { useCallback, useEffect, useRef, useState } from 'react';
import { filtersFromSearch, filtersToSearch, LOCATION_CHANGE_EVENT, type DashboardFilters } from './filters';

export function useDashboardFilters() {
  const [filters, setFilters] = useState<DashboardFilters>(() => filtersFromSearch(window.location.search));
  const filtersRef = useRef(filters);

  useEffect(() => {
    const restoreFromURL = () => {
      const restored = filtersFromSearch(window.location.search);
      filtersRef.current = restored;
      setFilters(restored);
    };

    window.addEventListener('popstate', restoreFromURL);
    return () => window.removeEventListener('popstate', restoreFromURL);
  }, []);

  const updateFilters = useCallback((changes: DashboardFilters) => {
    const next: DashboardFilters = { ...filtersRef.current };
    for (const [key, value] of Object.entries(changes)) {
      if (!value?.trim()) {
        delete next[key as keyof DashboardFilters];
      } else {
        next[key as keyof DashboardFilters] = value.trim();
      }
    }

    const search = filtersToSearch(next);
    if (search === window.location.search) return;

    window.history.pushState({}, '', `${window.location.pathname}${search}`);
    window.dispatchEvent(new Event(LOCATION_CHANGE_EVENT));
    filtersRef.current = next;
    setFilters(next);
  }, []);

  const clearFilters = useCallback(() => updateFilters(Object.fromEntries(
    Object.keys(filtersRef.current).map((key) => [key, '']),
  )), [updateFilters]);

  return { filters, updateFilters, clearFilters };
}

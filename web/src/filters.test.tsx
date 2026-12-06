import { describe, expect, it } from 'vitest';
import { filtersFromSearch, filtersToSearch } from './filters';

describe('dashboard filters in the URL', () => {
  it('reads supported filters and ignores unknown or repeated parameters', () => {
    expect(filtersFromSearch('?uf=SC&municipality_ibge=4207304&query=Hospital&private=true&uf=SP')).toEqual({
      municipality_ibge: '4207304',
      query: 'Hospital',
    });
  });

  it('serializes filters with stable parameter names and drops blank values', () => {
    expect(filtersToSearch({
      uf: 'SC',
      exercise_from: '2025',
      exercise_to: '2025',
      municipality_ibge: '',
    })).toBe('?exercise_from=2025&exercise_to=2025&uf=SC');
  });

  it('ignores malformed municipality codes already present in a URL', () => {
    expect(filtersFromSearch('?uf=SC&municipality_ibge=42073')).toEqual({ uf: 'SC' });
    expect(filtersFromSearch('?municipality_ibge=4207304')).toEqual({ municipality_ibge: '4207304' });
  });
});

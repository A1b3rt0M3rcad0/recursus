import { describe, expect, it } from 'vitest';
import { formatAmount } from './money';

describe('financial amount formatting', () => {
  it('formats decimal strings exactly as BRL without converting through floating point', () => {
    expect(formatAmount('12345678901234567890.05', 'BRL')).toBe('R$ 12.345.678.901.234.567.890,05');
  });

  it('keeps zero distinct from an unknown amount', () => {
    expect(formatAmount('0.00', 'BRL')).toBe('R$ 0,00');
    expect(formatAmount(null, 'BRL')).toBe('Sem dados para este recorte');
  });

  it('does not silently round unsupported precision', () => {
    expect(formatAmount('12.345', 'BRL')).toBe('12,345 BRL');
  });
});

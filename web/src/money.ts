const UNKNOWN_AMOUNT = 'Sem dados para este recorte';
const INVALID_AMOUNT = 'Valor indisponível';
const decimalPattern = /^(-?)(\d+)(?:\.(\d+))?$/;

export function formatAmount(value: string | null | undefined, currency: string): string {
  if (value === null || value === undefined) return UNKNOWN_AMOUNT;

  const match = decimalPattern.exec(value);
  if (!match || currency.trim() === '') return INVALID_AMOUNT;

  const [, sign, integerDigits, fractionDigits = ''] = match;
  let integer: string;
  try {
    integer = BigInt(integerDigits).toLocaleString('pt-BR');
  } catch {
    return INVALID_AMOUNT;
  }

  if (currency !== 'BRL') return `${sign}${integer},${fractionDigits || '0'} ${currency}`;

  if (fractionDigits.length > 2) return `${sign}${integer},${fractionDigits} ${currency}`;

  const fraction = fractionDigits.padEnd(2, '0');
  return `${sign}R$\u00a0${integer},${fraction}`;
}

export function completenessLabel(completeness: string): string {
  switch (completeness) {
    case 'complete':
      return 'Cobertura completa';
    case 'partial':
      return 'Cobertura parcial';
    case 'unknown':
    case 'not_verified':
    default:
      return 'Cobertura desconhecida';
  }
}

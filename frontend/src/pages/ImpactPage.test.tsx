import { describe, expect, it } from 'vitest';
import { parseThresholds } from './ImpactPage';

describe('financial thresholds', () => {
  it('normalizes decimal separators, sorts and preserves kopecks', () => {
    expect(parseThresholds('5000; 19,90; 0.01; 10.1')).toEqual([1, 1010, 1990, 500000]);
    expect(parseThresholds('')).toEqual([]);
  });
  it.each(['1;1.00', '-1', '1,002', '0', '1;', '1e3', '1.2.3', '1; 0.00'])(
    'rejects invalid limits %s',
    (value) => {
      expect(parseThresholds(value)).toBeNull();
    },
  );
});

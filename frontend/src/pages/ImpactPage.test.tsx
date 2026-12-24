import { describe, expect, it } from 'vitest';
import { impactCSV, parseThresholds } from './ImpactPage';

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

it('exports one outage even when three groups contributed to it', () => {
  const from = '2026-01-05T12:00:00Z';
  const to = '2026-01-05T12:20:00Z';
  const csv = impactCSV({
    from, to, admin: true, total: 1500000,
    catalog: { teams: [], users: [], sources: [], managers: [], services: [] },
    rows: [{
      id: 'down1', service_id: 'svc1', name: 'Checkout', started_at: from, ended_at: to,
      seconds: 1200, cost: 1500000, current_rate: 0, percent: 100, groups: ['a', 'b', 'c'],
    }],
  }, ['service']);
  const lines = csv.split('\r\n');
  expect(lines).toHaveLength(2);
  expect(lines[1].split(';').slice(3, 8)).toEqual([
    '"20.00"', '"15000.00"', '"' + from + '"', '"' + to + '"', '"down1"',
  ]);
});

import { expect, it } from 'vitest';
import { checkPilot, template } from './pilotChecks';

const periods = ['v1', 'v2'].map((version, i) => ({
  version, from: String(i), to: String(i+1), result: { volume: 1000 },
}));

function fixture() {
  const { team, checks } = template('ops', periods);
  return { team, checks: checks.map(scope => ({
    ...scope, source: 'audit', expected: ['a','b','a'], received: ['a','b'],
    incidents: 10, shifts: { day: 6, night: 4 }, matured: 10, breaches: 1,
    merges: 10, wrong: 1, p95_ms: 100, undelivered: 0,
  })) };
}

const check = (data: ReturnType<typeof fixture>) => checkPilot(JSON.stringify(data), 'ops', periods);

it('compares rates with distinct denominators and accepts ten shifts instead of 10k events', () => {
  const data = fixture();
  Object.assign(data.checks[1], { matured: 20, breaches: 2, merges: 30, wrong: 2, shifts: { day: 12, night: 8 } });
  expect(check(data)).toMatchObject({ regressions: [], changed: false, small: false, unknown: false });
});

it('flags misses despite less noise and shows every worsening guard', () => {
  const data = fixture();
  Object.assign(data.checks[1], { received: ['a','a'], breaches: 2, wrong: 2, p95_ms: 101, undelivered: 1 });
  const result = check(data);
  expect(result.checks[1].metrics.missed).toBe(0.5);
  expect(result.regressions).toEqual(['missed','sla','wrong','latency','undelivered']);
  expect(JSON.stringify(result)).not.toContain('received');
});

it('keeps empty denominators unknown and detects insufficient samples and changed shift mix', () => {
  const data = fixture();
  Object.assign(data.checks[1], { expected: [], matured: 0, breaches: 0, merges: 0, wrong: 0, shifts: { day: 9 } });
  const result = check(data);
  expect(result.checks[1].metrics).toMatchObject({ missed: null, wrong: null, sla: null });
  expect(result).toMatchObject({ small: true, unknown: true, changed: true });
});

it.each([{ source: '' }, { from: '2' }, { version: 'v0' }, { incidents: -1 }, { p95_ms: null },
  { breaches: 11 }, { wrong: 11 }, { expected: [''] }, { received: null }, { shifts: { day: 1.5 } }])(
  'rejects incompatible evidence %j', patch => {
    const data = fixture();
    Object.assign(data.checks[0], patch);
    expect(() => check(data)).toThrow();
  });

it('rejects another team', () => {
  expect(() => check({ ...fixture(), team: 'other' })).toThrow();
});

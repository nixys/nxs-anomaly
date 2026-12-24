import { expect, it } from 'vitest';
import { rulePair, taskEvidence } from './pilotTask';

const integration = {
  id: 'int_1', team_id: 'team', key: 'secret',
  incident_rule_history: [{ version: 'v1', mode: 'preview', step: 1 }],
  technical_service: { name: 'S', criticality: 'P1' as const, incident_rule: { version: 'v2', mode: 'draft' as const, after_seconds: 300 } },
};

function report() {
  const dates = ['2026-01-01', '2026-01-02', '2026-01-03'];
  return {
    team: 'team', rules: rulePair('team', integration), warning: 'history.manual',
    evidence: { small: false, unknown: false, changed: false, regressions: [] as string[] },
    periods: ['v1','v2'].map((version, i) => ({
      version, from: dates[i], to: dates[i+1], entries: ['private'],
      result: { noise: i ? 68 : 40, volume: i ? 2000 : 1000, missing: 0, reviewed: 100, interruptions: 100 },
    })),
  };
}

it('links the real configurations to the task without the integration key or work ledger', () => {
  const text = taskEvidence(JSON.stringify(report()), 'team');
  expect(text).not.toMatch(/secret|private/);
  const data = JSON.parse(text);
  expect(data.noise_reduction_percent).toBe(15);
  expect(data.periods[0].rule.step).toBe(1);
  expect(data.periods[1].rule.after_seconds).toBe(300);
  expect(data.change_boundary).toBe('2026-01-02');
});

it('preserves a negative result and withholds a conclusion for incomplete or unsafe comparisons', () => {
  const r = report();
  r.warning = 'history.regression';
  r.evidence.regressions.push('missed');
  expect(JSON.parse(taskEvidence(JSON.stringify(r), 'team'))).toMatchObject({
    regressions: ['missed'], noise_reduction_percent: null, warning: 'history.regression',
  });
  for (const warning of ['history.small','history.pending','history.mix']) {
    expect(JSON.parse(taskEvidence(JSON.stringify({ ...report(), warning }), 'team')).noise_reduction_percent).toBeNull();
  }
});

it('rejects mismatched team, periods or versions and absent rule history', () => {
  const r = report();
  expect(rulePair('other', integration)).toBeNull();
  expect(rulePair('team', { ...integration, incident_rule_history: [] })).toBeNull();
  expect(() => taskEvidence(JSON.stringify(r), 'wrong')).toThrow();
  r.periods[1].to = '2026-02-01';
  expect(() => taskEvidence(JSON.stringify(r), 'team')).toThrow();
  r.periods[1].to = '2026-01-03';
  r.periods[1].version = 'unknown';
  expect(() => taskEvidence(JSON.stringify(r), 'team')).toThrow();
});

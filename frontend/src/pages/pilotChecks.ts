type Scope = { from: string; to: string; version: string };
type Counts = Record<string, number>;
type Evidence = Scope & {
  source: string;
  expected: string[];
  received: string[];
  shifts: Counts;
  incidents: number;
  matured: number;
  breaches: number;
  merges: number;
  wrong: number;
  p95_ms: number;
  undelivered: number;
};

export function template(team: string, periods: Scope[]) {
  return { team, checks: periods.map(({ from, to, version }) => ({
    from, to, version, source: '', expected: [], received: [], shifts: {},
    incidents: null, matured: null, breaches: null, merges: null, wrong: null, p95_ms: null, undelivered: null,
  })) };
}

function requireValid(value: boolean) {
  if (!value) throw new Error('Invalid pilot evidence');
}

function counts(n: number) {
  return Number.isSafeInteger(n) && n >= 0;
}

function unique(ids: string[]) {
  requireValid(Array.isArray(ids) && ids.every(id => typeof id === 'string' && !!id.trim()));
  return new Set(ids.map(id => id.trim()));
}

function measure(e: Evidence, scope: Scope) {
  requireValid(e.from === scope.from && e.to === scope.to && e.version === scope.version &&
    typeof e.source === 'string' && !!e.source.trim());
  requireValid([e.incidents, e.matured, e.breaches, e.merges, e.wrong, e.undelivered].every(counts) &&
    e.breaches <= e.matured && e.wrong <= e.merges && Number.isFinite(e.p95_ms) && e.p95_ms >= 0);
  requireValid(typeof e.shifts === 'object' && !Array.isArray(e.shifts) && e.shifts !== null &&
    Object.entries(e.shifts).every(([key, n]) => !!key.trim() && counts(n)));
  const shifts = Object.values(e.shifts).reduce((a, b) => a + b, 0);
  requireValid(counts(shifts));
  const expected = unique(e.expected);
  const received = unique(e.received);
  const missed = [...expected].filter(id => !received.has(id)).length;
  return {
    source: e.source, shifts, mix: e.shifts, incidents: e.incidents,
    expected: expected.size, missed, matured: e.matured, breaches: e.breaches, merges: e.merges, wrong: e.wrong,
    metrics: {
      missed: expected.size ? missed / expected.size : null,
      sla: e.matured ? e.breaches / e.matured : null,
      wrong: e.merges ? e.wrong / e.merges : null,
      latency: e.p95_ms, undelivered: e.undelivered,
    },
  };
}

export function checkPilot(raw: string, team: string, periods: (Scope & { result: { volume: number } })[]) {
  const data = JSON.parse(raw);
  requireValid(data.team === team && Array.isArray(data.checks) && data.checks.length === 2);
  const checks = periods.map((p, i) => measure(data.checks[i], p));
  const [a, b] = checks;
  const keys = Object.keys(a.metrics) as (keyof typeof a.metrics)[];
  const regressions = keys.filter(key => {
    const x = a.metrics[key], y = b.metrics[key];
    return x !== null && y !== null && y > x;
  });
  const changed = [...new Set([...Object.keys(a.mix), ...Object.keys(b.mix)])].some(key =>
    (a.mix[key] || 0) * b.shifts !== (b.mix[key] || 0) * a.shifts);
  const unknown = checks.some(c => !c.shifts || keys.some(k => c.metrics[k] === null));
  const small = checks.some((c, i) => c.incidents < 10 || c.merges < 10 ||
    (c.shifts < 10 && periods[i].result.volume < 10000));
  return { checks, regressions, changed, unknown, small };
}

import type { Integration } from '../api/types';

type Rule = NonNullable<NonNullable<Integration['technical_service']>['incident_rule']>;

function ruleSnapshot(rule: Partial<Omit<Rule, 'mode'>> & { mode?: string }) {
  const { version, mode, step, after_seconds, attach_if_unique, suggest_category, declare_for_team_id, invite_user_ids } = rule;
  if (typeof version !== 'string' || !version || (mode !== 'draft' && mode !== 'preview') ||
      (step == null) === (after_seconds == null) || !Number.isSafeInteger(step ?? after_seconds) ||
      (step ?? after_seconds ?? -1) < 0 || step === 0 ||
      (attach_if_unique != null && typeof attach_if_unique !== 'boolean') ||
      (suggest_category != null && typeof suggest_category !== 'string') ||
      (declare_for_team_id != null && typeof declare_for_team_id !== 'string') ||
      (invite_user_ids != null && (!Array.isArray(invite_user_ids) || !invite_user_ids.every(id => typeof id === 'string')))) return null;
  return { version, mode, step, after_seconds, attach_if_unique, suggest_category, declare_for_team_id, invite_user_ids };
}

export function rulePair(team: string, integration?: Pick<Integration, 'id' | 'team_id' | 'technical_service' | 'incident_rule_history'>) {
  if (!integration || integration.team_id !== team) return null;
  const before = ruleSnapshot(integration.incident_rule_history?.[0] ?? {});
  const after = ruleSnapshot(integration.technical_service?.incident_rule ?? {});
  if (!before || !after || before.version === after.version) return null;
  return { integration: integration.id, before, after };
}

// Rebuild a small, non-financial task record. Never copy the work ledger or raw source IDs.
export function taskEvidence(raw: string, team: string) {
  const report = JSON.parse(raw);
  const { periods, rules, warning } = report;
  if (report.team !== team || typeof rules?.integration !== 'string' || !rules.integration ||
      !['history.manual', 'history.pending', 'history.small', 'history.mix', 'history.regression'].includes(warning) ||
      (report.evidence && (!Array.isArray(report.evidence.regressions) ||
        !report.evidence.regressions.every((k: string) => ['missed','sla','wrong','latency','undelivered'].includes(k)))) ||
       !Array.isArray(periods) || periods.length !== 2) throw Error();
  const [a, b] = periods;
  const duration = Date.parse(a.to) - Date.parse(a.from);
  if (![a.from, a.to, b.to].every(v => typeof v === 'string') || !(duration > 0) || a.to !== b.from || Date.parse(b.to) - Date.parse(b.from) !== duration ||
      a.version !== rules.before.version || b.version !== rules.after.version || a.version === b.version) throw Error();
  const summary = periods.map(({ from, to, result }, index) => {
    const { noise, volume, missing, reviewed, interruptions } = result;
    if (![volume, noise, missing, reviewed, interruptions].every(n => Number.isSafeInteger(n) && n >= 0) ||
        reviewed > interruptions || noise > reviewed) throw Error();
    const rule = ruleSnapshot(index ? rules.after : rules.before);
    if (!rule) throw Error();
    return { from, to, rule, noise, volume, missing, reviewed, interruptions,
      per1000: volume && !missing ? 1000 * noise / volume : null };
  });
  const [x, y] = summary;
  const complete = [x, y].every(p => p.reviewed > 0) && warning === 'history.manual' && report.evidence?.small === false &&
    report.evidence.unknown === false && report.evidence.changed === false && report.evidence.regressions?.length === 0;
  const reduction = complete && x.per1000 && y.per1000 !== null
    ? 100 * (x.per1000 - y.per1000) / x.per1000 : null;
  const text = JSON.stringify({ team, integration: rules.integration, change_boundary: b.from, periods: summary,
    warning, regressions: report.evidence?.regressions, noise_reduction_percent: reduction }, null, 2);
  if (new TextEncoder().encode(text).length > 4000) throw Error();
  return text;
}

import { useItem } from '../api/hooks';
import { rulePair } from './pilotTask';
import { checkPilot, template } from './pilotChecks';
import { useState } from 'react';
import { Alert, Button, Checkbox, Group, Loader, Paper, Stack, Table, Text, TextInput } from '@mantine/core';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '../api/client';
import type { components } from '../api/schema';
import { useI18n } from '../i18n/I18nProvider';
import { csvRow, downloadCSV } from '../ui/csv';
import { ReferenceSelect } from '../components/ReferenceSelect';
import { toIso, toLocalInput } from './schedule-utils';

type Report = components['schemas']['WorkReport'];
type Entry = components['schemas']['WorkEntry'];
type Props = {
  team: string;
  currency: Report['currency'];
  from: string;
  to: string;
  group: string | null;
  episode: string | null;
  actor?: string;
  edit: boolean;
};
const path = '/api/v1/business-impact/work';

// Rank by confirmed noise expense. Missing reviews and unpriced episodes
// remain in the denominator even if they have no monetary rows.
export function rankRules(report: Report, group: string | null) {
  type Rule = {
    service: string;
    rule: string;
    sample: number;
    known: number;
    noisy: number;
    first: number;
    night: number;
    unknownCost: number;
    noiseCost: number;
    total: number;
    priced: number;
    groups: Set<string>;
  };
  const rules = new Map<string, Rule>();
  for (const [id, f] of Object.entries(report.quality)) {
    if (group && f.group_id !== group) continue;
    const key = JSON.stringify([f.integration_id, f.rule]);
    const v = rules.get(key) ?? {
      service: f.service || '—',
      rule: f.rule || '—',
      sample: 0,
      known: 0,
      noisy: 0,
      first: 0,
      night: 0,
      unknownCost: 0,
      noiseCost: 0,
      total: 0,
      priced: 0,
      groups: new Set<string>(),
    };
    const row = report.rows[id];
    const cost = row ? row.labor + row.channel : 0;
    v.sample++;
    v.groups.add(f.group_id);
    if (row) v.priced++;
    v.total += cost;
    v.night += f.night_pages;
    if (f.category && f.category !== 'unknown') v.known++;
    else v.unknownCost += cost;
    if (f.category === 'duplicate' || f.category === 'false_positive') {
      v.noisy++;
      v.noiseCost += cost;
    }
    if (f.first_useful) v.first++;
    rules.set(key, v);
  }
  return [...rules.values()].sort(
    (a, b) => b.noiseCost - a.noiseCost || b.total - a.total || a.rule.localeCompare(b.rule)
  );
}

export function workSummary(report: Report, group: string | null) {
  const entries = report.entries.filter((e) => !group || e.group_id === group);
  const episodes = new Map(entries.map((e) => [e.episode_id, e]));
  const rows = [...episodes].map(([id, e]) => ({ ...report.rows[id], id, entry: e }));
  const totals = new Map<
    string,
    { service: string; rule: string; labor: number; channel: number; seconds: number }
  >();
  let total = 0;
  for (const r of rows) {
    const key = JSON.stringify([r.entry.integration_id, r.entry.rule]);
    const v = totals.get(key) ?? {
      service: r.entry.service || '—',
      rule: r.entry.rule || '—',
      labor: 0,
      channel: 0,
      seconds: 0,
    };
    v.labor += r.labor;
    v.channel += r.channel;
    v.seconds += r.seconds;
    totals.set(key, v);
    total += r.labor + r.channel;
  }
  const missing = Object.entries(report.episodes).filter(
    ([id, g]) => (!group || g === group) && !episodes.has(id)
  );
  const extra = (id: string) => {
    const f = report.quality[id];
    return [f?.category || 'unknown', String(f?.night_pages ?? 0), String(f?.first_useful ?? false)];
  };
  const csv = [
    csvRow([
      'team',
      'group',
      'episode',
      'integration',
      'service',
      'rule',
      'currency',
      'seconds',
      'labor_minor',
      'channel_minor',
      'category',
      'night_pages_utc',
      'first_useful',
    ]),
    ...rows.map((r) =>
      csvRow([
        r.entry.team_id,
        r.entry.group_id,
        r.id,
        r.entry.integration_id ?? '',
        r.entry.service ?? '',
        r.entry.rule ?? '',
        report.currency,
        String(r.seconds),
        String(r.labor),
        String(r.channel),
        ...extra(r.id),
      ])
    ),
    ...missing.map(([id, g]) =>
      csvRow([
        '',
        g,
        id,
        report.quality[id]?.integration_id ?? '',
        report.quality[id]?.service ?? '',
        report.quality[id]?.rule ?? '',
        report.currency,
        '',
        '',
        '',
        ...extra(id),
      ])
    ),
  ].join('\r\n');
  return { missing, entries, rows, totals: [...totals.values()], total, csv };
}

export function WorkPanel(p: Props) {
  const { t, locale } = useI18n();
  const [editing, setEditing] = useState<Entry>();
  const q = useQuery({
    queryKey: ['work', p.actor, p.team, p.currency, p.from, p.to],
    queryFn: ({ signal }) =>
      api.get<Report>(path, { team_id: p.team, currency: p.currency, from: p.from, to: p.to }, signal),
    gcTime: 0,
    retry: false,
  });
  const money = (v: number) =>
    new Intl.NumberFormat(locale, { style: 'currency', currency: p.currency }).format(v / 100);
  if (q.isError) return <Alert color="red">{t('impact.error')}</Alert>;
  if (!q.data) return <Loader />;
  const { missing, entries, rows, totals, total, csv } = workSummary(q.data, p.group);
  const percent = (n: number, d: number) =>
    d ? new Intl.NumberFormat(locale, { style: 'percent', maximumFractionDigits: 1 }).format(n / d) : '—';
  return (
    <Stack>
      <Text>{t('work.hint')}</Text>
      {!p.group && <PilotHistory key={JSON.stringify([p.actor,p.team,p.currency,p.from,p.to])} p={p} work={q.data} />}
      <Group>
        <Text fw={600}>
          {p.team} · {rows.length ? money(total) : '—'} · {t('work.coverage')} {rows.length}/
          {rows.length + missing.length}
        </Text>
        <Button onClick={() => downloadCSV('work-' + p.currency + '.csv', ['\uFEFF', csv])}>CSV</Button>
      </Group>
      <Table.ScrollContainer minWidth={560}>
        <Table>
          <Table.Thead>
            <Table.Tr>
              {(['work.service', 'work.rule', 'work.seconds', 'work.labor', 'work.channel'] as const).map(
                (k) => (
                  <Table.Th key={k}>{t(k)}</Table.Th>
                )
              )}
            </Table.Tr>
          </Table.Thead>
          <Table.Tbody>
            {totals.map((v, i) => (
              <Table.Tr key={i}>
                <Table.Td>{v.service}</Table.Td>
                <Table.Td>{v.rule}</Table.Td>
                <Table.Td>{v.seconds}</Table.Td>
                <Table.Td>{money(v.labor)}</Table.Td>
                <Table.Td>{money(v.channel)}</Table.Td>
              </Table.Tr>
            ))}
          </Table.Tbody>
        </Table>
      </Table.ScrollContainer>
      <Table.ScrollContainer minWidth={960}>
        <Table>
          <Table.Thead>
            <Table.Tr>
              {(
                [
                  'work.service',
                  'work.rule',
                  'noise.sample',
                  'noise.coverage',
                  'noise.share',
                  'noise.cost',
                  'noise.unknown',
                  'noise.night',
                  'noise.first',
                  'noise.repeat',
                ] as const
              ).map((k) => (
                <Table.Th key={k}>{t(k)}</Table.Th>
              ))}
            </Table.Tr>
          </Table.Thead>
          <Table.Tbody>
            {rankRules(q.data, p.group).map((v, i) => (
              <Table.Tr key={i}>
                <Table.Td>{v.service}</Table.Td>
                <Table.Td>{v.rule}</Table.Td>
                <Table.Td>{v.sample}</Table.Td>
                <Table.Td>{percent(v.known, v.sample)}</Table.Td>
                <Table.Td>{percent(v.noisy, v.known)}</Table.Td>
                <Table.Td>{v.priced ? money(v.noiseCost) : '—'}</Table.Td>
                <Table.Td>{v.priced ? money(v.unknownCost) : '—'}</Table.Td>
                <Table.Td>{v.night}</Table.Td>
                <Table.Td>{percent(v.first, v.known)}</Table.Td>
                <Table.Td>{v.sample - v.groups.size}</Table.Td>
              </Table.Tr>
            ))}
          </Table.Tbody>
        </Table>
      </Table.ScrollContainer>
      {p.edit && (editing || (p.episode && p.group)) && (
        <WorkForm key={JSON.stringify([editing?.id, p.episode, p.group, p.team, p.currency])} {...p} entry={editing} done={() => setEditing(undefined)} />
      )}
      {rows.map((r) => (
        <Paper key={r.id} withBorder p="sm">
          <Text fw={600}>
            {r.id} · {r.seconds} s · {money(r.labor)} + {money(r.channel)}
          </Text>
          {entries
            .filter((e) => e.episode_id === r.id)
            .map((e) => (
              <Group key={e.id}>
                <Text size="sm">
                  {e.source} · {e.id} v{e.revision} · {e.start}{' '}
                  {e.user_id
                    ? ' – ' + e.end + ' · ' + e.user_id + ' · ' + money(e.hourly ?? 0) + '/h'
                    : money(e.channel ?? 0)}
                </Text>
                {p.edit && (
                  <Button variant="subtle" onClick={() => setEditing(e)}>
                    {t('work.edit')}
                  </Button>
                )}
              </Group>
            ))}
        </Paper>
      ))}
    </Stack>
  );
}

function WorkForm(p: Props & { entry?: Entry; done: () => void }) {
  const { t, timeZone } = useI18n();
  const client = useQueryClient();
  const e = p.entry;
  const [fee, setFee] = useState(!!e && !e.user_id);
  const [user, setUser] = useState<string | null>(e?.user_id ?? null);
  const [incident, setIncident] = useState('');
  const [rate, setRate] = useState('');
  const [role, setRole] = useState('primary');
  const [confirmed, setConfirmed] = useState(false);
  const estimate = useMutation({
    mutationFn: () => api.post<{ status: string; segments?: Entry[]; labor?: number }>(path, {
      estimate: true, team_id: p.team, episode_id: p.episode, incident_id: incident, user_id: user,
      currency: p.currency, duty_role: role, hourly: Number(rate), supplement: 0,
      timezone: timeZone || 'UTC', days: [1, 2, 3, 4, 5, 6, 7], shift_start: 0, shift_end: 0,
    }),
  });
  const resetEstimate = () => { estimate.reset(); setConfirmed(false); };
  const segment = estimate.data?.segments?.[0];
  const [manualId, setManualId] = useState(() => crypto.randomUUID());
  const save = useMutation({
    mutationFn: (body: Entry) => api.post(path, body),
    onSuccess: async () => {
      resetEstimate();
      await Promise.all([
        client.invalidateQueries({ queryKey: ['work', p.actor, p.team] }),
        client.invalidateQueries({ queryKey: ['contracts', p.actor, p.team] }),
      ]);
      setManualId(crypto.randomUUID());
      p.done();
    },
  });
  return (
    <Paper p="sm" withBorder>
      <form
        onSubmit={(event) => {
          event.preventDefault();
          const form = event.currentTarget;
          const value = new FormData(form);
          const local = String(value.get('start'));
          // Preserve the original instant across a repeated DST hour.
          const start = e && local === toLocalInput(e.start, timeZone) ? e.start : toIso(local, timeZone);
          const amount = Number(value.get('amount'));
          const end = Date.parse(start) + Math.round(Number(value.get('minutes')) * 60) * 1000;
          if (!fee && (!user || !Number.isFinite(end))) return;
          save.mutate(
            {
              id: e?.id ?? (fee ? String(value.get('id')) : manualId),
              revision: e?.revision ?? 0,
              team_id: p.team,
              group_id: e?.group_id ?? p.group!,
              episode_id: e?.episode_id ?? p.episode!,
              currency: p.currency,
              start,
              source: String(value.get('source')),
              ...(fee
                ? { channel: amount }
                : { hourly: amount, user_id: user!, end: new Date(end).toISOString() }),
            },
            { onSuccess: () => form.reset() }
          );
        }}
      >
        <Stack>
          <Text>
            {e?.episode_id ?? p.episode} · {p.currency}
          </Text>
          <Checkbox
            checked={fee}
            disabled={!!e}
            onChange={(v) => { resetEstimate(); setFee(v.currentTarget.checked); }}
            label={t('work.fee')}
          />
          <Group grow>
            <TextInput name="source" required label={t('work.source')} defaultValue={e?.source} />
            <TextInput
              name="start"
              type="datetime-local"
              required
              label={t('work.start') + ' (' + timeZone + ')'}
              defaultValue={e ? toLocalInput(e.start, timeZone) : ''}
            />
            {fee ? (
              <TextInput name="id" required readOnly={!!e} label={t('work.id')} defaultValue={e?.id} />
            ) : (
              <ReferenceSelect resource="users" label={t('work.user')} value={user} onChange={(v) => { resetEstimate(); setUser(v); }} />
            )}
            {!fee && (
              <TextInput
                required
                type="number"
                min={1 / 60}
                step="any"
                max={527040}
                name="minutes"
                label={t('work.minutes')}
                defaultValue={e?.end ? (Date.parse(e.end) - Date.parse(e.start)) / 60000 : ''}
              />
            )}
            <TextInput
              key={String(fee)}
              name="amount"
              required
              type="number"
              min={0}
              label={t(fee ? 'work.amount' : 'work.rate')}
              defaultValue={fee ? e?.channel : e?.hourly}
            />
          </Group>
          {!e && !fee && <details>
            <summary>{t('ledger.estimate')}</summary>
            <Stack>
              <Group>
                <TextInput label={t('ledger.incident')} value={incident}
                  onChange={(v) => { resetEstimate(); setIncident(v.currentTarget.value); }} />
                <TextInput label={t('ledger.role')} value={role}
                  onChange={(v) => { resetEstimate(); setRole(v.currentTarget.value); }} />
                <TextInput type="number" min={0} label={t('work.rate')} value={rate}
                  onChange={(v) => { resetEstimate(); setRate(v.currentTarget.value); }} />
              </Group>
              <Button type="button" disabled={!incident || !user || !role || !rate || Number(rate) < 0}
                loading={estimate.isPending} onClick={() => { setConfirmed(false); estimate.mutate(); }}>{t('profit.preview')}</Button>
              {estimate.error && <Alert color="red">{String(estimate.error)}</Alert>}
              {estimate.data && !segment && <Text>{estimate.data.status}</Text>}
              {segment && <>
                <Text>{segment.start} – {segment.end} · {(estimate.data!.labor ?? 0) / 100} {p.currency}</Text>
                <Checkbox label={t('ledger.confirm')} checked={confirmed} onChange={(v) => setConfirmed(v.currentTarget.checked)} />
                <Button type="button" disabled={!confirmed || estimate.data?.segments?.length !== 1}
                  loading={save.isPending} onClick={() => save.mutate({ ...segment, id: manualId, revision: 0 },
                    { onSuccess: resetEstimate })}>{t('ledger.saveEstimate')}</Button>
              </>}
            </Stack>
          </details>}
          {save.isError && <Alert color="red">{t('impact.error')}</Alert>}
          <Group>
            <Button type="submit" disabled={!fee && !user} loading={save.isPending}>
              {t('work.save')}
            </Button>
            {e && <Button onClick={p.done}>{t('work.new')}</Button>}
          </Group>
        </Stack>
      </form>
    </Paper>
  );
}

type Shift = components['schemas']['ShiftReport'];
export function pilotPeriod(load: NonNullable<Shift['load']>, work: Report) {
  let volume = 0, missing = 0, noise = 0, reviewed = 0, interruptions = 0;
  for (const r of load) {
    volume += r.identified;
    missing += r.events - r.test_events - r.identified;
    noise += r.noise;
    reviewed += r.reviewed;
    interruptions += r.interruptions + r.unknown;
  }
  let labor = 0, channel = 0, seconds = 0, unpriced = 0;
  for (const [id, f] of Object.entries(work.quality)) {
    if (f.category !== 'duplicate' && f.category !== 'false_positive') continue;
    const cost = work.rows[id];
    if (!cost) { unpriced++; continue; }
    labor += cost.labor;
    channel += cost.channel;
    seconds += cost.seconds;
  }
  return { volume, missing, noise, reviewed, interruptions, labor, channel, seconds, unpriced,
    rate: volume && !missing ? 1000 * noise / volume : null,
    coverage: interruptions ? reviewed / interruptions : null };
}

type Period = ReturnType<typeof pilotPeriod>;
export function pilotChange(a: Period, b: Period) {
  if (!a.rate || b.rate === null) return null;
  return 100 * (a.rate - b.rate) / a.rate;
}

export function pilotWarning(a: Period, b: Period) {
  if ((a.coverage !== null && (b.coverage === null || b.coverage < a.coverage)) ||
      (a.rate !== null && b.rate !== null && b.rate > a.rate)) return 'history.regression';
  if ([a, b].some((v) => v.volume < 10000 || v.rate === null || v.coverage === null)) return 'history.small';
  return 'history.pending';
}

function PilotHistory({ p, work }: { p: Props; work: Report }) {
  const { t } = useI18n();
  const [open, show] = useState(false);
  const [raw, setRaw] = useState('');
  const [manualBefore, setBefore] = useState('');
  const [manualAfter, setAfter] = useState('');
  const [integration, selectIntegration] = useState<string | null>(null);
  const item = useItem('integrations', integration ?? undefined);
  const rules = integration && !item.isError ? rulePair(p.team, item.data) : null;
  const before = integration ? rules?.before.version ?? '' : manualBefore;
  const after = integration ? rules?.after.version ?? '' : manualAfter;
  const from = new Date(2 * Date.parse(p.from) - Date.parse(p.to)).toISOString();
  const q = useQuery({
    enabled: open, retry: false, gcTime: 0,
    queryKey: ['pilot-history', p.actor, p.team, p.currency, p.from, p.to],
    queryFn: async ({ signal }) => {
      const previous = { team_id: p.team, from, to: p.from };
      const [old, a, b] = await Promise.all([
        api.get<Report>(path, { ...previous, currency: p.currency }, signal),
        api.get<Shift>('/api/v1/handovers', previous, signal),
        api.get<Shift>('/api/v1/handovers', { team_id: p.team, from: p.from, to: p.to }, signal),
      ]);
      if (!a.load || !b.load) throw new Error(t('impact.error'));
      return { old, a: a.load, b: b.load };
    },
  });
  const periods = q.data && [
    { from, to: p.from, version: before, load: q.data.a, work: q.data.old },
    { from: p.from, to: p.to, version: after, load: q.data.b, work },
  ].map(({ work, load, ...meta }) => ({ ...meta, load, result: pilotPeriod(load, work),
    quality: work.quality, rows: work.rows, entries: work.entries }));
  const change = periods && pilotChange(periods[0].result, periods[1].result);
  let evidence: ReturnType<typeof checkPilot> | undefined;
  if (raw && periods) {
    try { evidence = checkPilot(raw, p.team, periods); } catch { /* Show an invalid file warning below. */ }
  }
  const baseline = periods && pilotWarning(periods[0].result, periods[1].result);
  const warning = baseline === 'history.regression' || evidence?.regressions.length ? 'history.regression'
    : evidence?.changed ? 'history.mix'
    : evidence?.small || (!evidence && baseline === 'history.small') ? 'history.small'
    : !evidence || evidence.unknown || change == null || periods?.some(r => !r.result.coverage) ? 'history.pending'
    : 'history.manual';
  const ready = !!before.trim() && !!after.trim();
  const exportData = (blank: boolean) => {
    if (!periods) return;
    const data = JSON.stringify(blank ? template(p.team, periods)
      : { team: p.team, currency: p.currency, periods, change, warning, evidence, rules }, null, 2);
    const url = URL.createObjectURL(new Blob([data], { type: 'application/json' }));
    const link = document.createElement('a');
    link.href = url;
    link.download = blank ? 'checks.json' : 'pilot.json';
    link.click();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  };
  return <Paper p="xs" withBorder>
    <Button variant="light" onClick={() => show(!open)} aria-expanded={open}>{t('history.compare')}</Button>
    {open && <Stack gap="xs">
      <Text size="sm">{t('history.source')}</Text>
      {q.error && <Alert color="red">{q.error.message}</Alert>}
      {q.isFetching && <Loader size="sm" />}
      {periods && <>
        <ReferenceSelect resource="integrations" label={t('history.bind')} clearable value={integration}
          onChange={value => { selectIntegration(value); setRaw(''); }} />
        {integration && !item.isFetching && !rules && <Alert color="red">{t('history.noPair')}</Alert>}
        {rules && <Text size="sm">{t('history.boundary')} {p.from} · {rules.before.mode} → {rules.after.mode}</Text>}
      </>}
      {periods?.map(({ from, to, result: r, version }, i) => <Stack key={from} gap={2}>
        <TextInput readOnly={!!integration} label={t('history.version') + ' · ' + from + ' — ' + to} value={version}
          onChange={(e) => (i ? setAfter : setBefore)(e.currentTarget.value)} />
        <Text>{t('history.noise')} · {r.noise} / {r.volume} · {r.rate?.toFixed(2) ?? '—'} / 1000</Text>
        <Text>{t('history.review')} · {r.reviewed} / {r.interruptions} · {t('history.missing')} {r.missing}</Text>
        <Text>{t('history.cost')} · {r.seconds} s · {r.labor} + {r.channel} ({p.currency}) · {t('history.unpriced')} {r.unpriced}</Text>
      </Stack>)}
      {periods && <>
        <Text size="sm">{t('history.instructions')}</Text>
        <Button variant="light" disabled={!ready} onClick={() => exportData(true)}>{t('history.template')}</Button>
        <label>{t('history.upload')} <input key={integration} type="file" accept=".json" disabled={!ready}
          onChange={async event => {
            const file = event.currentTarget.files?.[0];
            setRaw('');
            if (file) setRaw((await file.text().catch(() => '')) || 'invalid');
          }} /></label>
        {raw && !evidence && <Alert color="red">{t('history.invalid')}</Alert>}
        {evidence && <>
          {evidence.checks.map((c, i) => <Text key={i} size="sm">
            {periods[i].version} · {c.source} · {t('history.sample')} {c.shifts} / {c.incidents}
          </Text>)}
          {(['missed', 'sla', 'wrong', 'latency', 'undelivered'] as const).map(key =>
            <Text key={key} c={evidence.regressions.includes(key) ? 'red' : undefined}>
              {t(`history.${key}`)} · {evidence.checks.map(c => {
                const v = c.metrics[key];
                if (v === null) return '—';
                if (key === 'latency' || key === 'undelivered') return String(v);
                const ratio = key === 'missed' ? [c.missed, c.expected] : key === 'sla' ? [c.breaches, c.matured] : [c.wrong, c.merges];
                return ratio.join('/') + ' (' + (100*v).toFixed(2) + '%)';
              }).join(' → ')}
            </Text>)}
          {evidence.changed && warning !== 'history.mix' && <Alert color="yellow">{t('history.mix')}</Alert>}
        </>}
        <Alert color={warning === 'history.regression' ? 'red' : 'yellow'}>
          {t('history.change')} {change == null ? '—' : change.toFixed(2) + '%'} · {t(warning ?? 'history.pending')}
        </Alert>
        <Button disabled={!ready || (!!raw && !evidence)} onClick={() => exportData(false)}>JSON</Button>
      </>}
    </Stack>}
  </Paper>;
}

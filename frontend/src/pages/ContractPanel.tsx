import { useState } from 'react';
import { Alert, Button, Checkbox, Group, Select, SimpleGrid, Stack, Table, Text, TextInput } from '@mantine/core';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '../api/client';
import type { components } from '../api/schema';
import { useI18n } from '../i18n/I18nProvider';
import { csvRow, downloadCSV } from '../ui/csv';

type Result = components['schemas']['ContractResult'];
type Contract = components['schemas']['Contract'];
const path = '/api/v1/business-impact/contracts';

export function contractCSV(result: Result) {
  const r = result.report;
  if (!r) return '';
  const c = r.contract;
  return [
    csvRow([
      'team',
      'customer',
      'name',
      'contract',
      'version',
      'month',
      'from',
      'to',
      'zone',
      'currency',
      'fee_minor',
      'combine',
      'cap_bp',
      'status',
      'calculated_minor',
      'confirmed_minor',
      'revision',
      'history',
      'obligations',
      'evidence',
    ]),
    csvRow([
      c.team_id,
      c.customer_id,
      c.customer_name,
      c.contract_id,
      String(c.revision),
      r.month,
      r.from,
      r.to,
      c.timezone,
      c.currency,
      String(c.fee),
      c.combine,
      String(c.cap_bp),
      r.status,
      String(r.calculated),
      r.revision ? String(r.confirmed) : '',
      String(r.revision),
      JSON.stringify(result.history ?? []),
      JSON.stringify(c.obligations),
      JSON.stringify(r.lines),
    ]),
  ].join('\r\n');
}

export function ContractPanel({
  team,
  admin,
  currency,
  actor,
  services,
}: {
  team: string;
  admin: boolean;
  currency: Contract['currency'];
  actor?: string;
  services: string[];
}) {
  const { t } = useI18n();
  const [month, setMonth] = useState(new Date().toISOString().slice(0, 7));
  const [id, setID] = useState('');
  const [editor, setEditor] = useState<Contract | null>(null);
  const client = useQueryClient();
  const key = ['contracts', actor, team, month];
  const query = useQuery({
    queryKey: key,
    queryFn: () => api.post<Result>(path, { team_id: team, month, action: 'list' }),
    enabled: !!month,
  });
  const save = useMutation({
    mutationFn: async () => {
      if (!editor) throw Error();
      return api.post<Result>(path, { ...editor, team_id: team, action: 'save' });
    },
    onSuccess: async () => {
      setEditor(null);
      setID('');
      await client.invalidateQueries({ queryKey: ['contracts', actor, team] });
    },
  });
  const edit = (c?: Contract) =>
    setEditor(c ?? {
      team_id: team,
      contract_id: '',
      customer_id: '',
      customer_name: '',
      revision: 0,
      effective_month: month,
      timezone: 'UTC',
      currency,
      fee: 0,
      cap_bp: 10000,
      combine: 'highest',
      obligations: [{ service_id: services[0] ?? '', levels: [{ below_ppm: 999000, credit_bp: 1000 }] }],
    });
  return (
    <Stack>
      <Group align="end">
        <TextInput
          type="month"
          label={t('contract.month')}
          value={month}
          onChange={(e) => {
            setMonth(e.currentTarget.value);
            setID('');
            setEditor(null);
          }}
        />
        {admin && <Button onClick={() => edit()}>{t('contract.add')}</Button>}
      </Group>
      {(query.error || save.error) && <Alert color="red">{String(query.error || save.error)}</Alert>}
      {query.data?.contracts?.map((c) => (
        <Group key={c.contract_id}>
          <Button variant="light" onClick={() => setID(c.contract_id)}>
            {c.customer_name} ({c.customer_id}) · {c.contract_id} v{c.revision} · {c.fee / 100} {c.currency}
          </Button>
          {admin && <Button onClick={() => edit(c)}>{t('contract.version')}</Button>}
        </Group>
      ))}
      {editor && (
        <form onSubmit={(event) => { event.preventDefault(); save.mutate(); }}>
          <Stack>
            <ContractTerms value={editor} services={services} onChange={setEditor} />
            <Group>
              <Button type="submit" loading={save.isPending}>{t('work.save')}</Button>
              <Button type="button" variant="subtle" onClick={() => setEditor(null)}>{t('contract.cancel')}</Button>
            </Group>
          </Stack>
        </form>
      )}
      {id && <Settlement key={JSON.stringify([id, month])} id={id} team={team} month={month} actor={actor} />}
    </Stack>
  );
}
function Settlement({ team, id, month, actor }: { team: string; id: string; month: string; actor?: string }) {
  const { t } = useI18n();
  const client = useQueryClient();
  const [note, setNote] = useState('');
  const [amount, setAmount] = useState('');
  const [complete, setComplete] = useState(false);
  const base = { team_id: team, contract_id: id, month };
  const query = useQuery({
    queryKey: ['contracts', actor, team, month, id],
    queryFn: () => api.post<Result>(path, { ...base, action: 'report' }),
    refetchOnWindowFocus: false,
  });
  const data = query.data;
  const r = data?.report;
  const settle = useMutation({
    mutationFn: async () => {
      if (!r) throw Error();
      return api.post<Result>(path, {
        ...base,
        action: r.revision ? 'adjust' : 'close',
        event_id: crypto.randomUUID(),
        expected_calculated: r.calculated,
        period_revision: r.revision,
        contract_revision: r.contract.revision,
        complete,
        note,
        confirmed: r.revision ? Number(amount) : undefined,
      });
    },
    onSuccess: async () => {
      setComplete(false);
      setAmount('');
      setNote('');
      await client.invalidateQueries({ queryKey: ['contracts', actor, team, month] });
    },
  });
  if (query.error) return <Alert color="red">{String(query.error)}</Alert>;
  if (!data || !r) return null;
  return (
    <Stack>
      <Text>
        {r.from} – {r.to} · {r.contract.timezone} · {r.status}
      </Text>
      <Text>
        {t('contract.calculated')} {r.calculated / 100} {r.contract.currency} · {t('contract.confirmed')}{' '}
        {r.revision ? r.confirmed / 100 : '—'}
      </Text>
      {r.lines.map((l) => (
        <details key={l.service_id}>
          <summary>
            {l.service_id} · {l.availability.status} · {l.credit_bp / 100}%
          </summary>
          <pre style={{ whiteSpace: 'pre-wrap' }}>
            {JSON.stringify(
              { rule: r.contract.obligations.find((o) => o.service_id === l.service_id), ...l },
              null,
              2
            )}
          </pre>
        </details>
      ))}
      <Group>
        <Button onClick={() => downloadCSV('contract-' + month + '.csv', ['\uFEFF', contractCSV(data)])}>
          CSV
        </Button>
      </Group>
      {data.history?.map((h) => (
        <Text key={h.revision}>
          v{h.revision} · {h.recorded_at} · {h.by} · {h.confirmed / 100} {r.contract.currency} · {h.note}
        </Text>
      ))}
      <CostHistory team={team} month={month} currency={r.contract.currency} />
      <ProviderPanel actor={actor} team={team} month={month} id={id} currency={r.contract.currency} />
      {settle.error && <Alert color="red">{String(settle.error)}</Alert>}
      {(r.status === 'accrued' || r.status === 'confirmed') && (
        <>
          {!!r.revision && (
            <TextInput
              type="number"
              label={t('contract.amount')}
              value={amount}
              onChange={(e) => setAmount(e.currentTarget.value)}
            />
          )}
          <TextInput
            label={t('contract.note')}
            value={note}
            onChange={(e) => setNote(e.currentTarget.value)}
          />
          <Checkbox
            checked={complete}
            label={t('contract.complete')}
            onChange={(e) => setComplete(e.currentTarget.checked)}
          />
          <Button
            loading={settle.isPending}
            disabled={!complete || (!!r.revision && (!amount || !note.trim()))}
            onClick={() => settle.mutate()}
          >
            {t(r.revision ? 'contract.adjust' : 'contract.close')}
          </Button>
        </>
      )}
    </Stack>
  );
}

export function profitCSV(data: Result, month: string, id: string) {
  const c = data.contracts.find((v) => v.contract_id === id);
  const p = data.profits?.[id];
  if (!c || !p) return '';
  return [
    csvRow([
      'team',
      'month',
      'customer',
      'contract',
      'currency',
      'fee_minor',
      'fixed_minor',
      'variable_minor',
      'credit_minor',
      'result_minor',
      'margin',
      'complete',
      'expense_revision',
      'period_revision',
    ]),
    csvRow(
      [
        c.team_id,
        month,
        c.customer_id,
        id,
        c.currency,
        p.fee,
        p.fixed,
        p.variable,
        p.compensation,
        p.result,
        p.margin ?? '',
        p.complete,
        data.book?.revision,
        p.period_revision,
      ].map(String)
    ),
  ].join('\r\n');
}

function SourceWindows({ windows }: { windows: Result['source_windows'] }) {
  const { t } = useI18n();
  if (!windows?.length) return null;
  return <Stack gap="xs">
    <Text fw={600}>{t('reconcile.sources')}</Text>
    {windows.map((w) => <Stack key={w.cluster} gap={0}>
      <Text>{w.cluster} · {w.sources.join(', ')} · {w.rules.join(', ')}</Text>
      <Text size="sm">{w.first ?? '—'} – {w.last ?? '—'}</Text>
      <Text size="sm" c={w.hours < w.expected ? 'orange' : undefined}>
        {t('infra.hours')} {w.hours}/{w.expected} · {t('reconcile.missing')} {w.expected - w.hours}
      </Text>
      {w.runs?.map((run, i) => <Text size="xs" key={run.finished + i}>
        {run.finished} · {run.source} · {t(`reconcile.${run.reason}`)} · {t('reconcile.requests')} {run.requests} · {t('reconcile.remaining')} {run.remaining}
        {' · '}{run.from} – {run.to}
      </Text>)}
    </Stack>)}
    <Text size="xs">{t('reconcile.round')}</Text>
  </Stack>;
}

function ProviderPanel({
  team,
  currency,
  actor,
  month,
  id,
}: {
  team: string;
  currency: Contract['currency'];
  actor?: string;
  month: string;
  id: string;
}) {
  const { t } = useI18n();
  const client = useQueryClient();
  const base = { team_id: team, currency, month };
  const key = ['contracts', actor, team, month, 'expenses', currency];
  const [book, setBook] = useState<Book>();
  const query = useQuery({
    queryKey: key,
    queryFn: () => api.post<Result>(path, { ...base, action: 'costs' }),
  });
  const save = useMutation({
    mutationFn: async () => api.post<Result>(path, { ...base, action: 'save_costs', book }),
    onSuccess: (data) => {
      client.setQueryData(key, data);
      setBook(undefined);
    },
  });
  const data = query.data;
  const p = data?.profits?.[id];
  if (query.error) return <Alert color="red">{String(query.error)}</Alert>;
  if (!data || !p || !data.allocation) return null;
  return (
    <Stack>
      <Text fw={700}>
        {t('profit.title')} · {currency} · {p.complete ? t('profit.complete') : t('profit.partial')}
      </Text>
      <Text>
        {t('profit.fee')} {p.fee / 100} · {t('profit.fixed')} {p.fixed / 100} · {t('profit.variable')}{' '}
        {p.variable / 100} · {t('profit.credit')} {p.period_revision ? p.compensation / 100 : '—'}
      </Text>
      <Text>
        {t('profit.result')} {p.result / 100} · {p.margin == null ? '—' : (100 * p.margin).toFixed(2) + '%'}
      </Text>
      {data.book?.import_cluster && (
        <Text>
          OpenCost · {data.book.import_cluster} · {t('infra.hours')} {data.imported_hours}
        </Text>
      )}
      <SourceWindows windows={data.source_windows} />
      {data.comparison && (
        <Stack gap="xs">
          <Text>
            {data.comparison.service_id} · {data.comparison.hour} · 1 h · {data.comparison.cost / 100}{' '}
            {currency}
          </Text>
          <Text>
            {t('infra.per')}{' '}
            {data.comparison.per_thousand == null ? '—' : (data.comparison.per_thousand / 100).toFixed(2)}
          </Text>
          <Text>
            {t('infra.delta')} {data.comparison.deviation == null ? '—' : data.comparison.deviation / 100} ·{' '}
            {t('infra.additional')} {data.comparison.additional / 100} · {data.comparison.reason}
          </Text>
        </Stack>
      )}
      <Text>
        {t('profit.balance')} {data.allocation.unassigned / 100} / {data.allocation.total / 100}
      </Text>
      <Group>
        <Button
          onClick={() => downloadCSV('profit-' + month + '.csv', ['\uFEFF', profitCSV(data, month, id)])}
        >
          CSV · {t('profit.title')}
        </Button>
        <Button variant="light" onClick={() => setBook(data.book)}>
          {t('profit.edit')}
        </Button>
      </Group>
      {!!data.improvements?.length && <Text fw={700}>{t('pilot.title')}</Text>}
      {data.improvements?.map((c) => (
        <details key={c.id}>
          <summary>
            {c.kind} · {c.source} · {c.owner} · {c.due} · {t('pilot.payback')} {c.payback?.toFixed(2) ?? '—'}
          </summary>
          <Text>
            {t('pilot.net')} {c.net / 100} {currency} · {t('pilot.risk')} {c.risk}
          </Text>
          {c.pilot && c.effect && (
            <Stack gap="xs">
              <Text>
                {c.pilot.synthetic ? t('pilot.synthetic') : t('pilot.observed')} · {c.effect.status} ·{' '}
                {c.pilot.unit}
              </Text>
              <Text>
                {t('pilot.sample')} {c.pilot.before.volume} → {c.pilot.after.volume}
              </Text>
              {c.effect.status !== 'insufficient' && (
                <Text>
                  {t('pilot.delta')} {(c.effect.saving / 100).toFixed(2)} {currency} · {t('pilot.merges')}{' '}
                  {(100 * c.effect.wrong_before).toFixed(2)}% → {(100 * c.effect.wrong_after).toFixed(2)}%
                </Text>
              )}
              <Text>
                {t('pilot.rollback')} {c.pilot.rollback}
              </Text>
            </Stack>
          )}
          <pre style={{ whiteSpace: 'pre-wrap' }}>{JSON.stringify(c, null, 2)}</pre>
        </details>
      ))}
      <details>
        <summary>{t('profit.sources')}</summary>
        <pre style={{ whiteSpace: 'pre-wrap' }}>{JSON.stringify(data.allocation.evidence, null, 2)}</pre>
      </details>
      {save.error && <Alert color="red">{String(save.error)}</Alert>}
      {book && <CostEditor book={book} data={data} change={setBook} busy={save.isPending}
        preview={(draft) => api.post<Result>(path, { ...base, action: 'preview_costs', book: draft })}
        cancel={() => setBook(undefined)} save={() => save.mutate()} />}
    </Stack>
  );
}

function CostHistory({ team, currency, month }: { team: string; currency: string; month: string }) {
  const { t } = useI18n();
  const [revision, setRevision] = useState('');
  const [note, setNote] = useState('');
  const [confirmed, setConfirmed] = useState(false);
  const [event, setEvent] = useState('');
  const base = { team_id: team, currency, month };
  const lookup = useMutation({
    mutationFn: (action: 'cost_revision' | 'review_costs') =>
      api.post<Result>(path, {
        ...base,
        action,
        cost_revision: action === 'cost_revision' && revision ? Number(revision) : undefined,
      }),
    onSuccess: () => {
      setEvent(crypto.randomUUID());
      setConfirmed(false);
      setNote('');
    },
  });
  const save = useMutation({
    mutationFn: () =>
      api.post<Result>(path, {
        ...base,
        action: 'finalize_costs',
        event_id: event,
        complete: confirmed,
        input_version: lookup.data?.snapshot?.input_version,
        note,
      }),
  });
  const result = save.data ?? lookup.data;
  const snapshot = result?.snapshot;
  const pending = lookup.isPending || save.isPending;
  const error = lookup.error ?? save.error;
  const preview = result?.cost_status === 'preview';
  return (
    <Stack gap="xs">
      <Group align="end">
        <TextInput type="number" min={1} label={t('profit.revision')} value={revision}
          disabled={pending} onChange={(e) => {
            setRevision(e.currentTarget.value);
            lookup.reset();
            save.reset();
          }} />
        <Button loading={lookup.isPending} disabled={pending || (!!revision && (!Number.isInteger(+revision) || +revision < 1))}
          onClick={() => { save.reset(); lookup.mutate('cost_revision'); }}>{t('profit.load')}</Button>
        <Button variant="light" disabled={pending}
          onClick={() => { save.reset(); lookup.mutate('review_costs'); }}>{t('profit.review')}</Button>
      </Group>
      {error && <Alert color="red">{String(error)}</Alert>}
      {result?.cost_status === 'no_snapshot' && <Text>{t('profit.noSnapshot')}</Text>}
      {snapshot && <>
        <Text fw={700}>{t(preview ? 'profit.preview' : 'profit.saved')} · v{snapshot.revision} · {currency}</Text>
        <SourceWindows windows={snapshot.source_windows} />
        <CostSummary snapshot={snapshot} />
        <details><summary>{snapshot.algorithm} · {snapshot.by} {snapshot.note}</summary>
          <pre style={{ whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>{JSON.stringify(snapshot, null, 2)}</pre>
        </details>
        {preview && result?.can_finalize && <>
          <TextInput label={t('profit.reason')} required={snapshot.revision > 1} disabled={pending}
            value={note} onChange={(e) => setNote(e.currentTarget.value)} />
          <Checkbox checked={confirmed} disabled={pending} onChange={(e) => setConfirmed(e.currentTarget.checked)}
            label={t('profit.confirm')} />
          <Button loading={save.isPending} disabled={!confirmed || (snapshot.revision > 1 && !note.trim())}
            onClick={() => save.mutate()}>{t('profit.finalize')}</Button>
        </>}
        {!preview && <Button variant="light" onClick={() => {
          const url = URL.createObjectURL(new Blob([JSON.stringify(snapshot, null, 2)], { type: 'application/json' }));
          const link = document.createElement('a');
          link.href = url;
          link.download = `costs-${month}-${currency}-v${snapshot.revision}.json`;
          link.click();
          setTimeout(() => URL.revokeObjectURL(url), 1000);
        }}>JSON · v{snapshot.revision}</Button>}
      </>}
      <Text fw={700}>{t('profit.current')}</Text>
    </Stack>
  );
}

export function ContractTerms({ value, services, onChange }: {
  value: Contract;
  services: string[];
  onChange: (value: Contract) => void;
}) {
  const { t } = useI18n();
  const obligations = value.obligations;
  const available = services.filter((id) => !obligations.some((o) => o.service_id === id));
  function update(i: number, patch: Partial<Contract['obligations'][number]>) {
    onChange({ ...value, obligations: obligations.map((o, n) => n === i ? { ...o, ...patch } : o) });
  }
  return (
    <Stack>
      <SimpleGrid cols={{ base: 1, md: 2 }}>
        {(['contract_id', 'customer_id', 'customer_name', 'effective_month', 'timezone'] as const).map((field) => (
          <TextInput key={field} required type={field === 'effective_month' ? 'month' : 'text'}
            readOnly={value.revision > 0 && ['contract_id', 'customer_id', 'timezone'].includes(field)}
            label={t(({ contract_id: 'contract.id', customer_id: 'contract.customer', customer_name: 'contract.name',
              effective_month: 'contract.effective', timezone: 'contract.zone' } as const)[field])}
            value={value[field]} onChange={(e) => onChange({ ...value, [field]: e.currentTarget.value })} />
        ))}
        <TextInput required type="number" min={0} step={1} max={Number.MAX_SAFE_INTEGER}
          label={t('contract.fee') + ' · ' + value.currency} value={Number.isFinite(value.fee) ? value.fee : ''}
          onChange={(e) => onChange({ ...value, fee: e.currentTarget.valueAsNumber })} />
        <TextInput required type="number" min={0} max={10000} step={1} label={t('contract.cap')} value={Number.isFinite(value.cap_bp) ? value.cap_bp : ''}
          onChange={(e) => onChange({ ...value, cap_bp: e.currentTarget.valueAsNumber })} />
        <Select allowDeselect={false} label={t('contract.combine')} value={value.combine}
          data={['highest', 'sum'].map((v) => ({ value: v, label: v === 'sum' ? t('contract.sum') : t('contract.highest') }))}
          onChange={(v) => onChange({ ...value, combine: v === 'sum' ? 'sum' : 'highest' })} />
      </SimpleGrid>
      {obligations.map((o, i) => (
        <Stack key={i} gap="xs">
          <Group align="end">
            <Select label={t('contract.service')} searchable required allowDeselect={false}
              data={[o.service_id, ...available].filter(Boolean)} value={o.service_id || null}
              onChange={(id) => id && update(i, { service_id: id })} />
            {obligations.length > 1 && <Button type="button" variant="subtle"
              onClick={() => onChange({ ...value, obligations: obligations.filter((_, n) => n !== i) })}>{t('contract.remove')}</Button>}
          </Group>
          {o.levels.map((level, j) => (
            <Group align="end" key={j}>
              {(['below_ppm', 'credit_bp'] as const).map((k) => (
                <TextInput key={k} required type="number" step={1}
                  min={k === 'credit_bp' && j ? o.levels[j - 1].credit_bp + 1 : 1}
                  max={k === 'below_ppm' ? (j ? o.levels[j - 1].below_ppm - 1 : 1000000) : 10000}
                  label={t(k === 'below_ppm' ? 'contract.below' : 'contract.credit')} value={Number.isFinite(level[k]) ? level[k] : ''}
                  onChange={(e) => update(i, { levels: o.levels.map((l, n) =>
                    n === j ? { ...l, [k]: e.currentTarget.valueAsNumber } : l) })} />
              ))}
              {o.levels.length > 1 && <Button type="button" variant="subtle"
                onClick={() => update(i, { levels: o.levels.filter((_, n) => n !== j) })}>{t('contract.remove')}</Button>}
            </Group>
          ))}
          <Button type="button" variant="light" disabled={o.levels.length >= 32 || o.levels[o.levels.length - 1].below_ppm <= 1 || o.levels[o.levels.length - 1].credit_bp >= 10000}
            onClick={() => update(i, { levels: [...o.levels, { below_ppm: o.levels[o.levels.length - 1].below_ppm - 1,
              credit_bp: o.levels[o.levels.length - 1].credit_bp + 1 }] })}>{t('contract.addLevel')}</Button>
        </Stack>
      ))}
      <Button type="button" variant="light" disabled={!available.length || obligations.length >= 100}
        onClick={() => onChange({ ...value, obligations: [...obligations, { service_id: available[0],
          levels: [{ below_ppm: 999000, credit_bp: 1000 }] }] })}>{t('contract.addService')}</Button>
    </Stack>
  );
}

type Book = components['schemas']['ProviderBook'];
type Item = components['schemas']['ProviderItem'];

function Shares({ ids, value, change }: {
  ids: string[]; value: Item['shares']; change: (shares: Item['shares']) => void;
}) {
  const { t } = useI18n();
  const total = Object.values(value).reduce((a, b) => a + b, 0);
  return (
    <Group align="end">
      {ids.map((id) => (
        <TextInput key={id} type="number" min={0} max={10000} step={1} label={id + ' · ' + t('ledger.share')}
          value={value[id] ?? ''} onChange={(e) => {
            const shares = { ...value };
            if (e.currentTarget.valueAsNumber > 0) shares[id] = e.currentTarget.valueAsNumber;
            else delete shares[id];
            change(shares);
          }} />
      ))}
      <Text c={total > 10000 ? 'red' : undefined}>{total} / 10000</Text>
    </Group>
  );
}

function utcInput(value?: string) {
  return value && !value.startsWith('0001') ? new Date(value).toISOString().slice(0, 19) : '';
}

export function CostEditor({ book, data, change, preview, save, cancel, busy }: {
  book: Book; data: Result; change: (draft: Book) => void; preview: (draft: Book) => Promise<Result>;
  save: () => void; cancel: () => void; busy: boolean;
}) {
  const { t } = useI18n();
  const quote = useMutation({ mutationFn: preview });
  const ids = data.contracts.map((c) => c.contract_id);
  const work = data.cost_work ?? [];
  const [clusters, setClusters] = useState(book.additional_clusters?.join(', ') ?? '');
  const [resources, setResources] = useState<string[]>([]);
  const services = Array.from(new Set(data.contracts.flatMap((c) => (c.obligations ?? []).map((o) => o.service_id))));
  const imported = (quote.data ?? data).allocation?.evidence?.filter((v) => v.id.startsWith('opencost-') && v.resource) ?? [];
  const keys = Array.from(new Set([...Object.keys(book.mappings ?? {}), ...resources, ...imported.map((v) => v.resource!)]));
  const episodes = Array.from(new Set([...Object.keys(book.episodes), ...work.map((w) => w.episode_id)]));
  const patch = (fields: Partial<Book>) => {
    quote.reset();
    change({ ...book, ...fields });
  };
  const edit = (index: number, fields: Partial<Item>) =>
    patch({ items: book.items.map((row, i) => i === index ? { ...row, ...fields } : row) });
  const overlap = book.items.some((a, i) => a.kind === 'shift' && book.items.slice(0, i).some((b) =>
    b.kind === 'shift' && a.user_id === b.user_id && Date.parse(a.start!) < Date.parse(b.end!) && Date.parse(b.start!) < Date.parse(a.end!)));
  return (
    <form onSubmit={(e) => { e.preventDefault(); quote.mutate(book); }}>
      <fieldset disabled={busy || quote.isPending} style={{ minWidth: 0 }}>
        <legend>{t('profit.edit')}</legend>
        <Stack>
          <Text size="sm">{t('profit.help')}</Text>
          <TextInput label={t('reconcile.primary')} value={book.import_cluster ?? ''}
            onChange={(e) => {
              const value = e.currentTarget.value;
              if (!value) setClusters('');
              patch(value ? { import_cluster: value } : { import_cluster: undefined, additional_clusters: undefined, combine_infra: false });
            }} />
          {book.import_cluster && <>
            <TextInput label={t('reconcile.clusters')} value={clusters} onChange={(e) => {
              const value = e.currentTarget.value;
              setClusters(value);
              patch({ additional_clusters: value.split(',').map((v) => v.trim()).filter(Boolean) });
            }} />
            <Checkbox label={t('reconcile.mix')} checked={!!book.combine_infra} onChange={(e) => patch({ combine_infra: e.currentTarget.checked })} />
            {keys.map((key) => {
              const m = book.mappings?.[key];
              const amount = imported.find((v) => v.resource === key)?.amount;
              const update = (service: string, shares: Record<string, number>) => {
                setResources(keys);
                const mappings = { ...book.mappings };
                if (service) mappings[key] = { service_id: service, shares };
                else delete mappings[key];
                patch({ mappings });
              };
              return <Stack key={key} gap="xs">
                <Text>{key} · {amount == null ? '—' : amount / 100}</Text>
                <Select clearable label={t('reconcile.use')} data={services} value={m?.service_id ?? null}
                  onChange={(service) => update(service ?? '', {})} />
                {m && <Shares ids={ids} value={m.shares} change={(shares) => update(m.service_id, shares)} />}
              </Stack>;
            })}
          </>}
          <Group>
            {ids.map((id) => <TextInput key={id} label={id + ' · ' + t('ledger.plan')} type="number"
              min={0} max={Number.MAX_SAFE_INTEGER} value={book.planned_costs?.[id] ?? ''}
              onChange={(e) => {
                const planned_costs = { ...book.planned_costs };
                if (e.currentTarget.value) planned_costs[id] = e.currentTarget.valueAsNumber;
                else delete planned_costs[id];
                patch({ planned_costs });
              }} />)}
          </Group>
          {book.items.map((row, i) => (
            <Stack key={i} gap="xs">
              <Group align="end">
                <TextInput required label={t('ledger.source')} value={row.id}
                  onChange={(e) => edit(i, { id: e.currentTarget.value })} />
                <Select label={t('ledger.kind')} allowDeselect={false} value={row.kind}
                  data={(['infra', 'shift', 'channel'] as const).map((v) => ({ value: v, label: t(`ledger.${v}`) }))}
                  onChange={(v) => v && edit(i, { kind: v, user_id: undefined, start: undefined, end: undefined })} />
                <TextInput label={t('contract.service')} value={row.service_id ?? ''}
                  onChange={(e) => edit(i, { service_id: e.currentTarget.value })} />
                <TextInput required type="number" min={0} max={Number.MAX_SAFE_INTEGER}
                  label={t('work.amount')} value={Number.isFinite(row.amount) ? row.amount : ''}
                  onChange={(e) => edit(i, { amount: e.currentTarget.valueAsNumber })} />
                {book.combine_infra && row.kind === 'infra' && <TextInput required label={t('reconcile.key')}
                  value={row.resource ?? ''} onChange={(e) => edit(i, { resource: e.currentTarget.value })} />}
                <Checkbox label={t('profit.fixed')} checked={row.fixed}
                  onChange={(e) => edit(i, { fixed: e.currentTarget.checked })} />
                <Button type="button" variant="subtle" onClick={() => patch({ items: book.items.filter((_, n) => n !== i) })}>
                  {t('contract.remove')}
                </Button>
              </Group>
              {row.kind === 'shift' && <Group>
                <TextInput required label={t('work.user') + ' ID'} value={row.user_id ?? ''}
                  onChange={(e) => edit(i, { user_id: e.currentTarget.value })} />
                {(['start', 'end'] as const).map((field) => (
                  <TextInput key={field} required type="datetime-local" step={1} value={utcInput(row[field])}
                    label={t(field === 'start' ? 'ledger.start' : 'ledger.end')}
                    onChange={(e) => edit(i, { [field]: e.currentTarget.value ? new Date(e.currentTarget.value + 'Z').toISOString() : undefined })} />
                ))}
              </Group>}
              <Shares ids={ids} value={row.shares ?? {}} change={(shares) => edit(i, { shares })} />
            </Stack>
          ))}
          <Button type="button" variant="light" onClick={() => patch({ items: [...book.items,
            { id: '', kind: 'infra', fixed: true, amount: 0, shares: {} }] })}>{t('ledger.add')}</Button>
          {overlap && <Alert color="red">{t('ledger.overlap')}</Alert>}
          {episodes.map((ep) => (
            <details key={ep}>
              <summary>{t('ledger.episode')} · {ep}</summary>
              <Shares ids={ids} value={book.episodes[ep] ?? {}} change={(shares) => {
                const episodes = { ...book.episodes };
                if (Object.keys(shares).length) episodes[ep] = shares;
                else delete episodes[ep];
                patch({ episodes });
              }} />
              {work.filter((w) => w.episode_id === ep).map((w) => (
                <TextInput key={w.id} label={t('ledger.exclude') + ' · ' + [w.id, w.user_id, w.start, w.source].filter(Boolean).join(' · ')}
                  maxLength={500} value={book.exclusions?.[w.id] ?? ''} onChange={(e) => {
                    const exclusions = { ...book.exclusions };
                    if (e.currentTarget.value) exclusions[w.id] = e.currentTarget.value;
                    else delete exclusions[w.id];
                    patch({ exclusions });
                  }} />
              ))}
            </details>
          ))}
          <Checkbox label={t('profit.complete')} checked={book.complete}
            onChange={(e) => patch({ complete: e.currentTarget.checked })} />
          {quote.error && <Alert color="red">{String(quote.error)}</Alert>}
          {quote.data?.allocation && <>
            <Text>{t('profit.balance')} {quote.data.allocation.unassigned / 100} / {quote.data.allocation.total / 100}</Text>
            <SourceWindows windows={quote.data.source_windows} />
            {Object.entries(quote.data.profits ?? {}).map(([id, next]) => <Text key={id}>
              {id} · {t('reconcile.delta')} {(next.result - (data.profits?.[id]?.result ?? 0)) / 100}
            </Text>)}
            {quote.data.allocation.evidence?.filter((v) => v.resource).map((v) => {
              const paid = quote.data?.allocation?.lines?.filter((x) => x.source === v.id).reduce((sum, x) => sum + x.amount, 0) ?? 0;
              return <Text key={v.id}>{v.resource} · {t('reconcile.gap')} {(v.amount - paid) / 100}</Text>;
            })}
            {quote.data.allocation.lines?.map((line, i) =>
              <Text key={i}>{line.contract_id} · {line.source} · {line.amount / 100}</Text>)}
          </>}
          <Group>
            <Button type="submit" disabled={overlap} loading={quote.isPending}>{t('profit.preview')}</Button>
            <Button type="button" disabled={!quote.data || overlap} loading={busy} onClick={save}>{t('work.save')}</Button>
            <Button type="button" variant="subtle" onClick={cancel}>{t('contract.cancel')}</Button>
          </Group>
        </Stack>
      </fieldset>
    </form>
  );
}

type Snapshot = NonNullable<Result['snapshot']>;

export function costCSV(snapshot: Snapshot) {
  const keys = ['dimension', 'id', 'loss', 'expense', 'fee', 'compensation', 'result', 'margin', 'plan'] as const;
  return [
    csvRow(['team', 'month', 'currency', 'revision', ...keys]),
    ...(snapshot.summary ?? []).map((r) => csvRow([snapshot.team_id, snapshot.month, snapshot.currency,
      String(snapshot.revision), ...keys.map((k) => String(r[k] ?? ''))])),
  ].join('\r\n');
}

function CostSummary({ snapshot }: { snapshot: Snapshot }) {
  const { t } = useI18n();
  const money = (n: number) => (n / 100).toFixed(2);
  return (
    <Stack gap="xs">
      {snapshot.summary ? <>
        {(['contract', 'customer', 'service'] as const).map((dimension) => (
          <Table.ScrollContainer minWidth={760} key={dimension}>
            <Table striped>
              <Table.Thead>
                <Table.Tr>
                  <Table.Th>{t(dimension === 'customer' ? 'ledger.customers' : dimension === 'service' ? 'ledger.services' : 'contract.id')}</Table.Th>
                  {(['ledger.loss', 'ledger.cost', 'profit.credit', 'ledger.revenue', 'profit.result', 'ledger.actual'] as const)
                    .map((key) => <Table.Th key={key}>{t(key)}</Table.Th>)}
                </Table.Tr>
              </Table.Thead>
              <Table.Tbody>
                {snapshot.summary?.filter((r) => r.dimension === dimension).map((r) => (
                  <Table.Tr key={r.id}>
                    <Table.Td>{r.id || '—'}</Table.Td>
                    {[r.loss, r.expense, r.compensation, r.fee].map((n, i) => <Table.Td key={i}>{money(n)}</Table.Td>)}
                    <Table.Td>{money(r.result)} · {r.margin == null ? '—' : (r.margin * 100).toFixed(2) + '%'}</Table.Td>
                    <Table.Td>{r.plan == null ? '—' : money(r.plan) + ' / ' + money(r.expense)}</Table.Td>
                  </Table.Tr>
                ))}
              </Table.Tbody>
            </Table>
          </Table.ScrollContainer>
        ))}
        {snapshot.event_id && <Button variant="light" onClick={() =>
          downloadCSV(`costs-${snapshot.month}-${snapshot.currency}-v${snapshot.revision}.csv`, ['\uFEFF', costCSV(snapshot)])}>
          CSV · v{snapshot.revision}
        </Button>}
      </> : Object.entries(snapshot.profits).map(([id, p]) => <Text key={id}>{id} · {money(p.result)}</Text>)}
      {snapshot.previous_revision && <Text fw={600}>{t('ledger.previous')} · v{snapshot.previous_revision}</Text>}
      {snapshot.changes?.map((row, i) => <Text key={i}>
        {row.contract_id} · {row.kind} · {row.source} · {money(row.before)} → {money(row.after)} · {t('ledger.difference')} {money(row.delta)}
      </Text>)}
      <details>
        <summary>{t('work.source')}</summary>
        {snapshot.allocation?.lines?.map((row, i) => <Text key={i}>
          {row.contract_id} · {row.service_id ?? t('ledger.unknown')} · {row.source} · {money(row.amount)}
        </Text>)}
        {snapshot.losses?.map((row) => <Text key={row.outage_id}>
          {t('ledger.loss')} · {row.service_id} · {row.outage_id} · {money(row.amount)}
        </Text>)}
      </details>
    </Stack>
  );
}

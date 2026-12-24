import { useState } from 'react';
import { createPortal } from 'react-dom';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import {
  Alert,
  Button,
  Checkbox,
  Group,
  Modal,
  NumberInput,
  Paper,
  Select,
  SimpleGrid,
  Stack,
  Text,
  Textarea,
  TextInput,
} from '@mantine/core';
import type { components } from '../api/schema';
import { api } from '../api/client';
import { useI18n } from '../i18n/I18nProvider';

type Service = components['schemas']['ImpactService'];
type Report = components['schemas']['ImpactReport'];
type Row = Report['rows'][number];
type Review = components['schemas']['ImpactReview'];
const models = ['revenue', 'profit', 'labor', 'recovery', 'sla'] as const;
const causes = ['internal', 'provider', 'maintenance', 'handover', 'other'] as const;
const total = (v: Review) => v.actual + v.penalty + v.recovery;

export function ImpactSettings({
  s,
  set,
  catalog,
  advanced,
}: {
  s: Service;
  set: (v: Service) => void;
  catalog: Report['catalog'];
  advanced: boolean;
}) {
  const { t } = useI18n();
  const rules = s.escalations ?? [];
  function patch(i: number, values: Partial<(typeof rules)[number]>) {
    set({ ...s, escalations: rules.map((r, j) => (i === j ? { ...r, ...values } : r)) });
  }
  return (
    <>
      <SimpleGrid className="nxs-field-grid" type="container" cols={{ base: 1, '28rem': 2 }}>
        <Select
          clearable
          label={t('ops.priority')}
          data={['P1', 'P2', 'P3', 'P4']}
          placeholder={t('ops.unknown')}
          value={s.priority || null}
          onChange={(v) => set({ ...s, priority: v ?? '' })}
        />
        <Select
          label={t('ops.model')}
          data={models.map((value) => ({ value, label: t(`ops.${value}`) }))}
          value={s.model || 'revenue'}
          allowDeselect={false}
          onChange={(v) => set({ ...s, model: v ?? 'revenue' })}
        />
      </SimpleGrid>
      <NumberInput
        min={0}
        max={525600}
        allowDecimal={false}
        label={t('ops.timeout')}
        value={s.stale_minutes ?? 0}
        onChange={(v) => set({ ...s, stale_minutes: Number(v) })}
      />
      {advanced && (
        <>
          <TextInput
            label={t('ops.customer')}
            value={s.customer ?? ''}
            onChange={(e) => set({ ...s, customer: e.currentTarget.value })}
          />
          <TextInput
            label={t('ops.promql')}
            value={s.promql ?? ''}
            onChange={(e) => set({ ...s, promql: e.currentTarget.value })}
          />
          <Select clearable label={t('orders.unit')} value={s.order_unit||null} data={['counter','per_second']}
            onChange={v=>set({...s,order_unit:v==='counter'||v==='per_second'?v:undefined})}/>
          {rules.map((r, i) => (
            <Paper key={i} p="sm" withBorder>
              <Stack>
                <SimpleGrid className="nxs-field-grid" type="container" cols={{ base: 1, '28rem': 2 }}>
                  <Select
                    required
                    searchable
                    label={t('ops.recipient')}
                    data={(catalog.users ?? []).map((u) => ({ value: u.id, label: u.name }))}
                    value={r.user_id || null}
                    onChange={(v) => patch(i, { user_id: v ?? '' })}
                  />
                  <NumberInput
                    required
                    min={0.01}
                    decimalScale={2}
                    label={t('ops.threshold') + ' · ' + (s.currency ?? 'RUB')}
                    value={r.limit / 100}
                    onChange={(v) => patch(i, { limit: Math.round(Number(v) * 100) })}
                  />
                </SimpleGrid>
                <Group>
                  <Checkbox
                    checked={r.per_minute}
                    onChange={(e) => patch(i, { per_minute: e.currentTarget.checked })}
                    label={t('ops.perMinute')}
                  />
                  <Button
                    variant="subtle"
                    color="red"
                    onClick={() => set({ ...s, escalations: rules.filter((_, j) => i !== j) })}
                  >
                    {t('ops.delete')}
                  </Button>
                </Group>
              </Stack>
            </Paper>
          ))}
          <Button
            variant="light"
            onClick={() =>
              set({ ...s, escalations: [...rules, { user_id: '', limit: 0, per_minute: false }] })
            }
          >
            {t('ops.rule')}
          </Button>
        </>
      )}
    </>
  );
}

export function ReviewButton({ row, report }: { row: Row; report: Report }) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const [actual, setActual] = useState<number | string>('');
  const [penalty, setPenalty] = useState<number | string>(0);
  const [recovery, setRecovery] = useState<number | string>(0);
  const [cause, setCause] = useState('internal');
  const [note, setNote] = useState('');
  const client = useQueryClient();
  const save = useMutation({
    mutationFn: () =>
      api.post('/api/v1/business-impact/review', {
        outage_id: row.id,
        actual: Math.round(Number(actual) * 100),
        penalty: Math.round(Number(penalty) * 100),
        recovery: Math.round(Number(recovery) * 100),
        cause,
        note,
      }),
    onSuccess: async () => {
      setOpen(false);
      await client.invalidateQueries({ queryKey: ['business-impact'] });
    },
  });
  const review = row.review;
  function show() {
    setActual(review ? review.actual / 100 : '');
    setPenalty((review?.penalty ?? 0) / 100);
    setRecovery((review?.recovery ?? 0) / 100);
    setCause(review?.cause || 'internal');
    setNote(review?.note ?? '');
    setOpen(true);
  }
  return (
    <>
      <Button size="xs" variant="subtle" onClick={show}>
        {review ? t('common.edit') : t('ops.review')}
      </Button>
      <Modal opened={open} onClose={() => setOpen(false)} title={row.name + ' · ' + report.currency}>
        <Stack>
          <Text size="sm">{t('ops.whole')}</Text>
          <NumberInput
            required
            min={0}
            decimalScale={2}
            label={t('ops.actual')}
            value={actual}
            onChange={setActual}
          />
          <NumberInput
            min={0}
            decimalScale={2}
            label={t('ops.recovery')}
            value={recovery}
            onChange={setRecovery}
          />
          {report.previous && (
            <NumberInput
              min={0}
              decimalScale={2}
              label={t('ops.sla')}
              value={penalty}
              onChange={setPenalty}
            />
          )}
          <Select
            allowDeselect={false}
            label={t('ops.cause')}
            value={cause}
            onChange={(v) => setCause(v ?? 'internal')}
            data={causes.map((value) => ({ value, label: t(`ops.${value}`) }))}
          />
          <Textarea
            label={t('ops.comment')}
            maxLength={2000}
            value={note}
            onChange={(e) => setNote(e.currentTarget.value)}
          />
          {save.error && <Alert color="red">{save.error.message}</Alert>}
          <Button disabled={actual === ''} onClick={() => save.mutate()} loading={save.isPending}>
            {t('common.save')}
          </Button>
        </Stack>
      </Modal>
    </>
  );
}

export function Metric({ row, at }: { row: Row; at: string }) {
  const { t } = useI18n();
  const q = useMutation({
    mutationFn: () =>
      api.get<{ value: number }>('/api/v1/business-impact/metric', { service_id: row.service_id, at }),
  });
  return (
    <>
      <Button size="xs" variant="subtle" loading={q.isPending} onClick={() => q.mutate()}>
        Prometheus
      </Button>
      {q.data && (
        <Text size="xs">
          {t('ops.metric')} · {q.data.value}
        </Text>
      )}
      {q.error && (
        <Text size="xs" c="red">
          {t('ops.metricError')}
        </Text>
      )}
    </>
  );
}

export function ImpactSummary({
  r,
  money,
  scope,
}: {
  r: Report;
  money: (v: number) => string;
  scope: string;
}) {
  const { t, locale, timeZone } = useI18n();
  const [investment, setInvestment] = useState<number | string>('');
  const [reduction, setReduction] = useState<number | string>('');
  const saving = Math.round((r.total * Number(reduction)) / 100);
  const confirmed = r.rows.filter(
    (row) => row.review && row.ended_at && Date.parse(row.ended_at) <= Date.parse(r.to),
  );
  const sum = confirmed.reduce((n, row) => n + total(row.review!), 0);
  const customers = new Map<string, number>(),
    repeat = new Map<string, number>();
  for (const row of r.rows) {
    const key = row.customer || t('ops.unassigned');
    customers.set(key, (customers.get(key) ?? 0) + row.cost);
    repeat.set(row.service_id, (repeat.get(row.service_id) ?? 0) + 1);
  }
  const date = (v: string) => new Date(v).toLocaleString(locale, { timeZone });
  return (
    <Paper p="md" withBorder>
      <Stack gap="xs">
        <Text fw={600}>
          {t('ops.total')} · {money(sum)} · {t('ops.confirmed')} {confirmed.length}
        </Text>
        <Text size="xs">{t('ops.whole')}</Text>
        {r.previous && (
          <>
            <Text fw={500}>{t('ops.customerTotal')}</Text>
            {[...customers].map(([key, v]) => (
              <Text key={key} size="sm">
                {key} · {money(v)}
              </Text>
            ))}
            {confirmed.length > 0 && <Text fw={500}>{t('ops.breakdown')}</Text>}
            <Group>
              {causes.map((c) => {
                const rows = confirmed.filter((row) => row.review?.cause === c);
                return rows.length ? (
                  <Text key={c} size="sm">
                    {t(`ops.${c}`)} · {money(rows.reduce((n, x) => n + total(x.review!), 0))}
                  </Text>
                ) : null;
              })}
            </Group>
            <Text size="sm">
              {t('ops.repeat')} ·{' '}
              {[...repeat]
                .filter(([, n]) => n > 1)
                .map(([id, n]) => r.rows.find((x) => x.service_id === id)?.name + ' × ' + n)
                .join(', ') || '—'}
            </Text>
            <Group grow>
              <NumberInput
                min={0}
                decimalScale={2}
                label={t('ops.invest') + ' · ' + r.currency}
                value={investment}
                onChange={setInvestment}
              />
              <NumberInput
                min={0}
                max={100}
                label={t('ops.reduction')}
                value={reduction}
                onChange={setReduction}
              />
            </Group>
            {reduction !== '' && (
              <Text>
                {t('ops.saving')} · {money(saving)} · {t('ops.payback')} ·{' '}
                {saving > 0 && investment !== '' ? ((Number(investment) * 100) / saving).toFixed(2) : '—'}
              </Text>
            )}
            <Button variant="default" w="fit-content" onClick={() => window.print()}>
              {t('ops.pdf')}
            </Button>
            {createPortal(
              <div id="impact-print" style={{ display: 'none' }}>
                <style>
                  {
                    '@media print{body > *:not(#impact-print){display:none!important} #impact-print{display:block!important;background:white;color:black;font:11pt sans-serif} #impact-print table{width:100%;border-collapse:collapse} #impact-print td,#impact-print th{border-bottom:1px solid #bbb;padding:6px;text-align:left} #impact-print tr{break-inside:avoid}}'
                  }
                </style>
                <h1>
                  {t('impact.title')} · {r.currency}
                </h1>
                <p>
                  {scope} · {date(r.from)} – {date(r.to)} · {timeZone}
                </p>
                <p>
                  {t('impact.total')} · {money(r.total)} · {t('impact.previous')} · {money(r.previous.total)}
                </p>
                <p>
                  {t('ops.total')} · {money(sum)} · {t('ops.confirmed')} {confirmed.length}
                </p>
                <p>{t('ops.whole')}</p>
                <table>
                  <thead>
                    <tr>
                      {[
                        t('impact.service'),
                        t('impact.start'),
                        t('impact.end'),
                        t('impact.total'),
                        t('ops.total'),
                      ].map((v) => (
                        <th key={v}>{v}</th>
                      ))}
                    </tr>
                  </thead>
                  <tbody>
                    {r.rows.map((row) => (
                      <tr key={row.id}>
                        <td>
                          {row.name} {row.customer}
                        </td>
                        <td>{date(row.started_at)}</td>
                        <td>{row.ended_at ? date(row.ended_at) : t('impact.open')}</td>
                        <td>{money(row.cost)}</td>
                        <td>{confirmed.includes(row) ? money(total(row.review!)) : '—'}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>,
              document.body,
            )}
          </>
        )}
      </Stack>
    </Paper>
  );
}

export function OrderPanel({row,money}:{row:Row;money:(n:number)=>string}) {
  type Result=components['schemas']['OrderResult'];
  const {t}=useI18n();
  const [open,setOpen]=useState(false);
  const [margin,setMargin]=useState(0);
  const [delayed,setDelayed]=useState(0);
  const [refunds,setRefunds]=useState(0);
  const [weeks,setWeeks]=useState('');
  const query=useMutation({
    mutationFn:(save:boolean)=>api.post<Result>('/api/v1/business-impact/orders',{
      outage_id:row.id,input:save?{revision:revision,margin:Math.round(margin*100),delayed,refunds,
        promotions:weeks.trim()?weeks.split(',').map(Number):[]}:undefined}),
    onSuccess:({evidence})=>{
      const v=evidence.input;
      setRevision(v.revision);setMargin(v.margin/100);setDelayed(v.delayed);setRefunds(v.refunds);setWeeks(v.promotions?.join(',')??'');
    }
  });
  const [revision,setRevision]=useState(0);
  const r=query.data;
  const samples = r?.evidence.samples ?? [];
  const current = samples.find((sample) => sample.week === 0);
  const peers = Array.from({ length: 6 }, (_, index) => {
    const week = index + 1;
    const sample = samples.find((v) => v.week === week);
    const reason = !sample ? t('reconcile.absent')
      : r?.evidence.input.promotions?.includes(week) ? t('reconcile.promo')
      : sample.status === 'excluded' ? t('reconcile.excluded')
      : sample.status !== 'complete' || sample.orders == null ? t('reconcile.incomplete')
      : sample.version !== current?.version || sample.unit !== current?.unit ? t('reconcile.different') : '';
    return { week, sample, reason };
  });
  const e=r?.estimate;
  return <>
    <Button size="xs" variant="subtle" onClick={()=>{setOpen(true);query.mutate(false);}}>{t('orders.title')}</Button>
    <Modal opened={open} onClose={()=>setOpen(false)} title={t('orders.title')}>
      <Stack>
        <Text>{t('orders.tariff')} · {money(row.cost)}</Text>
        {query.error && <Alert color="red">{String(query.error)}</Alert>}
        {r && <>
          <Text>{t('orders.selected')} · {t(`orders.${r.selected}`)} · {money(r.amount??row.cost)}</Text>
          <Text size="sm">PromQL · {r.evidence.timezone} · {current?.unit}</Text>
          <code style={{overflowWrap:'anywhere'}}>{r.evidence.promql || current?.version || '—'}</code>
          <Text>{t('reconcile.measured')} · {current?.orders ?? '—'}</Text>
          <Text>{t('reconcile.eligible')} · {peers.filter((v) => !v.reason).length} / 6</Text>
          {peers.map(({week, sample, reason}) => <Text key={week} size="xs" c={reason ? 'dimmed' : undefined}>
            −{week} · {sample && <>{sample.from} – {sample.to} · </>}{reason || sample?.orders}
          </Text>)}
          {r.selected==='tariff' && <Text>{t('orders.fallback')}</Text>}
          {e && <>
            <Text>{t('orders.orders')} · {money(e.amount)} ({money(e.low)} – {money(e.high)})</Text>
            <Text>{t('orders.baseline')} · {e.expected.toFixed(2)} / {e.actual.toFixed(2)}</Text>
            <Text>{t('orders.error')} · {e.mae.toFixed(2)} (n={e.count})</Text>
          </>}
          <details><summary>{t('orders.data')}</summary><pre style={{whiteSpace:'pre-wrap'}}>{JSON.stringify(r.evidence,null,2)}</pre></details>
          <NumberInput min={0} decimalScale={2} label={t('orders.margin')} value={margin} onChange={v=>setMargin(Number(v))}/>
          <NumberInput min={0} allowDecimal={false} label={t('orders.delayed')} value={delayed} onChange={v=>setDelayed(Number(v))}/>
          <NumberInput min={0} allowDecimal={false} label={t('orders.refunds')} value={refunds} onChange={v=>setRefunds(Number(v))}/>
          <TextInput label={t('orders.skip')} value={weeks} onChange={e=>setWeeks(e.currentTarget.value)}/>
          <Button disabled={!margin} onClick={()=>query.mutate(true)}>{t('work.save')}</Button>
        </>}
      </Stack>
    </Modal>
  </>;
}

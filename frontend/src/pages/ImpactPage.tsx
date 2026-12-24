import { ContractPanel } from './ContractPanel';
import { WorkPanel } from './WorkPanel';
import { currencies } from './impact-currencies';
import { ImpactSettings, ImpactSummary, Metric, ReviewButton, OrderPanel } from './ImpactDetails';
import { toLocalInput, toIso } from './schedule-utils';
import { csvRow, downloadCSV } from '../ui/csv';
import { useState } from 'react';
import { Link, useSearchParams } from 'react-router';
import {
  Alert,
  Autocomplete,
  Anchor,
  Button,
  Checkbox,
  Group,
  Loader,
  Modal,
  MultiSelect,
  NumberInput,
  Paper,
  Progress,
  Select,
  SimpleGrid,
  Stack,
  Table,
  Tabs,
  Text,
  Textarea,
  TextInput,
  Title,
} from '@mantine/core';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '../api/client';
import type { components } from '../api/schema';
import { useAuth } from '../auth/AuthProvider';
import { PageHeader } from '../components/common';
import { StatTile } from '../components/StatTile';
import { useI18n } from '../i18n/I18nProvider';

type Report = components['schemas']['ImpactReport'];
type Service = components['schemas']['ImpactService'];
type Catalog = Report['catalog'];
type Grant = { team_id: string; user_id: string; enabled: boolean };
const endpoint = '/api/v1/business-impact';
const options = (items: Catalog['teams']) => items.map(({ id, name }) => ({ value: id, label: name }));
const clock = (minutes: number) =>
  String(Math.floor(minutes / 60)).padStart(2, '0') + ':' + String(minutes % 60).padStart(2, '0');
const minutes = (value: string) => {
  const [h, m] = value.split(':').map(Number);
  return h * 60 + m;
};
const freshRule = () => ({ integration_id: '', labels: { alertname: '' }, percent: 100 });
function freshService(team: string): Service {
  return {
    team_id: team,
    stale_minutes: 60,
    model: 'revenue',
    name: '',
    rate: 0,
    off_rate: 0,
    timezone: Intl.DateTimeFormat().resolvedOptions().timeZone,
    days: [1, 2, 3, 4, 5, 6, 7],
    start: 0,
    end: 0,
    rules: [freshRule()],
    enabled: true,
  };
}

export function impactCSV(report: Report, headers: string[]) {
  const records = report.rows.map((r) => [
    r.name,
    r.started_at,
    r.ended_at ?? '',
    (r.seconds / 60).toFixed(2),
    (r.cost / 100).toFixed(2),
    report.from,
    report.to,
    r.id,
    ...(report.previous
      ? [
          r.analysis?.revenue_group ?? '',
          ((r.analysis?.excluded_cost ?? 0) / 100).toFixed(2),
          r.analysis?.first_ack_at ?? '',
          ...[
            r.analysis?.before_ack,
            r.analysis?.after_ack,
            r.analysis?.without_ack,
            r.analysis?.cumulative_cost,
          ].map((v) => ((v ?? 0) / 100).toFixed(2)),
          ...[r.analysis?.reached_threshold, r.analysis?.next_threshold].map((v) =>
            v ? (v / 100).toFixed(2) : '',
          ),
        ]
      : []),
    r.priority ?? '',
    r.customer ?? '',
    r.model || 'revenue',
    ...[r.review?.actual, r.review?.penalty, r.review?.recovery].map((v) =>
      v == null ? '' : (v / 100).toFixed(2),
    ),
    r.review?.cause ?? '',
    r.review?.note ?? '',
  ]);
  return '\uFEFF' + [headers, ...records].map(csvRow).join('\r\n');
}
function download(report: Report, headers: string[]) {
  downloadCSV('business-impact-' + (report.currency ?? 'RUB') + '-' + report.from.slice(0, 10) + '.csv', [
    impactCSV(report, headers),
  ]);
}

export default function ImpactPage() {
  const { identity } = useAuth();
  const [params, setParams] = useSearchParams();
  const [currency, setCurrency] = useState<NonNullable<Service['currency']>>(
    () => currencies.find((v) => v === params.get('currency')) ?? 'RUB',
  );
  const group = params.get('group_id');
  const { t, locale, timeZone } = useI18n();
  const [team, setTeam] = useState<string | null>(params.get('team_id'));
  const [customer, setCustomer] = useState('');
  const [from, setFrom] = useState(() =>
    toLocalInput(params.get('from') || new Date(Date.now() - 29 * 86400000).toISOString(), timeZone),
  );
  const [to, setTo] = useState(() =>
    toLocalInput(params.get('to') || new Date(Date.now() + 86400000).toISOString(), timeZone),
  );
  const iso = (v: string, key: string) =>
    params.get(key) && toLocalInput(params.get(key)!, timeZone) === v ? params.get(key)! : toIso(v, timeZone);
  const since = iso(from, 'from'),
    until = iso(to, 'to');
  const [editing, setEditing] = useState<Service | null>(null);
  const client = useQueryClient();
  const allowed = !!identity?.business_impact;
  const valid =
    Date.parse(since) < Date.now() &&
    Date.parse(since) < Date.parse(until) &&
    Date.parse(until) - Date.parse(since) <= 366 * 86400000;
  const query = useQuery({
    queryKey: ['business-impact', identity?.id, currency, team, since, until, group, customer],
    queryFn: ({ signal }) =>
      api.get<Report>(
        endpoint,
        { currency, team_id: team, group_id: group, from: since, to: until, customer },
        signal,
      ),
    enabled: allowed && valid,
    retry: false,
    gcTime: 0,
    refetchInterval: 60000,
  });
  const save = useMutation({
    mutationFn: (body: Service | Grant) => api.post(endpoint + ('user_id' in body ? '/managers' : ''), body),
    onSuccess: async (_, body) => {
      if ('currency' in body && body.currency) setCurrency(body.currency);
      setEditing(null);
      await client.invalidateQueries({ queryKey: ['business-impact'] });
    },
  });
  if (!allowed) return <Alert>{t('impact.permission')}</Alert>;
  const r = query.data;
  const c = r?.catalog;
  const money = (value: number) =>
    new Intl.NumberFormat(locale, { style: 'currency', currency }).format(value / 100);
  const names = new Map(c?.teams.map((item) => [item.id, item.name]));
  const services =
    c?.services.filter((s) => (s.currency ?? 'RUB') === currency && (!team || s.team_id === team)) ?? [];
  const now = Date.parse(until) >= Date.now();
  const headers = [
    t('impact.service'),
    t('impact.start'),
    t('impact.end'),
    t('impact.duration'),
    t('impact.total') + ' (' + currency + ')',
  ];
  const extraHeaders = r?.previous
    ? [
        t('impact.revenue'),
        t('impact.excluded'),
        t('impact.ack'),
        t('impact.before'),
        t('impact.after'),
        t('impact.without'),
        t('impact.cumulative'),
        t('impact.reached'),
        t('impact.next'),
      ]
    : [];
  const edit = (s: Service) => {
    save.reset();
    setEditing(s);
  };
  return (
    <>
      <PageHeader title={t('impact.title')} description={t('impact.desc')} />
      {group && (
        <Alert mb="sm" withCloseButton onClose={() => setParams({})}>
          {t('group.groupId')} · {group}
        </Alert>
      )}
      <Group align="end" mb="md">
        <Select
          label={t('impact.currency')}
          searchable
          allowDeselect={false}
          data={currencies}
          value={currency}
          onChange={(v) => {
            if (v) setCurrency(v as typeof currency);
          }}
          w={120}
        />
        <Select
          label={t('impact.team')}
          placeholder={t('impact.all')}
          data={options(c?.teams ?? [])}
          value={team}
          clearable
          onChange={setTeam}
        />
        <TextInput
          type="datetime-local"
          label={t('ops.begin')}
          value={from}
          onChange={(e) => setFrom(e.target.value)}
        />
        <TextInput
          type="datetime-local"
          label={t('ops.end')}
          value={to}
          onChange={(e) => setTo(e.target.value)}
        />
        {(r?.previous || customer) && (
          <Autocomplete
            label={t('ops.customer')}
            value={customer}
            onChange={setCustomer}
            data={[...new Set(c?.services.flatMap((v) => (v.customer ? [v.customer] : [])) ?? [])]}
          />
        )}
      </Group>
      <Text size="xs" c={valid ? 'dimmed' : 'red'} mb="md">
        {t('ops.range')} · {timeZone}
      </Text>
      {!valid ? null : query.isError ? (
        <Alert color="red">{t('impact.error')}</Alert>
      ) : !r || !c ? (
        <Loader />
      ) : (
        <Tabs defaultValue="report" keepMounted={false}>
          <Tabs.List mb="md">
            {!group && !customer && services.some(s=>s.objectives?.target_ppm) && <Tabs.Tab value="slo">SLO</Tabs.Tab>}
            {!!r.previous && !!team && !group && !customer && (r.admin || identity?.role==='manager' || identity?.finance) && <Tabs.Tab value="contracts">{t('contract.title')}</Tabs.Tab>}
            <Tabs.Tab value="work">{t('work.title')}</Tabs.Tab>
            <Tabs.Tab value="report">{t('impact.total')}</Tabs.Tab>
            {r.admin && <Tabs.Tab value="services">{t('impact.services')}</Tabs.Tab>}
            {r.admin && !!c.managers?.length && <Tabs.Tab value="managers">{t('impact.managers')}</Tabs.Tab>}
          </Tabs.List>
          <Tabs.Panel value="slo">
            <AvailabilityPanel advanced={!!r.previous} key={[identity?.id,team,r.from,r.to,currency].join('/')} services={services} from={r.from} to={r.to}/>
          </Tabs.Panel>
          <Tabs.Panel value="contracts">
            {team && <ContractPanel key={[identity?.id,team,currency].join('/')} actor={identity?.id} team={team} admin={!!r.admin} currency={currency} services={services.filter(s=>s.team_id===team && s.objectives?.target_ppm).flatMap(s=>s.id?[s.id]:[])}/>}
          </Tabs.Panel>
          <Tabs.Panel value="work">
            {team && !customer ? <WorkPanel key={[identity?.id,team,currency,group,params.get('episode_id')].join('/')}
              team={team} currency={currency} from={since} to={until} group={group} episode={params.get('episode_id')}
              actor={identity?.id} edit={!!(r.admin || identity?.role === 'manager' || identity?.finance)} /> : t('work.filter')}
          </Tabs.Panel>
          <Tabs.Panel value="report">
            <Stack>
              {(['ack','response','recovery'] as const).map(key=>{
                const v=r.objective_summary?.[key];
                if (!v) return null;
                return <Paper p="xs" withBorder key={key}>
                  <Text fw={600}>{t(`sla.${key}`)} · {t('sla.met')} {v.on_time}/{v.matured}</Text>
                  <Text size="sm">{t('sla.pending')} {v.pending} · {t('sla.overdue')} {v.overdue} · n={v.completed}
                    {!!v.completed && <> · p50 {(v.p50_seconds/60).toFixed(1)} · p95 {(v.p95_seconds/60).toFixed(1)}</>}
                  </Text>
                </Paper>;
              })}
              <SimpleGrid cols={{ base: 1, sm: 2, lg: 4 }}>
                <StatTile label={t('impact.total')} value={money(r.total)} color="orange" />
                <StatTile label={t('impact.count')} value={r.rows.length} />
                {now && (
                  <StatTile
                    label={t('impact.current', { currency })}
                    value={money(r.rows.reduce((sum, row) => sum + row.current_rate, 0))}
                    color="red"
                  />
                )}
                {r.peak !== undefined && <StatTile label={t('impact.peak')} value={money(r.peak)} />}
              </SimpleGrid>
              {r.previous && <Comparison report={r} previous={r.previous} money={money} />}
              {r.by_service && r.trend && r.rows.length > 0 && (
                <SimpleGrid cols={{ base: 1, md: 2 }}>
                  <Amounts
                    title={t('impact.ranking')}
                    money={money}
                    items={Object.entries(r.by_service)
                      .sort((a, b) => b[1] - a[1])
                      .map(([id, cost]) => ({
                        label: c.services.find((s) => s.id === id)?.name ?? id,
                        cost,
                      }))}
                  />
                  <Amounts
                    title={t('impact.daily')}
                    money={money}
                    items={r.trend.map((d) => ({ label: d.date, cost: d.cost }))}
                  />
                </SimpleGrid>
              )}
              <ImpactSummary
                r={r}
                money={money}
                scope={[names.get(team ?? '') || t('impact.all'), customer, group]
                  .filter(Boolean)
                  .join(' · ')}
              />
              <Group justify="space-between">
                <Title order={3}>{t('impact.count')}</Title>
                <Button
                  variant="light"
                  disabled={!r.rows.length}
                  onClick={() =>
                    download(r, [
                      ...headers,
                      t('ops.begin'),
                      t('ops.end'),
                      'ID',
                      ...extraHeaders,
                      t('ops.priority'),
                      t('ops.customer'),
                      t('ops.model'),
                      t('ops.actual'),
                      t('ops.sla'),
                      t('ops.recovery'),
                      t('ops.cause'),
                      t('ops.comment'),
                    ])
                  }
                >
                  {t('impact.export')}
                </Button>
              </Group>
              {!r.rows.length ? (
                <Text c="dimmed">{t('impact.empty')}</Text>
              ) : (
                <Table.ScrollContainer minWidth={r.previous ? 1100 : 760}>
                  <Table striped>
                    <Table.Thead>
                      <Table.Tr>
                        {[
                          ...headers,
                          ...(r.previous ? [t('impact.ack'), t('impact.thresholdStatus')] : []),
                          t('impact.signals'),
                        ].map((h) => (
                          <Table.Th key={h}>{h}</Table.Th>
                        ))}
                      </Table.Tr>
                    </Table.Thead>
                    <Table.Tbody>
                      {r.rows.map((row) => (
                        <Table.Tr key={row.id}>
                          <Table.Td>
                            {row.name}
                            {row.objectives && <ObjectiveRows row={row} edit={!!(r.admin || identity?.role==='manager' || identity?.finance)}/>}
                            {row.potential_paths?.map((path,i)=><Text size="xs" c="dimmed" key={i}>
                              {t('impact.potential')} · {path.join(' → ')}
                            </Text>)}
                            <Text size="xs">
                              {[
                                row.priority,
                                row.customer,
                                row.model && t(('ops.' + row.model) as 'ops.revenue'),
                              ]
                                .filter(Boolean)
                                .join(' · ')}
                            </Text>
                            {row.stale && <Text c="red">{t('ops.stale')}</Text>}
                            {row.minutes_to_threshold && now && (
                              <Text size="xs">
                                {t('ops.forecast')} · {row.minutes_to_threshold}
                              </Text>
                            )}
                            {r.previous && c.services.find((s) => s.id === row.service_id)?.has_metric && (
                              <Metric row={row} at={r.to} />
                            )}
                            {row.analysis?.revenue_group && (
                              <Text size="xs" c="dimmed">
                                {t('impact.revenue')} · {row.analysis.revenue_group}
                              </Text>
                            )}
                          </Table.Td>
                          <Table.Td>{new Date(row.started_at).toLocaleString(locale, { timeZone })}</Table.Td>
                          <Table.Td>
                            {row.ended_at
                              ? new Date(row.ended_at).toLocaleString(locale, { timeZone })
                              : t('impact.open') + (now ? ' · ' + row.percent + '%' : '')}
                          </Table.Td>
                          <Table.Td>{(row.seconds / 60).toFixed(2)}</Table.Td>
                          <Table.Td fw={600}>
                            {money(row.cost)}
                            {row.review && (
                              <Text size="xs">
                                {t('ops.amount')} · {money(row.review.actual)} · {row.review.by} ·{' '}
                                {new Date(row.review.at).toLocaleString(locale, { timeZone })}
                              </Text>
                            )}
                            {row.ended_at &&
                              Date.parse(row.ended_at) <= Date.parse(r.to) &&
                              (r.admin || identity?.role === 'manager' || identity?.finance) && (
                                <><ReviewButton row={row} report={r} />{row.order_unit && <OrderPanel key={row.id+row.review?.at} row={row} money={money}/>}</>
                              )}
                            {!!row.analysis?.excluded_cost && (
                              <Text size="xs" c="dimmed">
                                {t('impact.excluded')} · {money(row.analysis.excluded_cost)}
                              </Text>
                            )}
                          </Table.Td>
                          {r.previous && (
                            <>
                              <Table.Td>
                                {row.analysis?.first_ack_at ? (
                                  <>
                                    <Text size="xs">
                                      {new Date(row.analysis.first_ack_at).toLocaleString(locale, {
                                        timeZone,
                                      })}
                                    </Text>
                                    <Text size="xs">
                                      {t('impact.before')} · {money(row.analysis.before_ack)}
                                    </Text>
                                    <Text size="xs">
                                      {t('impact.after')} · {money(row.analysis.after_ack)}
                                    </Text>
                                  </>
                                ) : (
                                  t('impact.without')
                                )}
                              </Table.Td>
                              <Table.Td>
                                {row.analysis && (
                                  <>
                                    <Text size="sm" fw={600}>
                                      {money(row.analysis.cumulative_cost)}
                                    </Text>
                                    {!!row.analysis.reached_threshold && (
                                      <Text size="xs" c="orange">
                                        {t('impact.reached')} · {money(row.analysis.reached_threshold)}
                                      </Text>
                                    )}
                                    {!!row.analysis.next_threshold && (
                                      <Text size="xs">
                                        {t('impact.next')} · {money(row.analysis.next_threshold)}
                                      </Text>
                                    )}
                                  </>
                                )}
                              </Table.Td>
                            </>
                          )}
                          <Table.Td>
                            <Group gap="xs">
                              {row.groups.map((id, i) => (
                                <Anchor key={id} component={Link} to={'/alert-groups/' + id}>
                                  #{i + 1}
                                </Anchor>
                              ))}
                            </Group>
                          </Table.Td>
                        </Table.Tr>
                      ))}
                    </Table.Tbody>
                  </Table>
                </Table.ScrollContainer>
              )}
            </Stack>
          </Tabs.Panel>
          {r.admin && (
            <Tabs.Panel value="services">
              <Stack>
                {!c.sources.length ? (
                  <Alert>{t('impact.noTeam')}</Alert>
                ) : (
                  <Button
                    w="fit-content"
                    onClick={() => edit({ ...freshService(team ?? c.sources[0].team_id), currency })}
                  >
                    {t('impact.new')}
                  </Button>
                )}
                {services.map((s) => (
                  <Paper withBorder p="md" key={s.id}>
                    <Group justify="space-between">
                      <div>
                        <Text fw={600}>
                          {s.name} {!s.enabled && ' · ' + t('impact.disabled')}
                        </Text>
                        <Text c="dimmed" size="sm">
                          {names.get(s.team_id)} · {s.timezone} · {clock(s.start)} – {clock(s.end)}
                        </Text>
                        {r.previous && !!s.depends_on?.length && (
                          <Text size="sm">
                            {t('impact.depends')} ·{' '}
                            {s.depends_on
                              .map((id) => c.services.find((item) => item.id === id)?.name ?? id)
                              .join(', ')}
                          </Text>
                        )}
                        {r.previous && s.revenue_group && (
                          <Text size="sm">
                            {t('impact.revenue')} · {s.revenue_group}
                          </Text>
                        )}
                      </div>
                      <div>
                        <Text size="sm">
                          {t('impact.rate', { currency })} · {money(s.rate)}
                        </Text>
                        <Text size="sm">
                          {t('impact.off', { currency })} · {money(s.off_rate)}
                        </Text>
                      </div>
                      <Button variant="default" onClick={() => edit(s)}>
                        {t('common.edit')}
                      </Button>
                    </Group>
                  </Paper>
                ))}
              </Stack>
            </Tabs.Panel>
          )}
          {r.admin && !!c.managers?.length && (
            <Tabs.Panel value="managers">
              <Managers catalog={c} save={save.mutate} pending={save.isPending} />
              {save.error && <Alert color="red">{save.error.message}</Alert>}
            </Tabs.Panel>
          )}
          <Modal opened={!!editing} onClose={() => setEditing(null)} title={t('impact.settings')} size="lg">
            {editing && (
              <ServiceEditor
                advanced={!!r.previous}
                initial={editing}
                catalog={c}
                save={save.mutate}
                pending={save.isPending}
              />
            )}
            {save.error && <Alert color="red">{save.error.message}</Alert>}
          </Modal>
        </Tabs>
      )}
    </>
  );
}

export function parseThresholds(input: string): number[] | null {
  if (!input.trim()) return [];
  const values = input.split(';').map((v) => v.trim().replace(',', '.'));
  if (values.some((v) => !/^\d+(?:\.\d{1,2})?$/.test(v))) return null;
  const minor = values.map((v) => {
    const [whole, fraction = ''] = v.split('.');
    return Number(whole + fraction.padEnd(2, '0'));
  });
  if (minor.some((v) => !Number.isSafeInteger(v) || v <= 0) || new Set(minor).size !== minor.length)
    return null;
  return minor.sort((a, b) => a - b);
}

function Comparison({
  report,
  previous,
  money,
}: {
  report: Report;
  previous: NonNullable<Report['previous']>;
  money: (v: number) => string;
}) {
  const { t, locale } = useI18n();
  const delta = report.total - previous.total;
  const pct = previous.total
    ? new Intl.NumberFormat(locale, {
        style: 'percent',
        maximumFractionDigits: 1,
        signDisplay: 'exceptZero',
      }).format(delta / previous.total)
    : null;
  const sum = (field: 'before_ack' | 'after_ack' | 'without_ack') =>
    report.rows.reduce((total, row) => total + (row.analysis?.[field] ?? 0), 0);
  const reached = report.rows.filter((row) => row.analysis?.reached_threshold && !row.ended_at);
  return (
    <>
      {!!report.excluded_cost && (
        <Paper p="md" withBorder>
          <Group justify="space-between">
            <Text size="sm">
              {t('impact.gross')} · {money(report.total + report.excluded_cost)}
            </Text>
            <Text size="sm">
              {t('impact.excluded')} · {money(report.excluded_cost)}
            </Text>
            <Text size="sm" fw={600}>
              {t('impact.net')} · {money(report.total)}
            </Text>
          </Group>
        </Paper>
      )}
      {reached.length > 0 && (
        <Alert color="orange" title={t('impact.thresholdStatus')}>
          {reached.map((row) => (
            <Text key={row.id} size="sm">
              {row.name} · {money(row.analysis!.cumulative_cost)} · {t('impact.reached')}{' '}
              {money(row.analysis!.reached_threshold)}
            </Text>
          ))}
        </Alert>
      )}
      <Paper withBorder p="md">
        <Title order={4} mb="xs">
          {t('impact.comparison')}
        </Title>
        <Text size="sm" c="dimmed" mb="sm">
          {new Date(previous.from).toLocaleString(locale)} – {new Date(previous.to).toLocaleString(locale)}
        </Text>
        <Group gap="xl">
          <Text>
            {t('impact.previous')} · <b>{money(previous.total)}</b>
          </Text>
          <Text>
            {t('impact.count')} · {previous.count} → {report.rows.length}
          </Text>
          <Text c={delta > 0 ? 'red' : delta < 0 ? 'teal' : undefined}>
            {t('impact.change')} · {delta > 0 ? '+' : ''}
            {money(delta)} {pct && '(' + pct + ')'}
          </Text>
        </Group>
        <Title order={4} mt="md" mb="xs">
          {t('impact.breakdown')}
        </Title>
        <SimpleGrid cols={{ base: 1, sm: 3 }}>
          <Text>
            {t('impact.before')} · <b>{money(sum('before_ack'))}</b>
          </Text>
          <Text>
            {t('impact.after')} · <b>{money(sum('after_ack'))}</b>
          </Text>
          <Text>
            {t('impact.without')} · <b>{money(sum('without_ack'))}</b>
          </Text>
        </SimpleGrid>
      </Paper>
    </>
  );
}
function Amounts({
  items,
  money,
  title,
}: {
  items: { label: string; cost: number }[];
  money: (v: number) => string;
  title: string;
}) {
  const max = items.reduce((v, r) => Math.max(v, r.cost), 1);
  return (
    <Paper p="md" withBorder>
      <Title order={4} mb="sm">
        {title}
      </Title>
      <Stack gap="xs" mah={270} style={{ overflowY: 'auto' }}>
        {items.map(({ label, cost }, i) => (
          <div key={i}>
            <Group justify="space-between">
              <Text size="sm">{label}</Text>
              <Text size="sm" fw={600}>
                {money(cost)}
              </Text>
            </Group>
            <Progress size="sm" value={(cost / max) * 100} />
          </div>
        ))}
      </Stack>
    </Paper>
  );
}
function Managers({
  catalog,
  save,
  pending,
}: {
  catalog: Catalog;
  save: (g: Grant) => void;
  pending: boolean;
}) {
  const { t } = useI18n();
  return (
    <Stack>
      <Text size="sm">{t('impact.scope')}</Text>
      {catalog.managers?.map((m) => (
        <Group key={m.id + m.team_id}>
          <Text>
            {m.name} · {catalog.teams.find((v) => v.id === m.team_id)?.name}
          </Text>
          <Button
            color="red"
            variant="subtle"
            disabled={pending}
            onClick={() => save({ user_id: m.id, team_id: m.team_id, enabled: false })}
          >
            {t('impact.revoke')}
          </Button>
        </Group>
      ))}
    </Stack>
  );
}

function ServiceEditor({
  advanced,
  initial,
  catalog,
  save,
  pending,
}: {
  advanced: boolean;
  initial: Service;
  catalog: Catalog;
  save: (s: Service) => void;
  pending: boolean;
}) {
  const { t, locale } = useI18n();
  const [s, set] = useState(initial);
  const [limits, setLimits] = useState(() => (initial.thresholds ?? []).map((v) => v / 100).join('; '));
  const thresholds = parseThresholds(limits);
  const currency = s.currency ?? 'RUB';
  const peers = catalog.services.filter((item) => item.team_id === s.team_id && item.id !== s.id);
  const revenuePeers = peers.filter((item) => (item.currency ?? 'RUB') === currency);
  const groups = [
    ...new Set(revenuePeers.flatMap((item) => (item.revenue_group ? [item.revenue_group] : []))),
  ];
  const members = revenuePeers.filter(
    (item) => item.revenue_group && item.revenue_group === s.revenue_group?.trim(),
  );

  const [rules, setRules] = useState(() =>
    initial.rules.map((r) => ({
      ...r,
      labels: Object.entries(r.labels)
        .map(([k, v]) => k + '=' + v)
        .join('\n'),
    })),
  );
  const [invalid, setInvalid] = useState(false);
  const update = (i: number, patch: Partial<(typeof rules)[number]>) =>
    setRules(rules.map((r, j) => (i === j ? { ...r, ...patch } : r)));
  const sources = options(catalog.sources.filter((src) => src.team_id === s.team_id));
  function submit() {
    const parsed: Service['rules'] = [];
    for (const rule of rules) {
      const entries = rule.labels
        .trim()
        .split('\n')
        .map((line) => {
          const sep = line.indexOf('=');
          return sep < 1 ? ['', ''] : [line.slice(0, sep).trim(), line.slice(sep + 1).trim()];
        });
      const labels = Object.fromEntries(entries);
      if (entries.some(([k, v]) => !k || !v) || Object.keys(labels).length !== entries.length) {
        setInvalid(true);
        return;
      }
      parsed.push({ ...rule, labels });
    }
    setInvalid(false);
    if (advanced && !thresholds) return;
    save({ ...s, rules: parsed, ...(advanced ? { thresholds: thresholds ?? [] } : {}) });
  }
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        submit();
      }}
    >
      <Stack>
        <TextInput
          required
          label={t('impact.service')}
          value={s.name}
          onChange={(e) => set({ ...s, name: e.target.value })}
        />
        <Select
          required
          disabled={!!s.id}
          allowDeselect={false}
          label={t('impact.team')}
          value={s.team_id}
          data={options(catalog.teams)}
          onChange={(v) => {
            if (v) {
              set({ ...s, team_id: v, depends_on: [], revenue_group: '' });
              setRules(rules.map((r) => ({ ...r, integration_id: '' })));
            }
          }}
        />
        <ImpactSettings s={s} set={set} catalog={catalog} advanced={advanced} />
        {advanced && (
          <>
            <MultiSelect
              searchable
              clearable
              label={t('impact.depends')}
              description={t('impact.dependencyHint')}
              data={peers.map((item) => ({ label: item.name, value: item.id! }))}
              value={s.depends_on ?? []}
              onChange={(depends_on) => set({ ...s, depends_on })}
            />
            <Autocomplete
              clearable
              label={t('impact.revenue')}
              description={t('impact.revenueHint')}
              data={groups}
              value={s.revenue_group ?? ''}
              onChange={(revenue_group) => set({ ...s, revenue_group })}
            />
            {members.length > 0 && (
              <Text size="sm">
                {t('impact.members')} · {members.map((item) => item.name).join(', ')}
              </Text>
            )}
          </>
        )}
        <Checkbox
          label={t('impact.enabled')}
          checked={s.enabled}
          onChange={(e) => set({ ...s, enabled: e.target.checked })}
        />
        <Select
          label={t('impact.currency')}
          data={currencies}
          value={currency}
          searchable
          allowDeselect={false}
          onChange={(v) => {
            if (v && v !== currency) set({ ...s, currency: v as typeof currency, revenue_group: '' });
          }}
        />
        <SimpleGrid className="nxs-field-grid" type="container" cols={{ base: 1, '28rem': 2 }}>
          {(['rate', 'off_rate'] as const).map((field) => (
            <NumberInput
              key={field}
              required
              min={0}
              max={1000000}
              decimalScale={2}
              label={t(field === 'rate' ? 'impact.rate' : 'impact.off', { currency })}
              value={s[field] / 100}
              onChange={(v) => set({ ...s, [field]: Math.round(Number(v) * 100) })}
            />
          ))}
        </SimpleGrid>
        {advanced && (
          <TextInput
            label={t('impact.thresholds', { currency })}
            description={t('impact.limitsHint')}
            placeholder="5000; 20000; 50000"
            value={limits}
            onChange={(e) => setLimits(e.target.value)}
            error={thresholds ? undefined : t('impact.limitsError')}
          />
        )}
        <Title order={4}>{t('impact.calendar')}</Title>
        <TextInput
          required
          label={t('impact.zone')}
          value={s.timezone}
          onChange={(e) => set({ ...s, timezone: e.target.value })}
        />
        <MultiSelect
          required
          label={t('impact.days')}
          value={s.days.map(String)}
          data={Array.from({ length: 7 }, (_, i) => ({
            value: String(i + 1),
            label: new Date(2024, 0, i + 1).toLocaleDateString(locale, { weekday: 'short' }),
          }))}
          onChange={(days) => set({ ...s, days: days.map(Number) })}
        />
        <SimpleGrid className="nxs-field-grid" type="container" cols={{ base: 1, '24rem': 2 }}>
          {(['start', 'end'] as const).map((field) => (
            <TextInput
              key={field}
              required
              type="time"
              label={t(field === 'start' ? 'impact.begin' : 'impact.finish')}
              value={clock(s[field])}
              onChange={(e) => e.target.value && set({ ...s, [field]: minutes(e.target.value) })}
            />
          ))}
        </SimpleGrid>
        <Text size="sm" c="dimmed">
          {t('impact.hint')}
        </Text>
        <Checkbox label={t('sla.enabled')} checked={!!s.objectives} onChange={ev=>set({...s,objectives:ev.currentTarget.checked
          ? {timezone:s.timezone,days:[1,2,3,4,5,6,7],start:0,end:0,ack_minutes:15,response_minutes:30,recovery_minutes:120,pause_maintenance:false}
          : undefined})}/>
        {s.objectives && <Paper p="sm" withBorder>
          <SimpleGrid cols={{base:1,sm:2}}>
            <TextInput label={t('impact.zone')} value={s.objectives.timezone} required
              onChange={ev=>set({...s,objectives:{...s.objectives!,timezone:ev.currentTarget.value}})}/>
            <MultiSelect required label={t('impact.days')} value={s.objectives.days.map(String)}
              data={Array.from({length:7},(_,i)=>({value:String(i+1),label:new Date(2024,0,i+1).toLocaleDateString(locale,{weekday:'short'})}))}
              onChange={days=>set({...s,objectives:{...s.objectives!,days:days.map(Number)}})}/>
            {(['start','end'] as const).map(k=><TextInput key={k} required type="time"
              label={t(k==='start'?'impact.begin':'impact.finish')} value={clock(s.objectives![k])}
              onChange={ev=>ev.target.value&&set({...s,objectives:{...s.objectives!,[k]:minutes(ev.target.value)}})}/>)}
            {(['ack','response','recovery'] as const).map(k=><NumberInput key={k} label={t(`sla.${k}`)} min={0} allowDecimal={false}
              value={s.objectives![`${k}_minutes`]} onChange={v=>set({...s,objectives:{...s.objectives!,[`${k}_minutes`]:Number(v)}})}/>)}
            <TextInput label={t('sla.holidays')} placeholder="2026-01-01,2026-01-02" defaultValue={s.objectives.holidays?.join(',')}
              onChange={ev=>set({...s,objectives:{...s.objectives!,holidays:ev.currentTarget.value.split(',').map(d=>d.trim()).filter(Boolean)}})}/>
            <NumberInput label={t('sla.target')} min={0} max={99.9999} decimalScale={4}
              value={(s.objectives.target_ppm ?? 0)/10000} onChange={v=>set({...s,objectives:{...s.objectives!,target_ppm:Math.round(Number(v)*10000),...(Number(v)?{}:{burn_limit:undefined,burn_user_id:undefined})}})}/>
            <Checkbox label={t('sla.weighted')} checked={!!s.objectives.weighted}
              onChange={ev=>set({...s,objectives:{...s.objectives!,weighted:ev.currentTarget.checked}})}/>
            {advanced && !!s.objectives.target_ppm && <>
              <Select label={t('sla.burnUser')} searchable clearable value={s.objectives.burn_user_id??null}
                data={(catalog.users??[]).map(u=>({value:u.id,label:u.name}))}
                onChange={v=>set({...s,objectives:{...s.objectives!,burn_user_id:v??undefined,burn_limit:v?10:undefined}})}/>
              {!!s.objectives.burn_user_id && <NumberInput label={t('sla.burnLimit')} min={1} allowDecimal={false}
                value={s.objectives.burn_limit} onChange={v=>set({...s,objectives:{...s.objectives!,burn_limit:Number(v)}})}/>}
            </>}
            <Checkbox label={t('sla.pause')} checked={s.objectives.pause_maintenance}
              onChange={ev=>set({...s,objectives:{...s.objectives!,pause_maintenance:ev.currentTarget.checked}})}/>
          </SimpleGrid>
        </Paper>}
        <Title order={4}>{t('impact.signals')}</Title>
        {!sources.length && <Alert>{t('impact.noTeam')}</Alert>}
        {rules.map((r, i) => (
          <Paper key={i} p="sm" withBorder>
            <SimpleGrid className="nxs-field-grid" type="container" cols={{ base: 1, '28rem': 2 }}>
              <Select
                required
                searchable
                label={t('impact.integration')}
                data={sources}
                value={r.integration_id || null}
                onChange={(v) => update(i, { integration_id: v ?? '' })}
              />
              <NumberInput
                required
                allowDecimal={false}
                min={1}
                max={100}
                label={t('impact.pct')}
                value={r.percent}
                onChange={(v) => update(i, { percent: Number(v) })}
              />
            </SimpleGrid>
            <Textarea
              required
              label={t('impact.labels')}
              value={r.labels}
              onChange={(e) => update(i, { labels: e.target.value })}
            />
            {rules.length > 1 && (
              <Button color="red" variant="subtle" onClick={() => setRules(rules.filter((_, j) => i !== j))}>
                {t('common.remove')}
              </Button>
            )}
          </Paper>
        ))}
        {invalid && <Alert color="red">{t('impact.invalid')}</Alert>}
        <Group justify="space-between">
          <Button
            variant="light"
            disabled={rules.length >= 100}
            onClick={() => setRules([...rules, { integration_id: '', labels: 'alertname=', percent: 100 }])}
          >
            {t('impact.add')}
          </Button>
          <Button
            type="submit"
            disabled={
              !s.days.length || rules.some((r) => !sources.some((src) => src.value === r.integration_id))
            }
            loading={pending}
          >
            {t('common.save')}
          </Button>
        </Group>
      </Stack>
    </form>
  );
}

function ObjectiveRows({row,edit}:{row:Report['rows'][number];edit:boolean}) {
  const {t,locale,timeZone}=useI18n();
  const client=useQueryClient();
  const [stamp,setStamp]=useState('');
  const record=useMutation({
    mutationFn:()=>api.post(endpoint+'/response',{outage_id:row.id,responded_at:toIso(stamp,timeZone)}),
    onSuccess:()=>client.invalidateQueries({queryKey:['business-impact']}),
  });
  return <Stack gap={3}>
    {(['ack','response','recovery'] as const).map(k=>{
      const c=row.objectives?.[k];
      if (!c) return null;
      return <Text key={k} size="xs" c={c.status==='late'||c.status==='overdue'?'red':undefined}>
        {t(`sla.${k}`)} · {(c.elapsed_seconds/60).toFixed(1)} · {t(`sla.${c.status}`)} · {t('sla.deadline')} {new Date(c.deadline).toLocaleString(locale,{timeZone})}
      </Text>;
    })}
    {edit && row.objectives?.response && !row.objectives.response.stopped_at && <Group>
      <TextInput type="datetime-local" size="xs" label={t('sla.first')+' ('+timeZone+')'} value={stamp} onChange={ev=>setStamp(ev.currentTarget.value)}/>
      <Button size="xs" disabled={!stamp} loading={record.isPending} onClick={()=>record.mutate()}>{t('work.save')}</Button>
      {record.isError&&<Alert color="red">{t('impact.error')}</Alert>}
    </Group>}
  </Stack>;
}

function AvailabilityPanel({services,from,to,advanced}:{services:Service[];from:string;to:string;advanced:boolean}) {
  const {t,locale}=useI18n();
  const [service,setService]=useState<string|null>(null);
  const [complete,setComplete]=useState(false);
  const [requests,setRequests]=useState(false);
  const calc=useMutation({mutationFn:(body:object)=>api.post<components['schemas']['AvailabilityResult']>(endpoint+'/slo',body)});
  const a=calc.data?.availability;
  const format=(v:number)=>v.toLocaleString(locale,{maximumFractionDigits:5});
  return <form onChange={()=>calc.reset()} onSubmit={ev=>{
    ev.preventDefault();
    const data=new FormData(ev.currentTarget);
    calc.mutate({service_id:service,from,to,complete,
      ...(requests?{good:Number(data.get('good')),eligible:Number(data.get('eligible'))}:{})});
  }}>
    <Stack>
      <Text>{from} – {to}</Text>
      <Select label={t('impact.service')} required value={service}
        data={services.filter(v=>v.objectives?.target_ppm&&v.id).map(v=>({value:v.id!,label:v.name}))}
        onChange={v=>{calc.reset();setComplete(false);setService(v);}}/>
      <Checkbox label={t('sla.requests')} checked={requests} onChange={ev=>{setRequests(ev.currentTarget.checked);setComplete(false);}}/>
      {requests && <Group><TextInput type="number" min={0} required name="good" label={t('sla.good')}/>
        <TextInput type="number" min={0} required name="eligible" label={t('sla.eligible')}/></Group>}
      <Checkbox label={t('sla.complete')} checked={complete} onChange={ev=>setComplete(ev.currentTarget.checked)}/>
      <Button type="submit" disabled={!service} loading={calc.isPending}>{t('sla.calculate')}</Button>
      {calc.isError && <Alert color="red">{t('impact.error')}</Alert>}
      {a && (a.status==='unknown'?<Alert>{t('sla.unknown')}</Alert>:<Paper withBorder p="sm">
        <Text fw={600}>SLI {format(a.sli*100)}% · SLO {format(calc.data!.target_ppm/10000)}% · {format(a.burn)}×</Text>
        <Text>{t('sla.remaining')} {format(a.remaining)} / {format(a.budget)} {a.unit==='seconds'?t('work.seconds'):t('sla.requests')}</Text>
        {advanced && a.bad>0 && a.remaining>0 && <Text>{t('sla.forecast')} · {format(a.remaining*a.eligible/a.bad)} {a.unit==='seconds'?t('work.seconds'):t('sla.requests')}</Text>}
        <Text size="xs">{calc.data!.version}</Text>
      </Paper>)}
    </Stack>
  </form>;
}

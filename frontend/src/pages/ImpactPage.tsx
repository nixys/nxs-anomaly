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
const dateKey = (offset: number) => {
  const d = new Date();
  d.setDate(d.getDate() + offset);
  return new Date(d.getTime() - d.getTimezoneOffset() * 60000).toISOString().slice(0, 10);
};
const boundary = (date: string, next = false) => {
  const d = new Date(date + 'T00:00:00');
  if (next) d.setDate(d.getDate() + 1);
  return d.toISOString();
};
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
  const cell = (value: string) => {
    const safe = /^\s*[=+@-]/.test(value) ? "'" + value : value;
    return '"' + safe.replace(/"/g, '""') + '"';
  };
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
  ]);
  return '\uFEFF' + [headers, ...records].map((row) => row.map(cell).join(';')).join('\r\n');
}
function download(report: Report, headers: string[]) {
  const url = URL.createObjectURL(new Blob([impactCSV(report, headers)], { type: 'text/csv;charset=utf-8' }));
  const a = document.createElement('a');
  a.href = url;
  a.download = 'business-impact-' + report.from.slice(0, 10) + '.csv';
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

export default function ImpactPage() {
  const { identity } = useAuth();
  const [params, setParams] = useSearchParams();
  const group = params.get('group_id');
  const { t, locale } = useI18n();
  const [team, setTeam] = useState<string | null>(null);
  const [from, setFrom] = useState(() => dateKey(-29));
  const [to, setTo] = useState(() => dateKey(0));
  const [editing, setEditing] = useState<Service | null>(null);
  const client = useQueryClient();
  const allowed = !!identity?.business_impact;
  const valid =
    !!from && !!to && from <= to && from <= dateKey(0) && Date.parse(to) - Date.parse(from) < 366 * 86400000;
  const query = useQuery({
    queryKey: ['business-impact', identity?.id, team, from, to, group],
    queryFn: ({ signal }) =>
      api.get<Report>(
        endpoint,
        { team_id: team, group_id: group, from: boundary(from), to: boundary(to, true) },
        signal,
      ),
    enabled: allowed && valid,
    retry: false,
    gcTime: 0,
    refetchInterval: 60000,
  });
  const save = useMutation({
    mutationFn: (body: Service | Grant) => api.post(endpoint + ('user_id' in body ? '/managers' : ''), body),
    onSuccess: async () => {
      setEditing(null);
      await client.invalidateQueries({ queryKey: ['business-impact'] });
    },
  });
  if (!allowed) return <Alert>{t('impact.permission')}</Alert>;
  const r = query.data;
  const c = r?.catalog;
  const money = (value: number) =>
    new Intl.NumberFormat(locale, { style: 'currency', currency: 'RUB' }).format(value / 100);
  const names = new Map(c?.teams.map((item) => [item.id, item.name]));
  const services = c?.services.filter((s) => !team || s.team_id === team) ?? [];
  const now = to >= dateKey(0);
  const headers = [
    t('impact.service'),
    t('impact.start'),
    t('impact.end'),
    t('impact.duration'),
    t('impact.total') + ' (RUB)',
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
          label={t('impact.team')}
          placeholder={t('impact.all')}
          data={options(c?.teams ?? [])}
          value={team}
          clearable
          onChange={setTeam}
        />
        <TextInput
          type="date"
          label={t('impact.from')}
          value={from}
          max={dateKey(0)}
          onChange={(e) => setFrom(e.target.value)}
        />
        <TextInput
          type="date"
          label={t('impact.to')}
          value={to}
          max={dateKey(0)}
          onChange={(e) => setTo(e.target.value)}
        />
      </Group>
      <Text size="xs" c={valid ? 'dimmed' : 'red'} mb="md">
        {t('impact.range')}
      </Text>
      {!valid ? null : query.isError ? (
        <Alert color="red">{t('impact.error')}</Alert>
      ) : !r || !c ? (
        <Loader />
      ) : (
        <Tabs defaultValue="report">
          <Tabs.List mb="md">
            <Tabs.Tab value="report">{t('impact.total')}</Tabs.Tab>
            <Tabs.Tab value="services">{t('impact.services')}</Tabs.Tab>
            {r.admin && <Tabs.Tab value="managers">{t('impact.managers')}</Tabs.Tab>}
          </Tabs.List>
          <Tabs.Panel value="report">
            <Stack>
              <SimpleGrid cols={{ base: 1, sm: 2, lg: 4 }}>
                <StatTile label={t('impact.total')} value={money(r.total)} color="orange" />
                <StatTile label={t('impact.count')} value={r.rows.length} />
                {now && (
                  <StatTile
                    label={t('impact.current')}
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
                      .map(([id, cost]) => ({ label: services.find((s) => s.id === id)?.name ?? id, cost }))}
                  />
                  <Amounts
                    title={t('impact.daily')}
                    money={money}
                    items={r.trend.map((d) => ({ label: d.date, cost: d.cost }))}
                  />
                </SimpleGrid>
              )}
              <Group justify="space-between">
                <Title order={3}>{t('impact.count')}</Title>
                <Button
                  variant="light"
                  disabled={!r.rows.length}
                  onClick={() =>
                    download(r, [...headers, t('impact.from'), t('impact.to'), 'ID', ...extraHeaders])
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
                            {row.analysis?.revenue_group && (
                              <Text size="xs" c="dimmed">
                                {t('impact.revenue')} · {row.analysis.revenue_group}
                              </Text>
                            )}
                          </Table.Td>
                          <Table.Td>{new Date(row.started_at).toLocaleString(locale)}</Table.Td>
                          <Table.Td>
                            {row.ended_at
                              ? new Date(row.ended_at).toLocaleString(locale)
                              : t('impact.open') + (now ? ' · ' + row.percent + '%' : '')}
                          </Table.Td>
                          <Table.Td>{(row.seconds / 60).toFixed(2)}</Table.Td>
                          <Table.Td fw={600}>
                            {money(row.cost)}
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
                                      {new Date(row.analysis.first_ack_at).toLocaleString(locale)}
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
          <Tabs.Panel value="services">
            <Stack>
              {!c.sources.length ? (
                <Alert>{t('impact.noTeam')}</Alert>
              ) : (
                <Button w="fit-content" onClick={() => edit(freshService(team ?? c.sources[0].team_id))}>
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
                            .map((id) => services.find((item) => item.id === id)?.name ?? id)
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
                        {t('impact.rate')} · {money(s.rate)}
                      </Text>
                      <Text size="sm">
                        {t('impact.off')} · {money(s.off_rate)}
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
          {r.admin && (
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
  const [user, setUser] = useState<string | null>(null);
  const [team, setTeam] = useState<string | null>(null);
  return (
    <Stack>
      <Text size="sm">{t('impact.scope')}</Text>
      <Group align="end">
        <Select
          searchable
          label={t('impact.user')}
          data={options(catalog.users ?? [])}
          value={user}
          onChange={setUser}
        />
        <Select
          searchable
          label={t('impact.team')}
          data={options(catalog.teams)}
          value={team}
          onChange={setTeam}
        />
        <Button
          disabled={!team || !user || pending}
          onClick={() => user && team && save({ user_id: user, team_id: team, enabled: true })}
        >
          {t('impact.grant')}
        </Button>
      </Group>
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
  const peers = catalog.services.filter((item) => item.team_id === s.team_id && item.id !== s.id);
  const groups = [...new Set(peers.flatMap((item) => (item.revenue_group ? [item.revenue_group] : [])))];
  const members = peers.filter(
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
        <SimpleGrid cols={{ base: 1, sm: 2 }}>
          {(['rate', 'off_rate'] as const).map((field) => (
            <NumberInput
              key={field}
              required
              min={0}
              max={1000000}
              decimalScale={2}
              label={t(field === 'rate' ? 'impact.rate' : 'impact.off')}
              value={s[field] / 100}
              onChange={(v) => set({ ...s, [field]: Math.round(Number(v) * 100) })}
            />
          ))}
        </SimpleGrid>
        {advanced && (
          <TextInput
            label={t('impact.thresholds')}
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
        <SimpleGrid cols={2}>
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
        <Title order={4}>{t('impact.signals')}</Title>
        {!sources.length && <Alert>{t('impact.noTeam')}</Alert>}
        {rules.map((r, i) => (
          <Paper key={i} p="sm" withBorder>
            <SimpleGrid cols={{ base: 1, sm: 2 }}>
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

import { useState } from 'react';
import { useSearchParams } from 'react-router';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Anchor,
  Button,
  Card,
  Group,
  MultiSelect,
  Select,
  Stack,
  Text,
  TextInput,
  Title,
} from '@mantine/core';
import { api } from '../api/client';
import { useCapabilities, useList } from '../api/hooks';
import { useI18n } from '../i18n/I18nProvider';
import { useAuth } from '../auth/AuthProvider';
import { csvRow, downloadCSV } from '../ui/csv';

type Step = {
  rule?: string;
  position?: number;
  outcome?: string;
  when?: string;
  kind: string;
  text: string;
  id?: string;
  completed_by?: string;
  owner?: string;
};
type Line = {
  user_id: string;
  periods: { start: string; end: string }[];
  seconds: number;
  active_seconds: number;
  amount_minor: number;
  overload: boolean;
};
type Entry = {
  id: string;
  at: string;
  data: {
    title?: string;
    client?: string;
    readers?: string[];
    contains?: string;
    name?: string;
    min_episodes?: number;
    service?: string;
    steps?: Step[];
    trigger?: string;
    lines?: Line[];
    month?: string;
    currency?: string;
    timezone?: string;
    version?: string;
    url?: string;
    seconds_before?: number;
    source?: string;
  };
};
type Incident = {
  id: string;
  title: string;
  revision: number;
  runbook_steps?: Step[];
  events: { detail?: string }[];
};
type Swap = {
  id: string;
  recipient: string;
  requester: string;
  status: string;
  start_at: string;
  until: string;
};
const endpoint = '/api/v1/operations';
const incidents = '/api/v1/incidents';

export default function OperationsPage() {
  const [params] = useSearchParams();
  const { locale } = useI18n();
  const tr = (ru: string, en: string) => (locale === 'ru-RU' ? ru : en);
  const teams = useList('teams', { limit: 1000 });
  const [team, setTeam] = useState(params.get('team_id') ?? '');
  const [tab, setTab] = useState(params.has('dashboard') ? 'incident' : 'swap');
  const ee = useCapabilities().data?.edition === 'enterprise';
  return (
    <Stack>
      <Title order={2}>{tr('Операции', 'Operations')}</Title>
      <Group align="end">
        <Select
          label={tr('Команда', 'Team')}
          searchable
          value={team}
          onChange={(v) => setTeam(v ?? '')}
          data={teams.data?.items.map((x) => ({ value: x.id, label: x.name })) ?? []}
        />
        <Select
          label={tr('Раздел', 'Section')}
          value={tab}
          onChange={(v) => setTab(v ?? 'swap')}
          data={[
            { value: 'swap', label: tr('Подмены', 'Shift cover') },
            { value: 'incident', label: tr('Инциденты и деплои', 'Incidents and deploys') },
            { value: 'page', label: tr('Страницы состояния', 'Status pages') },
            ...(ee
              ? [
                  { value: 'runbook', label: 'Runbooks' },
                  { value: 'payroll', label: tr('Табель дежурств', 'Timesheet') },
                ]
              : []),
          ]}
        />
      </Group>
      {teams.error && <Text c="red">{teams.error.message}</Text>}
      {team && <Workspace key={team + tab} {...{ team, tab, ee, tr }} />}
    </Stack>
  );
}

function Workspace({
  team,
  tab,
  ee,
  tr,
}: {
  team: string;
  tab: string;
  ee: boolean;
  tr: (ru: string, en: string) => string;
}) {
  const [params] = useSearchParams();
  const me = useAuth().identity?.id;
  const client = useQueryClient();
  const schedules = useList('schedules', { limit: 1000 });
  const users = useList('users', { limit: 1000 });
  const roster = schedules.data?.items.filter((s) => s.team_id === team) ?? [];
  const choices = roster.map((s) => ({ value: s.id, label: s.name }));
  const people = users.data?.items.map((u) => ({ value: u.id, label: u.name })) ?? [];
  const name = (id: string) => people.find((p) => p.value === id)?.label ?? id;
  const [fields, setFields] = useState<Record<string, string>>({
    title: params.get('title') ?? '',
    service: params.get('service') ?? '',
    dashboard: params.get('dashboard') ?? '',
    environment: params.get('environment') ?? 'production',
    state: 'degraded',
    trigger: 'declare',
    timezone: Intl.DateTimeFormat().resolvedOptions().timeZone,
    month: new Date().toISOString().slice(0, 7),
    limit_hours: '168',
    currency: 'RUB',
  });
  const set = (key: string, value: string | null) => setFields((old) => ({ ...old, [key]: value ?? '' }));
  const field = (k: string, label: string, type = 'text') => (
    <TextInput
      type={type}
      label={label}
      value={fields[k] ?? ''}
      onChange={(e) => set(k, e.currentTarget.value)}
    />
  );
  const base = { team_id: team, kind: tab };
  const [ids, setIDs] = useState<string[]>([]);
  const [steps, setSteps] = useState<Step[]>([{ kind: 'task', text: '' }]);
  const parseReaders = (value: string) => value.split(/[,;\s]+/).filter(Boolean);
  const rule = {
    steps,
    name: fields.name,
    contains: fields.contains,
    min_episodes: Number(fields.min_episodes || 0),
    service: fields.service,
    trigger: fields.trigger,
  };
  const move = (from: number, to: number) => {
    const next = [...steps];
    next.splice(to, 0, ...next.splice(from, 1));
    setSteps(next);
  };
  const [preview, setPreview] = useState<Entry['data']>({});
  const [changes, setChanges] = useState<Entry[] | null>(null);
  const list = useQuery({
    queryKey: ['ops', team, tab],
    enabled: ['page', 'runbook', 'payroll'].includes(tab),
    queryFn: () => api.post<Entry[]>(endpoint, { ...base, action: 'list' }),
  });
  const cases = useQuery({
    queryKey: ['ops-cases', team],
    enabled: tab === 'incident',
    queryFn: () => api.get<{ items: Incident[] }>(incidents, { team_id: team }),
  });
  const send = useMutation({
    mutationFn: async (v: Record<string, unknown>) => {
      const incident = (v.kind ?? tab) === 'incident';
      const data = await api.post<Entry['data'] & { items?: Entry[] }>(incident ? incidents : endpoint, {
        ...base,
        ...v,
      });
      if (v.action === 'preview') setPreview(data);
      if (v.kind === 'correlate') setChanges(data.items ?? []);
    },
    onSuccess: () => client.invalidateQueries(),
  });
  const call = (v: Record<string, unknown>) => send.mutate(v);
  const submit = (label: string, v: Record<string, unknown>) => (
    <Button loading={send.isPending} onClick={() => call(v)}>
      {label}
    </Button>
  );
  const selected = roster.find((s) => s.id === fields.schedule_id) as { swap_requests?: Swap[] } | undefined;
  const lines = ({ lines: items = [], currency = 'RUB', timezone, month = '' }: Entry['data']) => {
    const money = new Intl.NumberFormat(undefined, { style: 'currency', currency });
    const scale = 10 ** (money.resolvedOptions().maximumFractionDigits ?? 2);
    return (
      <Stack gap="xs">
        {items.map((l) => (
          <details key={l.user_id}>
            <summary>
              <Text span c={l.overload ? 'red' : undefined}>
                {name(l.user_id)} · {(l.seconds / 3600).toFixed(2)} {tr('ч', 'h')} · {tr('активно', 'active')}{' '}
                {(l.active_seconds / 3600).toFixed(2)} · {money.format(l.amount_minor / scale)}{' '}
                {l.overload && tr('Перегрузка', 'Overload')}
              </Text>
            </summary>
            {l.periods.map((p) => (
              <Text key={p.start} size="sm">
                {new Date(p.start).toLocaleString(undefined, { timeZone: timezone })} —{' '}
                {new Date(p.end).toLocaleString(undefined, { timeZone: timezone })} · {timezone}
              </Text>
            ))}
          </details>
        ))}
        {items.length > 0 && (
          <Button
            variant="light"
            onClick={() =>
              downloadCSV('duty.csv', [
                [
                  csvRow([
                    'month',
                    'currency',
                    'user_id',
                    'seconds',
                    'active_seconds',
                    'amount_minor',
                    'overload',
                  ]),
                  ...items.map((l) =>
                    csvRow([
                      month,
                      currency,
                      l.user_id,
                      String(l.seconds),
                      String(l.active_seconds),
                      String(l.amount_minor),
                      String(l.overload),
                    ]),
                  ),
                ].join('\r\n'),
              ])
            }
          >
            CSV
          </Button>
        )}
      </Stack>
    );
  };
  const incident = cases.data?.items.find((i) => i.id === fields.id);
  const options = (xs: string[]) => xs.map((value) => ({ value, label: value }));
  const date = (v: string) => (Date.parse(v) ? new Date(v).toISOString() : '');
  return (
    <Stack>
      {(send.error || list.error || cases.error) && (
        <Text c="red" role="alert">
          {(send.error || list.error || cases.error)?.message}
        </Text>
      )}
      {send.isSuccess && (
        <Text c="teal" role="status">
          {tr('Выполнено', 'Done')}
        </Text>
      )}
      {tab === 'swap' && (
        <>
          <Select
            label={tr('Расписание', 'Schedule')}
            data={choices}
            onChange={(v) => set('schedule_id', v)}
          />
          <Group align="end">
            <Select
              searchable
              label={tr('Кому предложить', 'Ask colleague')}
              data={people.filter((p) => p.value !== me)}
              onChange={(v) => set('recipient', v)}
            />
            {field('start_at', tr('С (местное время)', 'From (local time)'), 'datetime-local')}
            {field('until', tr('До', 'Until'), 'datetime-local')}
            {submit(tr('Предложить подмену', 'Request cover'), {
              action: 'request',
              schedule_id: fields.schedule_id,
              recipient: fields.recipient,
              start_at: date(fields.start_at),
              until: date(fields.until),
            })}
          </Group>
          {roster.flatMap((s) =>
            ((s as typeof selected)?.swap_requests ?? [])
              .filter((r) => r.requester === me || r.recipient === me)
              .map((r) => (
                <Card withBorder key={r.id}>
                  <Text>
                    {s.name} · {name(r.requester)} → {name(r.recipient)} · {r.status}
                  </Text>
                  <Text>
                    {new Date(r.start_at).toLocaleString()} — {new Date(r.until).toLocaleString()}
                  </Text>
                  {r.status === 'pending' && (
                    <Group>
                      {(r.recipient === me ? ['accept', 'decline'] : ['cancel']).map((action) => (
                        <Button key={action} onClick={() => call({ action, id: r.id, schedule_id: s.id })}>
                          {tr(
                            action === 'accept' ? 'Принять' : action === 'decline' ? 'Отклонить' : 'Отменить',
                            action,
                          )}
                        </Button>
                      ))}
                    </Group>
                  )}
                </Card>
              )),
          )}
        </>
      )}
      {tab === 'incident' && (
        <>
          <Card withBorder>
            <Stack>
              <Title order={4}>{tr('Создать из Grafana', 'Create from Grafana')}</Title>
              {field('dashboard', 'Grafana URL')}
              {field('service', tr('Сервис', 'Service'))}
              {field('title', tr('Название', 'Title'))}
              {submit(tr('Создать черновик', 'Create draft'), {
                action: 'create',
                title: fields.title,
                service: fields.service,
                dashboard: fields.dashboard,
              })}
            </Stack>
          </Card>
          <Select
            searchable
            label={tr('Инцидент', 'Incident')}
            data={cases.data?.items.map((i) => ({ value: i.id, label: i.title })) ?? []}
            onChange={(v) => {
              set('id', v);
              setChanges(null);
            }}
          />
          {incident && (
            <>
              {incident.events[0]?.detail?.startsWith('https://') && (
                <Anchor href={incident.events[0].detail} target="_blank" rel="noreferrer">
                  Grafana
                </Anchor>
              )}
              {field('environment', tr('Окружение', 'Environment'))}
              {submit(tr('Деплои за 2 часа до создания', 'Deploys in preceding 2 hours'), {
                kind: 'correlate',
                id: incident.id,
                environment: fields.environment,
                action: 'list',
              })}
              {changes?.length === 0 && <Text>{tr('Совпадений нет', 'No matches')}</Text>}
              {changes?.map((c) => (
                <Text key={c.id}>
                  {c.data.source} · {c.data.service} · {c.data.version} · −{c.data.seconds_before}s{' '}
                  {c.data.url && (
                    <Anchor href={c.data.url} rel="noreferrer" target="_blank">
                      ↗
                    </Anchor>
                  )}
                </Text>
              ))}
              {incident.runbook_steps?.map((s) => (
                <Card key={s.id} withBorder>
                  <Text>
                    {s.rule} {s.position} · {s.kind} · {s.text} · {name(s.owner ?? '')}
                  </Text>
                  {s.outcome === 'skipped' ? (
                    <Text>{tr('Пропущено по условию', 'Skipped by condition')}</Text>
                  ) : s.outcome === 'failed' ? (
                    <Group align="end">
                      <Select
                        label={tr(
                          'Назначение не удалось. Выберите участника',
                          'Assignment failed. Select member',
                        )}
                        data={people}
                        value={fields['retry' + s.id] ?? null}
                        onChange={(v) => set('retry' + s.id, v)}
                      />
                      {submit(tr('Повторить шаг', 'Retry step'), {
                        id: incident.id,
                        revision: incident.revision,
                        action: 'step_retry',
                        step_id: s.id,
                        coordinator: fields['retry' + s.id],
                      })}
                    </Group>
                  ) : s.completed_by ? (
                    <Text>✓ {name(s.completed_by)}</Text>
                  ) : (
                    submit(tr('Выполнено', 'Complete'), {
                      id: incident.id,
                      action: 'step_done',
                      revision: incident.revision,
                      step_id: s.id,
                    })
                  )}
                </Card>
              ))}
            </>
          )}
        </>
      )}
      {tab === 'page' && (
        <>
          <Group align="end">
            {field('title', tr('Заголовок страницы', 'Page title'))}
            {ee && field('client', tr('Клиент (пусто для публичной)', 'Client (empty for public)'))}
            {ee && field('readers', tr('Разрешённые email через запятую', 'Allowed emails, comma separated'))}
            {submit(tr('Создать страницу', 'Create page'), {
              action: 'create',
              title: fields.title,
              client: fields.client,
              ...(ee && (fields.client?.trim() || fields.readers?.trim())
                ? { readers: parseReaders(fields.readers ?? '') }
                : {}),
            })}
          </Group>
          <Text size="sm">
            {tr(
              'Подписки по email и RSS доступны на странице.',
              'Email and RSS subscriptions are available on the page.',
            )}
            {ee &&
              tr(
                ' Если указать клиента или список адресов, для чтения потребуется код из письма. Пустой список у клиента закрывает доступ всем.',
                'A client or address list requires email sign-in. An empty client list blocks everyone.',
              )}
          </Text>
          {list.data?.map((p) => (
            <Group key={p.id}>
              <Anchor href={'/api/status/' + p.id} target="_blank" rel="noreferrer">
                {p.data.title} {p.data.client}
              </Anchor>
              <Text>
                {p.data.readers ? tr('Вход по коду', 'Email sign-in') : tr('По ссылке', 'Link access')}
              </Text>
              {ee && (
                <details>
                  <summary>{tr('Управление доступом', 'Manage access')}</summary>
                  <TextInput
                    label={tr(
                      'Новый список email. Удаление адреса отменит подписку',
                      'New email list. Removing an address cancels its subscription',
                    )}
                    value={fields[p.id] ?? p.data.readers?.join(', ') ?? ''}
                    onChange={(e) => set(p.id, e.currentTarget.value)}
                  />
                  {submit(tr('Ограничить доступ списком', 'Restrict access to list'), {
                    action: 'access',
                    id: p.id,
                    readers: parseReaders(fields[p.id] ?? p.data.readers?.join(',') ?? ''),
                  })}
                </details>
              )}
              <Button
                variant="subtle"
                onClick={() => {
                  if (window.confirm(tr('Отозвать ссылку и RSS?', 'Revoke link and RSS?')))
                    call({ id: p.id, action: 'disable' });
                }}
              >
                {tr('Отозвать', 'Revoke')}
              </Button>
            </Group>
          ))}
          <Select
            label={tr('Страница', 'Page')}
            data={
              list.data?.map((p) => ({ value: p.id, label: p.data.title + ' ' + (p.data.client ?? '') })) ??
              []
            }
            onChange={(v) => set('page', v)}
          />
          {field('component', tr('Компонент', 'Component'))}
          <Select
            label={tr('Состояние', 'State')}
            data={options(['operational', 'degraded', 'outage', 'maintenance'])}
            value={fields.state}
            onChange={(v) => set('state', v)}
          />
          {field('message', tr('Публичный текст', 'Public text'))}
          <Button
            onClick={() => {
              if (window.confirm(fields.message ?? ''))
                call({
                  kind: 'post',
                  action: 'create',
                  page: fields.page,
                  component: fields.component,
                  state: fields.state,
                  message: fields.message,
                });
            }}
          >
            {tr('Опубликовать', 'Publish')}
          </Button>
        </>
      )}
      {tab === 'runbook' && (
        <>
          <Group align="end">
            <Select
              label={tr('При событии', 'Trigger')}
              value={fields.trigger}
              onChange={(v) => set('trigger', v)}
              data={options(['create', 'declare', 'mitigate', 'restore', 'close'])}
            />
            {field('name', tr('Название сценария', 'Runbook name'))}
            {field('contains', tr('Заголовок содержит', 'Title contains'))}
            {field('min_episodes', tr('Минимум эпизодов', 'Minimum episodes'), 'number')}
            {field('service', tr('Сервис (пусто для всех)', 'Service (blank for all)'))}
          </Group>
          <Text size="sm">
            {tr('Шаги идут по порядку. В тексте можно использовать', 'Steps run in order. Text supports')}{' '}
            {'{{title}}, {{service}}, {{incident}}'}
          </Text>
          {steps.map((s, i) => (
            <Group key={i} align="end">
              <Select
                label={'#' + (i + 1)}
                data={options(['task', 'assign', 'note', 'status_draft'])}
                value={s.kind}
                onChange={(v) =>
                  setSteps(steps.map((x, j) => (i === j ? { ...x, kind: v ?? 'task', text: '' } : x)))
                }
              />
              <Select
                label={tr('Условие', 'Condition')}
                data={options(['always', 'assigned', 'unassigned', 'linked', 'unlinked'])}
                value={s.when || 'always'}
                onChange={(v) => setSteps(steps.map((x, j) => (i === j ? { ...x, when: v ?? 'always' } : x)))}
              />
              {s.kind === 'assign' ? (
                <Select
                  label={tr('Координатор', 'Coordinator')}
                  data={people}
                  value={s.text}
                  onChange={(v) => setSteps(steps.map((x, j) => (i === j ? { ...x, text: v ?? '' } : x)))}
                />
              ) : (
                <TextInput
                  flex={1}
                  label={tr('Текст', 'Text')}
                  value={s.text}
                  onChange={(e) =>
                    setSteps(steps.map((x, j) => (i === j ? { ...x, text: e.currentTarget.value } : x)))
                  }
                />
              )}
              <Button variant="light" disabled={!i} onClick={() => move(i, i - 1)}>
                ↑
              </Button>
              <Button variant="light" disabled={i === steps.length - 1} onClick={() => move(i, i + 1)}>
                ↓
              </Button>
              <Button
                disabled={steps.length === 1}
                variant="subtle"
                onClick={() => setSteps(steps.filter((_, j) => i !== j))}
              >
                −
              </Button>
            </Group>
          ))}
          <Group>
            <Button
              disabled={steps.length >= 20}
              variant="light"
              onClick={() => setSteps([...steps, { kind: 'task', text: '' }])}
            >
              {tr('Добавить шаг', 'Add step')}
            </Button>
            {submit(tr('Включить сценарий', 'Enable runbook'), {
              action: 'create',
              ...rule,
            })}
          </Group>
          <Card withBorder>
            <Group align="end">
              {field('sample_title', tr('Пример заголовка', 'Sample title'))}
              {field('sample_service', tr('Пример сервиса', 'Sample service'))}
              {field('sample_episodes', tr('Число эпизодов', 'Episode count'), 'number')}
              <Select
                clearable
                label={tr('Текущий координатор', 'Current coordinator')}
                data={people}
                value={fields.sample_coordinator || null}
                onChange={(v) => set('sample_coordinator', v)}
              />
              {submit(tr('Проверить без сохранения', 'Preview runbook'), {
                ...rule,
                action: 'preview',
                sample_title: fields.sample_title,
                sample_service: fields.sample_service,
                sample_episodes: Number(fields.sample_episodes || 0),
                sample_coordinator: fields.sample_coordinator,
              })}
            </Group>
            {preview.steps && <Text fw={600}>{tr('Последняя проверка', 'Last preview')}</Text>}
            {preview.steps?.length === 0 && <Text>{tr('Условия не совпали', 'No match')}</Text>}
            {preview.steps?.map((s) => (
              <Text key={s.id}>
                {s.position}. {s.kind} · {s.text} ·{' '}
                {s.outcome || (s.completed_by ? '✓' : tr('К выполнению', 'Pending'))}
              </Text>
            ))}
          </Card>
          {list.data?.map((r) => (
            <Card withBorder key={r.id}>
              <Text>
                {r.data.name} · {r.data.trigger} · {r.data.service || '*'} · {r.data.contains} · ≥{' '}
                {r.data.min_episodes || 0}
              </Text>
              {r.data.steps?.map((s, i) => (
                <Text key={i}>
                  {i + 1}. {s.when || 'always'} · {s.kind} · {s.text}
                </Text>
              ))}
              <Button
                variant="light"
                onClick={() => {
                  setSteps(r.data.steps ?? []);
                  setFields({
                    ...fields,
                    name: r.data.name ?? '',
                    contains: r.data.contains ?? '',
                    trigger: r.data.trigger ?? 'declare',
                    min_episodes: String(r.data.min_episodes ?? 0),
                    service: r.data.service ?? '',
                  });
                  setPreview({});
                }}
              >
                {tr('Копировать в конструктор', 'Copy to builder')}
              </Button>
              {submit(tr('Отключить', 'Disable'), { action: 'disable', id: r.id })}
            </Card>
          ))}
        </>
      )}
      {tab === 'payroll' && (
        <>
          <MultiSelect label={tr('Расписания', 'Schedules')} value={ids} onChange={setIDs} data={choices} />
          <Group>
            {field('month', tr('Месяц', 'Month'), 'month')}
            {field('timezone', 'IANA')}
            {field('hourly_minor', tr('Копеек в час', 'Minor units per hour'), 'number')}
            {field(
              'active_minor',
              tr('Активная работа в минимальных единицах за час', 'Active rate (minor units)'),
              'number',
            )}
            {field('currency', tr('Валюта', 'Currency'))}
            {field('limit_hours', tr('Лимит часов', 'Hour threshold'), 'number')}
          </Group>
          <Group>
            {['preview', 'approve'].map((action) => (
              <Button
                key={action}
                onClick={() =>
                  call({
                    action,
                    month: fields.month,
                    timezone: fields.timezone,
                    hourly_minor: Number(fields.hourly_minor),
                    currency: fields.currency,
                    active_minor: fields.active_minor ? Number(fields.active_minor) : undefined,
                    limit_hours: Number(fields.limit_hours),
                    schedules: ids,
                  })
                }
              >
                {tr(action === 'preview' ? 'Рассчитать' : 'Утвердить месяц', action)}
              </Button>
            ))}
          </Group>
          {lines(preview)}
          {list.data?.map((r) => (
            <Card key={r.id} withBorder>
              <Text>
                {r.data.month} · {r.at}
              </Text>
              {lines(r.data)}
            </Card>
          ))}
        </>
      )}
    </Stack>
  );
}

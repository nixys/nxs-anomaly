import { IncidentPanel } from './IncidentPanel';
import { useState } from 'react';
import { Link, useSearchParams } from 'react-router';
import { useQuery, useMutation } from '@tanstack/react-query';
import {
  Alert,
  Anchor,
  Button,
  Checkbox,
  Group,
  Modal,
  Paper,
  Select,
  SimpleGrid,
  Stack,
  Table,
  Text,
  Textarea,
  TextInput,
} from '@mantine/core';
import { api } from '../api/client';
import type { components } from '../api/schema';
import { useOptionalAuth } from '../auth/AuthProvider';
import { ReferenceSelect } from '../components/ReferenceSelect';
import { useI18n } from '../i18n/I18nProvider';
import { csvRow, downloadCSV } from '../ui/csv';
import { toIso, toLocalInput } from './schedule-utils';

const loadColumns = ['integration', 'service', 'rule', 'events', 'identified', 'test_events', 'delivered', 'interruptions', 'night', 'reviewed', 'noise', 'unknown'] as const;
type Report = components['schemas']['ShiftReport'];
type Entry = components['schemas']['Handover'];

export function Handover() {
  const { t } = useI18n();
  const auth = useOptionalAuth();
  const [params, setParams] = useSearchParams();
  const [open, setOpen] = useState(params.has('handover'));
  if (auth?.identity?.kind !== 'user') return null;
  return (
    <>
      <Button onClick={() => setOpen(true)}>{t('ops.handover')}</Button>
      <Modal
        size="xl"
        opened={open}
        onClose={() => {
          setOpen(false);
          if (params.has('handover')) setParams({});
        }}
        title={t('ops.handover')}
      >
        {open && <Board />}
      </Modal>
    </>
  );
}

function Board() {
  const { t, timeZone, locale } = useI18n();
  const { identity } = useOptionalAuth() ?? {};
  const [params] = useSearchParams();
  const [team, setTeam] = useState<string | null>(params.get('team_id'));
  const [scope, setScope] = useState(team ? 'team' : 'all');
  const [start, setStart] = useState(
    () => params.get('from') || new Date(Math.floor(Date.now() / 60000) * 60000 - 43200000).toISOString(),
  );
  const [end, setEnd] = useState(
    () => params.get('to') || new Date(Math.ceil(Date.now() / 60000) * 60000).toISOString(),
  );
  const [note, setNote] = useState('');
  const [tasks, setTasks] = useState('');
  const selectScope = (value: string, id: string | null = null) => {
    setScope(value);
    setTeam(id);
    setNote('');
    setTasks('');
  };
  const from = toIso(start, timeZone),
    to = toIso(end, timeZone);
  const valid = Date.parse(from) < Date.parse(to);
  const query = useQuery({
    queryKey: ['handover', identity?.id, scope, team, from, to],
    queryFn: ({ signal }) =>
      api.get<Report>(
        '/api/v1/handovers',
        { ...(scope === 'team' ? { team_id: team } : { scope }), from, to },
        signal,
      ),
    enabled: (scope !== 'team' || !!team) && valid,
    retry: false,
    gcTime: 0,
  });
  const save = useMutation({
    mutationFn: (body: Partial<Entry> & { accept?: boolean }) => api.post('/api/v1/handovers', body),
    onSuccess: async (_, body) => {
      if (!body.id) {
        setNote('');
        setTasks('');
      }
      await query.refetch();
    },
  });
  const r = query.data;
  const date = (v: string) => new Date(v).toLocaleString(locale, { timeZone });
  const headers = [
    t('common.title'),
    ...(scope === 'all' ? [t('impact.team')] : []),
    t('common.severity'),
    t('ops.priority'),
    t('ops.in'),
    t('impact.start'),
    t('impact.ack'),
    t('ops.closed'),
  ];
  const line = (row: Report['rows'][number]) => [
    row.title,
    ...(scope === 'all' ? [row.team_name || row.team_id || t('ops.noTeam')] : []),
    row.severity,
    row.business?.priority || '—',
    row.carried ? t('ops.in') : t('ops.new'),
    date(row.started),
    row.ack ? date(row.ack) : '—',
    row.closed ? date(row.closed) : t('ops.out'),
  ];
  return (
    <Stack>
      <SimpleGrid className="nxs-field-grid" type="container" cols={{ base: 1, '32rem': 2 }}>
        <Select
          style={{ gridColumn: scope === 'team' ? undefined : '1 / -1' }}
          label={t('ops.scope')}
          data={[
            { value: 'all', label: t('ops.allTeams') },
            { value: 'unassigned', label: t('ops.noTeam') },
            { value: 'team', label: t('ops.oneTeam') },
          ]}
          value={scope}
          allowDeselect={false}
          onChange={(v) => v && selectScope(v)}
        />
        {scope === 'team' && (
          <ReferenceSelect
            resource="teams"
            label={t('impact.team')}
            value={team}
            onChange={(v) => selectScope('team', v)}
          />
        )}
        <TextInput
          label={t('alerts.begin')}
          type="datetime-local"
          value={toLocalInput(start, timeZone)}
          onChange={(e) => setStart(e.currentTarget.value)}
        />
        <TextInput
          label={t('alerts.end')}
          type="datetime-local"
          value={toLocalInput(end, timeZone)}
          onChange={(e) => setEnd(e.currentTarget.value)}
        />
      </SimpleGrid>
      <Text size="xs">
        {timeZone} · {t('ops.interval')}
      </Text>
      {scope === 'team' && team && <IncidentPanel key={team} team={team} />}
      {scope !== 'team' && (
        <Text size="sm" c="dimmed">{t('ops.readOnly')}</Text>
      )}
      {!valid && <Alert color="red">{t('alerts.invalidRange')}</Alert>}
      {query.isLoading && <Text>{t('common.loading')}</Text>}
      {(query.error || save.error) && (
        <Alert color="red">
          {t('common.loadFailed')}{' '}
          <Button
            variant="subtle"
            onClick={() => {
              save.reset();
              void query.refetch();
            }}
          >
            ↻
          </Button>
        </Alert>
      )}
      {r && (
        <>
          {team && r.integrations === 0 && <Alert color="yellow">{t('ops.noSources')}</Alert>}
          <Paper p="sm" withBorder>
            <Text fw={600}>
              {t('alerts.title')} {r.alerts} · {t('ops.in')} {r.carried} · {t('ops.new')}{' '}
              {r.rows.length - r.carried} · {t('ops.closed')} {r.closed} · {t('ops.out')}{' '}
              {r.rows.length - r.closed}
            </Text>
            <Text size="sm">
              {t('ops.critical')} {r.critical} · {t('ops.noack')} {r.no_ack} · MTTA{' '}
              {r.no_ack === r.rows.length ? '—' : r.ack_seconds + ' s'} · MTTR{' '}
              {r.closed ? r.resolve_seconds + ' s' : '—'}
            </Text>
          </Paper>
          {!!r.load?.length && (
            <Table.ScrollContainer minWidth={1120}>
              <Table>
                <Table.Thead><Table.Tr>
                  {loadColumns.map(k => <Table.Th key={k}>{t(`load.${k}`)}</Table.Th>)}
                </Table.Tr></Table.Thead>
                <Table.Tbody>
                  {r.load.map(row => (
                    <Table.Tr key={JSON.stringify([row.integration, row.service, row.rule])}>
                      {loadColumns.map(k => <Table.Td key={k}>{row[k] === '' ? '—' : row[k]}</Table.Td>)}
                    </Table.Tr>
                  ))}
                </Table.Tbody>
              </Table>
            </Table.ScrollContainer>
          )}
          {identity?.permissions.admin && r.overview && (
            <>
              <Text fw={600}>{t('ops.overview')}</Text>
              <Table.ScrollContainer minWidth={480}>
                <Table>
                  <Table.Thead>
                    <Table.Tr>
                      <Table.Th>{t('impact.team')}</Table.Th>
                      <Table.Th>{t('integrations.title')}</Table.Th>
                      <Table.Th>{t('alerts.title')}</Table.Th>
                      <Table.Th>{t('ops.out')}</Table.Th>
                    </Table.Tr>
                  </Table.Thead>
                  <Table.Tbody>
                    {r.overview.map((item) => (
                      <Table.Tr key={item.team_id}>
                        <Table.Td>
                          <Anchor
                            component="button"
                            onClick={() => item.team_id ? selectScope('team', item.team_id) : selectScope('unassigned')}
                          >
                            {item.name || item.team_id || t('ops.noTeam')}
                          </Anchor>
                        </Table.Td>
                        <Table.Td>{item.integrations}</Table.Td>
                        <Table.Td>{item.alerts}</Table.Td>
                        <Table.Td>{item.open}</Table.Td>
                      </Table.Tr>
                    ))}
                  </Table.Tbody>
                </Table>
              </Table.ScrollContainer>
            </>
          )}
          <Group>
            <Button
              variant="light"
              onClick={() =>
                downloadCSV('handover-' + toLocalInput(start, timeZone).slice(0, 10) + '.csv', [
                  '\uFEFF' + csvRow([...headers, 'ID', t('alerts.begin'), t('alerts.end'), 'TZ']),
                  ...r.rows.map((row) => '\r\n' + csvRow([...line(row), row.id, from, to, timeZone])),
                ])
              }
            >
              {t('impact.export')}
            </Button>
          </Group>
          <Table.ScrollContainer minWidth={720}>
            <Table>
              <Table.Thead>
                <Table.Tr>
                  {headers.map((v, i) => (
                    <Table.Th key={i}>{v}</Table.Th>
                  ))}
                </Table.Tr>
              </Table.Thead>
              <Table.Tbody>
                {r.rows.map((row, i) => (
                  <Table.Tr key={i}>
                    {line(row).map((v, j) => (
                      <Table.Td key={j}>
                        {j ? (
                          v
                        ) : (
                          <Anchor component={Link} to={'/alert-groups/' + row.id}>
                            {v || row.id}
                          </Anchor>
                        )}
                      </Table.Td>
                    ))}
                  </Table.Tr>
                ))}
              </Table.Tbody>
            </Table>
          </Table.ScrollContainer>
          {team && identity?.permissions.respond && (
            <>
              <Textarea
                label={t('ops.note')}
                value={note}
                maxLength={5000}
                onChange={(e) => setNote(e.currentTarget.value)}
              />
              <Textarea
                label={t('ops.tasks')}
                value={tasks}
                onChange={(e) => setTasks(e.currentTarget.value)}
              />
              <Button
                loading={save.isPending}
                onClick={() =>
                  save.mutate({
                    team_id: team,
                    from,
                    to,
                    note,
                    tasks: tasks
                      .split('\n')
                      .map((x) => x.trim())
                      .filter(Boolean)
                      .map((text) => ({ text, done: false })),
                  })
                }
              >
                {t('ops.record')}
              </Button>
            </>
          )}
          {team && <Text fw={600}>{t('ops.history')}</Text>}
          {team && r.history.map((h) => (
            <Paper
              withBorder
              p="sm"
              key={h.id}
              style={
                params.get('handover') === h.id ? { borderColor: 'var(--mantine-color-blue-6)' } : undefined
              }
            >
              <Stack gap="xs">
                <Text fw={500}>
                  {date(h.from)} – {date(h.to)} · {h.author}
                </Text>
                <Text size="sm">{h.summary}</Text>
                <Text style={{ whiteSpace: 'pre-wrap' }}>{h.note}</Text>
                {(h.tasks ?? []).map((task, i) => (
                  <Checkbox
                    key={i}
                    label={task.text}
                    checked={task.done}
                    disabled={
                      save.isPending ||
                      !identity?.permissions.respond ||
                      (!!h.accepted_by && h.accepted_by !== identity.id && !identity.permissions.admin)
                    }
                    onChange={() =>
                      save.mutate({
                        ...h,
                        tasks: h.tasks.map((x, j) => (j === i ? { ...x, done: !x.done } : x)),
                      })
                    }
                  />
                ))}
                <Group>
                  <Button
                    variant="subtle"
                    onClick={() => {
                      setStart(h.from);
                      setEnd(h.to);
                    }}
                  >
                    {t('alerts.shift')}
                  </Button>
                  {h.accepted_by ? (
                    <Text>
                      {t('ops.accepted')} {h.accepted_by} · {date(h.accepted_at!)}
                    </Text>
                  ) : (
                    r.advanced &&
                    identity?.permissions.respond &&
                    identity.id !== h.author &&
                    (!h.incoming?.length || h.incoming.includes(identity.id)) && (
                      <Button loading={save.isPending} onClick={() => save.mutate({ ...h, accept: true })}>
                        {t('ops.accept')}
                      </Button>
                    )
                  )}
                </Group>
              </Stack>
            </Paper>
          ))}
        </>
      )}
    </Stack>
  );
}

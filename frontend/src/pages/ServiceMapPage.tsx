import { useState } from 'react';
import { Link, useSearchParams } from 'react-router';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Alert, Anchor, Badge, Button, Divider, Grid, Group, Modal, Pagination, Paper, ScrollArea, Select,
  SegmentedControl, Stack, Text, TextInput, Title,
} from '@mantine/core';
import { IconRefresh } from '@tabler/icons-react';
import { api } from '../api/client';
import { useList, useReferences } from '../api/hooks';
import type { components } from '../api/schema';
import { useOptionalAuth } from '../auth/AuthProvider';
import { useTeamPermission } from '../auth/permissions';
import { EmptyState, PageHeader, QueryState, SeverityBadge, StatusBadge } from '../components/common';
import { ReferenceSelect } from '../components/ReferenceSelect';
import { useI18n } from '../i18n/I18nProvider';
import { useVisibleInterval } from '../ui/useVisibleInterval';
import { IncidentPanel } from './IncidentPanel';
import { ServiceMap } from './ServiceMap';

type Snapshot = components['schemas']['ServiceMapResult'];
type Relation = Snapshot['relations'][number];
type Decision = 'accept' | 'reject' | 'unlink';
const endpoint = '/api/v1/incidents';
const pageSize = 10;
const reasons = ['correlation_id', 'direct', 'indirect', 'shared', 'cluster', 'namespace', 'time', 'environment', 'project'] as const;

function knownReason(code: string): code is typeof reasons[number] {
  return reasons.some((reason) => code === reason);
}

export default function ServiceMapPage() {
  const { t } = useI18n();
  const identity = useOptionalAuth()?.identity;
  const [params, setParams] = useSearchParams();
  const requested = params.get('team_id');
  const teams = useList('teams', { limit: 8 }, { enabled: !requested });
  const team = requested || (teams.data?.total === 1 ? teams.data.items[0]?.id : null);
  const query = useQuery({
    queryKey: ['service-map', team, identity?.id],
    enabled: !!team,
    gcTime: 0,
    retry: false,
    refetchInterval: useVisibleInterval(30_000),
    queryFn: ({ signal }) => api.get<Snapshot>(endpoint, { team_id: team, map: true }, signal),
  });

  return (
    <>
      <PageHeader title={t('nav.serviceMap')} description={t('map.help')} actions={
        <Group align="end" gap="xs">
          <ReferenceSelect resource="teams" label={t('common.team')} value={team ?? null}
            allowDeselect={false} onChange={(team_id) => team_id && setParams({ team_id })} />
          <Button variant="default" leftSection={<IconRefresh size={16} />} loading={query.isFetching}
            disabled={!team} onClick={() => void query.refetch()}>{t('common.refresh')}</Button>
        </Group>
      } />
      {!team ? (
        <QueryState query={teams}>
          {({ items }) => <EmptyState label={t('map.pickTeam')} action={
            <Group justify="center">
              {items.map((item) => <Button variant="light" key={item.id}
                onClick={() => setParams({ team_id: item.id })}>{item.name}</Button>)}
            </Group>
          } />}
        </QueryState>
      ) : (
        <QueryState query={query} isEmpty={(data) => !data.nodes.length} emptyLabel={t('map.empty')}
          emptyAction={<Button component={Link} to="/integrations" variant="light">{t('nav.integrations')}</Button>}>
          {(data) => <MapBoard key={team} team={team} data={data} />}
        </QueryState>
      )}
    </>
  );
}

type Service = Snapshot['nodes'][number];
const dimensions = ['cluster', 'namespace', 'service', 'job'] as const;

function ActiveGroups({ active, integrations }: { active: NonNullable<Service['active']>; integrations: string[] }) {
  const { t } = useI18n();
  const [dimension, setDimension] = useState<typeof dimensions[number]>('cluster');
  const buckets = new Map<string, typeof active.groups>();
  for (const group of active.groups) {
    const key = group[dimension];
    if (!buckets.has(key)) buckets.set(key, []);
    buckets.get(key)!.push(group);
  }
  return (
    <Stack gap="xs">
      <Text size="sm" fw={600}>{t('map.active')} · {active.count}</Text>
      {active.count > 0 && (
        <Select size="xs" label={t('map.groupBy')} data={[...dimensions]} allowDeselect={false}
          value={dimension} onChange={(value) => setDimension(dimensions.find((key) => key === value) ?? 'cluster')} />
      )}
      {active.count > active.groups.length && <>
        <Text size="xs" c="dimmed">{t('map.limited', { count: active.groups.length })}</Text>
        {integrations.map((id) => (
          <Anchor key={id} component={Link} to={'/alert-groups?integration=' + encodeURIComponent(id)} size="xs">
            {t('nav.alertGroups')} · {id}
          </Anchor>
        ))}
      </>}
      {[...buckets].map(([value, groups]) => (
        <Stack key={value} gap={6}>
          <Text size="xs" fw={600} c="dimmed">{value || t('map.missingLabel')} · {groups.length}</Text>
          {groups.map((group) => (
            <Stack key={group.id} gap={2}>
              <Group gap={4}>
                <SeverityBadge severity={group.severity} />
                <StatusBadge status={group.status} />
              </Group>
              <Anchor component={Link} size="sm" to={'/alert-groups/' + encodeURIComponent(group.id)}>{group.title}</Anchor>
              <Text size="xs" c="dimmed">{dimensions.filter((key) => key !== dimension && group[key])
                .map((key) => key + '=' + group[key]).join(' · ')}</Text>
            </Stack>
          ))}
        </Stack>
      ))}
    </Stack>
  );
}

function MapBoard({ team, data }: { team: string; data: Snapshot }) {
  const { t, locale } = useI18n();
  const [params, setParams] = useSearchParams();
  const incident = data.incidents.find((item) => item.id === params.get('incident_id'));
  const selected = data.nodes.find((node) => node.id === (params.get('service') || incident?.services[0]));
  const [opened, setOpened] = useState<string | null>(null);
  const [filter, setFilter] = useState('all');
  const [page, setPage] = useState(1);
  const byID = new Map(data.incidents.map((item) => [item.id, item]));
  const canEdit = useTeamPermission('respond').forTeam(team);
  const integrations = useReferences('integrations', selected?.integrations ?? []);
  const client = useQueryClient();
  const mutation = useMutation({
    mutationFn: ({ pair, action, comment }: { pair: Relation; action: Decision; comment: string }) =>
      api.post(endpoint, { team_id: team, action: 'correlation_' + action, id: pair.from,
        related_id: pair.to, token: pair.token, comment }),
    onSettled: async () => {
      await Promise.all(['service-map', 'incidents'].map((key) => client.invalidateQueries({ queryKey: [key, team] })));
    },
  });
  const select = (id: string | null) => {
    setParams({ team_id: team, ...(id ? { service: id } : {}) }, { replace: true });
    setPage(1);
    setFilter('all');
    if (!mutation.isPending) mutation.reset();
  };
  const relevant = data.relations.filter(({ from, to }) => {
    if (incident) return incident.id === from || incident.id === to;
    return !selected || selected.incidents.includes(from) || selected.incidents.includes(to);
  });
  const clusters = data.clusters.filter((group) => incident ? group.includes(incident.id) :
    !selected || group.some((id) => selected.incidents.includes(id)));
  const rows = relevant.filter((r) => filter === 'all' || filter === r.status);
  const currentPage = Math.max(1, Math.min(page, Math.ceil(rows.length / pageSize)));
  const incidentLink = (id: string) => (
    <Anchor key={id} component="button" type="button" fz="sm" ta="left"
      style={{ overflowWrap: 'anywhere' }} onClick={() => setOpened(id)}>
      {byID.get(id)?.title || id}
    </Anchor>
  );

  return (
    <Stack className="nxs-wrap-content">
      <Grid>
        <Grid.Col span={{ base: 12, lg: 8 }}>
          <ServiceMap nodes={data.nodes} edges={data.edges} selected={selected?.id ?? null}
            onSelect={select} locale={locale} />
        </Grid.Col>
        <Grid.Col span={{ base: 12, lg: 4 }}>
          <Paper withBorder p="md" h="100%">
            <ScrollArea.Autosize mah="60vh" offsetScrollbars>
              <Stack gap="sm">
                <Group justify="space-between">
                  <Title order={3} size="h4">{selected?.name || t('map.overview')}</Title>
                  {(selected || incident) && <Button size="compact-xs" variant="light" onClick={() => select(null)}>
                    {t('map.reset')}
                  </Button>}
                </Group>
                {selected ? (
                  <>
                    {(['from', 'to'] as const).map((end) => {
                      const edges = data.edges.filter((edge) => edge[end] === selected.id);
                      return (
                        <Stack key={end} gap={4}>
                          <Text size="sm" fw={600}>{t(end === 'from' ? 'map.depends' : 'map.consumers')} · {edges.length}</Text>
                          {edges.map((edge) => {
                            const id = end === 'from' ? edge.to : edge.from;
                            return (
                              <Group key={id + ':' + edge.source} justify="space-between" gap={4}>
                                <Anchor component="button" type="button" fz="sm" onClick={() => select(id)}>{id}</Anchor>
                                <Text size="xs" c="dimmed">{t(`map.${edge.source}`)}</Text>
                              </Group>
                            );
                          })}
                        </Stack>
                      );
                    })}
                    <Divider />
                    <Text size="sm" fw={600}>{t('map.incidents')} · {selected.incidents.length}</Text>
                    {selected.incidents.map(incidentLink)}
                    {selected.active && <ActiveGroups active={selected.active} integrations={selected.integrations} />}
                    {!!selected.integrations.length && <>
                      <Text size="sm" fw={600}>{t('nav.integrations')}</Text>
                      {selected.integrations.map((id) => (
                        <Anchor key={id} component={Link} to={'/integrations/' + encodeURIComponent(id)} size="sm">
                          {integrations.data?.find((item) => item.id === id)?.name || id}
                        </Anchor>
                      ))}
                    </>}
                  </>
                ) : (
                  <>
                    <Text size="sm" c="dimmed">{t('map.summary', { services: data.nodes.length, edges: data.edges.length,
                      incidents: data.incidents.length })}</Text>
                    <Text size="sm">{t('map.select')}</Text>
                  </>
                )}
                <Divider />
                <Text fw={600} size="sm">{t('map.groups')} · {clusters.length}</Text>
                {!clusters.length && <Text c="dimmed" size="sm">{t('map.noGroups')}</Text>}
                {clusters.map((group, index) => (
                  <Paper withBorder p="xs" key={group.join(',')}>
                    <Stack gap={4}>
                      <Text size="xs" fw={600} c="dimmed">{t('map.group', { number: index + 1 })}</Text>
                      {group.map(incidentLink)}
                    </Stack>
                  </Paper>
                ))}
              </Stack>
            </ScrollArea.Autosize>
          </Paper>
        </Grid.Col>
      </Grid>
      <Group justify="space-between">
        <Title order={2} size="h4">{t('map.relations')} · {rows.length}</Title>
        <SegmentedControl size="xs" maw="100%" value={filter} onChange={(value) => { setFilter(value); setPage(1); }}
          data={(['all', 'suggested', 'accepted', 'rejected'] as const).map((value) => ({
            value, label: value === 'all' ? t('common.all') : t(`map.${value}`),
          }))} />
      </Group>
      {incident && <Group gap="xs">{incidentLink(incident.id)}
        <Button size="compact-xs" variant="subtle" onClick={() => select(null)}>{t('map.reset')}</Button></Group>}
      {params.has('incident_id') && !incident && <Alert color="orange">{t('map.unavailable')}</Alert>}
      <Text size="sm" c="dimmed">{t('map.reviewHelp')}</Text>
      {mutation.error && <Alert color="red">{mutation.error.message}</Alert>}
      {!rows.length && <EmptyState label={t('map.noPairs')} />}
      {rows.slice((currentPage - 1) * pageSize, currentPage * pageSize).map((pair) => (
        <Paper withBorder p="md" key={pair.token + ':' + pair.status}>
          <Stack gap="xs">
            <Group justify="space-between">
              <Group gap="xs">
                <Badge variant="light" color={{ suggested: 'blue', accepted: 'teal', rejected: 'gray' }[pair.status]}>
                  {t(`map.${pair.status}`)}
                </Badge>
                <Text size="sm" fw={600}>{t('map.score', { score: pair.score })}</Text>
                <Text size="sm" c="dimmed">{t('map.interval', { seconds: pair.seconds })}</Text>
              </Group>
              {canEdit && <DecisionButtons status={pair.status} busy={mutation.isPending}
                decide={(action, comment) => mutation.mutate({ pair, action, comment })} />}
            </Group>
            {[pair.from, pair.to].map((id) => (
              <Group key={id} gap="xs">
                {incidentLink(id)}
                <Text size="xs" c="dimmed" ff="monospace">{id}</Text>
                <Text size="sm" c="dimmed">{byID.get(id)?.services.join(', ')}</Text>
                {pair.upstream === id && <Badge variant="outline" color="orange">{t('map.upstream')}</Badge>}
              </Group>
            ))}
            <Group gap={6}>
              {pair.basis.map((code) => <Badge key={code} tt="none" color="gray" variant="light">
                {knownReason(code) ? t(`map.${code}`) : code}
              </Badge>)}
            </Group>
          </Stack>
        </Paper>
      ))}
      {rows.length > pageSize && <Pagination value={currentPage} onChange={setPage} total={Math.ceil(rows.length / pageSize)} />}
      <Modal opened={!!opened} onClose={() => setOpened(null)} size="xl" title={byID.get(opened ?? '')?.title || opened}>
        {opened && <IncidentPanel key={opened} focus={opened} team={team} />}
      </Modal>
    </Stack>
  );
}

function DecisionButtons({ status, busy, decide }: {
  status: Relation['status']; busy: boolean; decide: (action: Decision, comment: string) => void;
}) {
  const { t } = useI18n();
  const [editing, setEditing] = useState(false);
  const [reason, setReason] = useState('');
  const label = t(status === 'suggested' ? 'map.reject' : status === 'accepted' ? 'map.unlink' : 'map.undo');
  return (
    <Group gap="xs" align="end">
      {editing ? <>
        <TextInput size="xs" label={t('pair.reason')} value={reason} maxLength={1000}
          onChange={(event) => setReason(event.currentTarget.value)} />
        <Button size="xs" color="red" disabled={busy || !reason.trim()}
          onClick={() => decide(status === 'suggested' ? 'reject' : 'unlink', reason.trim())}>{label}</Button>
        <Button size="xs" variant="default" onClick={() => setEditing(false)}>{t('common.cancel')}</Button>
      </> : <>
        {status === 'suggested' && <Button size="xs" disabled={busy} onClick={() => decide('accept', '')}>
          {t('map.accept')}
        </Button>}
        <Button size="xs" variant="default" disabled={busy} onClick={() => setEditing(true)}>{label}</Button>
      </>}
    </Group>
  );
}

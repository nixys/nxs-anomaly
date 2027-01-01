import { IncidentReview, type Review, overdue } from './IncidentReview';
import { useOptionalAuth } from '../auth/AuthProvider';
import { useState } from 'react';
import { Alert, Anchor, Button, Checkbox, Group, Paper, Select, Stack, Text, TextInput } from '@mantine/core';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { IconTopologyStar3 } from '@tabler/icons-react';
import { Link } from 'react-router';
import { api } from '../api/client';
import type { components } from '../api/schema';
import { useI18n } from '../i18n/I18nProvider';
import { useTeamPermission } from '../auth/permissions';
import { ReferenceSelect } from '../components/ReferenceSelect';

type Incident = components['schemas']['Incident'];
type Result = components['schemas']['IncidentResult'];
type Pair = components['schemas']['IncidentPair'];
type Episode = { group_id: string; episode_id: string };
const url = '/api/v1/incidents';

export function IncidentPanel({ team: source, episode, focus }: { team: string; episode?: Episode; focus?: string }) {
  const { t, locale } = useI18n();
  const [owner, setOwner] = useState<string | null>(null);
  const team = owner || source;
  const canEdit = useTeamPermission('respond').forTeam(team);
  const client = useQueryClient();
  const [offset, setOffset] = useState(0);
  const [selected, select] = useState<string | null>(focus ?? null);
  const [title, setTitle] = useState('');
  const [comment, setComment] = useState('');
  const [user, setUser] = useState<string | null>(null);
  const [moving, setMoving] = useState<string[]>([]);
  const [service, setService] = useState('');
  const viewer = useOptionalAuth()?.identity?.id;
  const list = useQuery({
    gcTime: 0,
    refetchOnWindowFocus: false,
    queryKey: ['incidents', team, offset, viewer, focus],
    queryFn: () => api.get<{ items: Incident[]; reviews?: Review[]; reminders?: string[] }>(url, { team_id: team, offset, reviews: true, ...(focus ? { id: focus } : {}) }),
  });
  const items = list.data?.items ?? [];
  const reviews = list.data?.reviews ?? [];
  const review = reviews.find((r) => r.incident_id === selected);
  const filtered = items.filter((row) => row.episodes.some((ep) => ep.service.toLowerCase().includes(service.toLowerCase())) || !service);
  const current = items.find((row) => row.id === selected);
  const [compare, setCompare] = useState(false);
  const [reason, setReason] = useState('');
  const pairs = useQuery({
    gcTime: 0,
    enabled: compare && !!current && current.status !== 'closed',
    queryKey: ['incident-pairs', team, viewer, selected, current?.revision],
    queryFn: () => api.get<{ items: Incident[]; pairs: Pair[]; pair_version: string }>(url, {
      team_id: team, id: selected, pairs: true,
    }),
  });
  const update = useMutation({
    mutationFn: (body: Record<string, unknown>) => api.post<Result>(url, { team_id: team, ...body }),
    onSuccess: async (data) => {
      if (!data.incident) return;
      select(data.incident.id);
      setReason('');
      setTitle('');
      setMoving([]);
      setComment('');
      setOffset(0);
      await client.invalidateQueries({ queryKey: ['incidents', team] });
      void client.invalidateQueries({ queryKey: ['service-map', team] });
    },
  });
  const send = (action: string, extra = {}) =>
    update.mutate({
      action,
      id: current?.id,
      revision: current?.revision,
      ...extra,
    });
  const reset = (id: string | null) => {
    update.reset();
    setMoving([]);
    setComment('');
    setTitle('');
    setUser(null);
    setCompare(false);
    setReason('');
    select(id);
  };
  const labels: Record<string, string> = {
    draft: t('inc.draft'),
    declared: t('inc.declared'),
    mitigated: t('inc.mitigated'),
    restored: t('inc.restored'),
    closed: t('inc.closed'),
    declare: t('inc.declare'),
    mitigate: t('inc.mitigate'),
    restore: t('inc.restore'),
    close: t('inc.close'),
    create: t('inc.create'),
    attach: t('inc.attach'),
    join: t('inc.join'),
    assign: t('group.assignCoord'),
    invite: t('jobs.invite'),
    comment: t('inc.comment'),
    split: t('inc.split'),
    split_from: t('inc.splitFrom'),
    correlation_accept: t('map.accepted'),
    correlation_reject: t('map.rejected'),
    correlation_unlink: t('map.unlink'),
    pair_accept: t('pair.accept'),
    pair_reject: t('pair.reject'),
    pair_undo: t('pair.undo'),
  };
  const decide = (action: string, pair: Pair, version: string) =>
    send(action, { group_id: pair.group_id, episode_id: pair.episode_id, pair_version: version,
      comment: action === 'pair_accept' ? '' : reason.trim() });
  const transitions: Record<string, string[]> = {
    draft: ['declare', 'close'],
    declared: ['mitigate', 'restore'],
    mitigated: ['restore'],
    restored: ['close'],
  };
  const preview = update.data?.revision === current?.revision ? update.data?.moving : undefined;
  return (
    <Paper withBorder p="md">
      <Stack gap="xs">
        {episode && (
          <ReferenceSelect
            resource="teams"
            label={t('inc.otherTeam')}
            value={owner}
            disabled={update.isPending}
            onChange={(v) => {
              reset(null);
              setOffset(0);
              setOwner(v);
            }}
          />
        )}
        {team !== source && <Alert color="orange">{t('inc.crossTeam')}</Alert>}
        {!focus && (
          <Group>
            <Button component={Link} variant="light" leftSection={<IconTopologyStar3 size={18} />}
              to={'/service-map?' + new URLSearchParams({ team_id: team, ...(current ? { incident_id: current.id } : {}) })}>
              {t('nav.serviceMap')}
            </Button>
          </Group>
        )}
        {!focus && !episode && <>
          <TextInput label={t('pm.service')} value={service} onChange={(e) => setService(e.currentTarget.value)} />
          <Text fw={600}>{t('pm.overdue')}</Text>
          {filtered.map((row) => {
            const r = reviews.find((v) => v.incident_id === row.id);
            return r?.tasks.filter(overdue).map((task) => (
              <Button key={task.id} variant="subtle" color="red" onClick={() => reset(row.id)}>
                {task.title} · {task.owner} · {task.due}
              </Button>
            ));
          })}
          {filtered.map((row) => {
            const r = reviews.find((v) => v.incident_id === row.id);
            if (r?.status === 'approved' || r?.status === 'skipped' || (!r && row.status !== 'closed' && row.status !== 'restored')) return null;
            return <Button key={row.id} variant="light" onClick={() => reset(row.id)}>
              {row.episodes.some((ep) => ep.priority === 'P1') && 'P1 · '}{t('pm.pending')} · {row.title}
            </Button>;
          })}
        </>}
        {!focus && <Select
          searchable
          clearable
          label={t('inc.list')}
          value={selected}
          onChange={reset}
          disabled={update.isPending}
          data={filtered.map((row) => ({
            value: row.id,
            label: [row.title, labels[row.status], row.id].join(' · '),
          }))}
        />}
        {focus && list.isPending && <Text>{t('common.loading')}</Text>}
        {focus && list.isSuccess && !current && <Text>{t('common.noData')}</Text>}
        {(offset > 0 || items.length === 50) && (
          <Group>
            {[-50, 50].map((delta) => (
              <Button
                key={delta}
                variant="subtle"
                disabled={update.isPending || (delta < 0 ? !offset : items.length < 50)}
                onClick={() => {
                  reset(null);
                  setOffset(offset + delta);
                }}
              >
                {delta < 0 ? '←' : '→'}
              </Button>
            ))}
          </Group>
        )}
        {(list.error || update.error) && (
          <Alert color="red">
            {(list.error || update.error)?.message}
            <Button
              variant="subtle"
              onClick={() => {
                reset(focus ?? null);
                void list.refetch();
              }}
            >
              ↻
            </Button>
          </Alert>
        )}
        {!selected && episode && team === source && canEdit && (
          <Group align="end">
            <TextInput
              label={t('inc.title')}
              value={title}
              onChange={(e) => setTitle(e.currentTarget.value)}
            />
            <Button
              disabled={!title.trim() || update.isPending}
              onClick={() => send('create', { title, ...episode })}
            >
              {t('inc.create')}
            </Button>
          </Group>
        )}
        {current && (
          <>
            <Text size="sm">
              {t('group.coord')} · {current.coordinator || '—'}
            </Text>
            {!!current.invited?.length && (
              <Text size="sm">
                {t('jobs.invite')} · {current.invited.join(', ')}
              </Text>
            )}
            <Text size="sm">
              {t('inc.participants')} · {current.participants.join(', ') || '—'}
            </Text>
            {current.episodes.map((ref) => (
              <Group key={ref.episode_id}>
                {canEdit && current.status !== 'closed' && current.episodes.length > 1 && (
                  <Checkbox
                    aria-label={ref.episode_id}
                    disabled={update.isPending}
                    checked={moving.includes(ref.episode_id)}
                    onChange={(e) => {
                      update.reset();
                      setMoving(
                        e.currentTarget.checked
                          ? [...moving, ref.episode_id]
                          : moving.filter((id) => id !== ref.episode_id)
                      );
                    }}
                  />
                )}
                <Anchor component={Link} to={`/alert-groups/${ref.group_id}`}>
                  {ref.service} · {ref.episode_id}
                </Anchor>
                {ref.suggest_category && (
                  <Text size="xs">
                    {t('jobs.suggestion')} · {ref.suggest_category}
                  </Text>
                )}
              </Group>
            ))}
            {current.status !== 'closed' && (
              <>
                <Button variant="light" onClick={() => setCompare(!compare)} aria-expanded={compare}>
                  {t('pair.compare')}
                </Button>
                {compare && (
                  <Stack gap="xs">
                    <Text size="sm">{t('pair.help')} · {current.episodes[0]?.episode_id}</Text>
                    {canEdit && <TextInput label={t('pair.reason')} value={reason}
                      onChange={(e) => setReason(e.currentTarget.value)} />}
                    {pairs.error && <Alert color="red">{pairs.error.message}</Alert>}
                    {pairs.data && pairs.data.items[0]?.revision !== current.revision && (
                      <Button onClick={() => void list.refetch()}>↻</Button>
                    )}
                    {pairs.data?.items[0]?.revision === current.revision && pairs.data && (
                      <>
                        {!pairs.data.pairs.length && <Text size="sm">{t('pair.empty')}</Text>}
                        {pairs.data.pairs.map((pair) => {
                          const match = pair.basis !== 'independent' && pair.basis !== 'conflict';
                          return (
                            <Paper withBorder p="xs" key={pair.episode_id}>
                              <Anchor component={Link} to={`/alert-groups/${pair.group_id}`}>
                                {pair.service} · {pair.severity} · {pair.episode_id}
                              </Anchor>
                              <Text size="sm">{t(`pair.${pair.basis}`)} · Δ {pair.seconds} s · {match ? '2 → 1' : '2 → 2'}</Text>
                              {canEdit && <Group>
                                {match && <Button size="xs" disabled={update.isPending}
                                  onClick={() => decide('pair_accept', pair, pairs.data.pair_version)}>{t('pair.accept')}</Button>}
                                <Button size="xs" variant="subtle" disabled={update.isPending || !reason.trim()}
                                  onClick={() => decide('pair_reject', pair, pairs.data.pair_version)}>{t('pair.reject')}</Button>
                              </Group>}
                            </Paper>
                          );
                        })}
                      </>
                    )}
                    {canEdit && current.events.map((ev, i) => ev.action === 'pair_accept' && ev.pair && ev.pair_version &&
                      ev.anchor_episode === current.episodes[0]?.episode_id &&
                      current.episodes.some((ep) => ep.episode_id === ev.pair?.episode_id) && (
                        <Button key={i} variant="outline" disabled={!reason.trim() || update.isPending}
                          onClick={() => decide('pair_undo', ev.pair!, ev.pair_version!)}>
                          {t('pair.undo')} · {ev.pair.episode_id}
                        </Button>
                      ))}
                  </Stack>
                )}
              </>
            )}
            <IncidentReview key={current.id + ':' + (review?.revision ?? 0)} incident={current}
              review={review} canEdit={canEdit} reminders={list.data?.reminders ?? []} />
            {review?.cause && reviews.filter((other) => other.incident_id !== current.id &&
              other.cause.trim().toLowerCase() === review.cause.trim().toLowerCase()).map((other) => (
                <Button key={other.incident_id} variant="subtle" onClick={() => reset(other.incident_id)}>
                  {t('pm.similar')} · {other.incident_id}
                </Button>
            ))}
            {current.events.map((ev, i) => (
              <Text key={i} size="xs">
                {new Date(ev.at).toLocaleString(locale)} · {ev.actor} · {labels[ev.action]} {ev.detail}{' '}
                {ev.related_id} {ev.pair && [ev.pair_version, ev.anchor_episode, ev.pair.episode_id, t(`pair.${ev.pair.basis}`)].join(' · ')}
              </Text>
            ))}
            {canEdit && current.status !== 'closed' && (
              <fieldset disabled={update.isPending} style={{ border: 0, padding: 0 }}>
                <Stack gap="xs">
                  <Group>
                    {episode && !current.episodes.some((ref) => ref.episode_id === episode.episode_id) && (
                      <Button onClick={() => send('attach', { ...episode, cross_team: team !== source })}>
                        {t('inc.attach')}
                      </Button>
                    )}
                    {transitions[current.status]?.map((action) => (
                      <Button key={action} variant="light" onClick={() => send(action)}>
                        {labels[action]}
                      </Button>
                    ))}
                  </Group>
                  <Group align="end">
                    <ReferenceSelect
                      resource="users"
                      label={t('inc.participants')}
                      value={user}
                      onChange={setUser}
                    />
                    <Button disabled={!user} onClick={() => send('join', { user_id: user })}>
                      {t('inc.join')}
                    </Button>
                    <Button disabled={!user} onClick={() => send('assign', { user_id: user })}>
                      {t('group.assignCoord')}
                    </Button>
                  </Group>
                  <Group align="end">
                    <TextInput
                      label={t('inc.comment')}
                      value={comment}
                      onChange={(e) => setComment(e.currentTarget.value)}
                    />
                    <Button disabled={!comment.trim()} onClick={() => send('comment', { comment })}>
                      {t('common.save')}
                    </Button>
                  </Group>
                  {moving.length > 0 && moving.length < current.episodes.length && (
                    <>
                      <Button variant="outline" onClick={() => send('preview_split', { episodes: moving })}>
                        {t('inc.preview')}
                      </Button>
                      {preview && (
                        <>
                          <Text>
                            {t('inc.effect')}{' '}
                            {preview.map((ref) => ref.service + ' · ' + ref.episode_id).join(', ')}
                          </Text>
                          <TextInput
                            label={t('inc.title')}
                            value={title}
                            onChange={(e) => setTitle(e.currentTarget.value)}
                          />
                          <Button
                            disabled={!title.trim()}
                            onClick={() => send('split', { title, episodes: moving })}
                          >
                            {t('inc.split')}
                          </Button>
                        </>
                      )}
                    </>
                  )}
                </Stack>
              </fieldset>
            )}
          </>
        )}
      </Stack>
    </Paper>
  );
}

import { useReferences, referenceIds } from '../api/hooks';
import { ReferenceMultiSelect, ReferenceSelect } from '../components/ReferenceSelect';
import { useEffect, useState } from 'react';
import {
  ActionIcon,
  Badge,
  Button,
  Card,
  Checkbox,
  Group,
  Modal,
  MultiSelect,
  NumberInput,
  Paper,
  Select,
  Stack,
  Switch,
  Text,
  TextInput,
  Textarea,
  Tooltip,
  SimpleGrid,
} from '@mantine/core';
import {
  IconAlertTriangle,
  IconArrowDown,
  IconArrowUp,
  IconDeviceFloppy,
  IconPlus,
  IconTrash,
  IconUserSearch,
} from '@tabler/icons-react';
import { useCreate, useDelete, useOnCall, useUpdate } from '../api/hooks';
import { RESTRICTION_DAYS, STEP_KINDS, type EscalationChain, type EscalationStep, type StepKind } from '../api/types';
import { ConfirmDeleteButton, PageHeader, ProvisionedBadge, QueryState } from '../components/common';
import { ListPager, ListSearch, useReferencePage } from '../components/PagedList';
import {
  chainPagesNobody,
  currentSchedule,
  stepReachesNobody,
  stepSentence,
  type ChainNames,
} from './chain-sentence';
import { RoleNotice, useCan } from '../auth/permissions';
import { useI18n } from '../i18n/I18nProvider';
import { useSubmitShortcut } from '../ui/useSubmitShortcut';
import type { Messages } from '../i18n/messages';

/**
 * Resolves the ids a chain step carries into the names a person knows.
 *
 * These three collections are small and already cached by other pages, so this
 * costs nothing beyond the first visit — and it is what turns
 * `usr_5d5c8e52efe0` into "Ada Okonkwo" on the one screen where knowing which
 * human is meant is the whole point.
 */
function useChainNames(chains: unknown): ChainNames {
  const users = useReferences('users', referenceIds(chains, ['user_ids']));
  const teams = useReferences('teams', referenceIds(chains, ['team_id']));
  const schedules = useReferences('schedules', referenceIds(chains, ['schedule_id', 'outside_schedule_id']));
  const map = (items: Array<{ id: string; name?: string }> | undefined) =>
    new Map((items ?? []).map((item) => [item.id, item.name ?? item.id]));
  const userNames = map(users.data);
  const teamNames = map(teams.data);
  const scheduleNames = map(schedules.data);
  return {
    user: (id) => userNames.get(id) ?? id,
    team: (id) => teamNames.get(id) ?? id,
    schedule: (id) => scheduleNames.get(id) ?? id,
  };
}

function useStepHint() {
  const { t } = useI18n();
  return (kind: StepKind) => t(`chains.hint.${kind}` as keyof Pick<Messages, `chains.hint.${StepKind}`>);
}

export function EscalationChainsPage() {
  const { t } = useI18n();
  const canEdit = useCan('edit');
  const stepHint = useStepHint();
  const chains = useReferencePage('escalation-chains');
  const rows = chains.rows;
  const names = useChainNames(rows.items);
  const remove = useDelete('escalation-chains');
  const [selected, setSelected] = useState<EscalationChain | null>(null);
  const [creating, setCreating] = useState(false);

  return (
    <>
      <PageHeader
        title={t('chains.title')}
        description={t('chains.description')}
        actions={
          <Button leftSection={<IconPlus size={16} />} disabled={!canEdit} onClick={() => setCreating(true)}>
            {t('chains.add')}
          </Button>
        }
      />
      <RoleNotice need="edit" />

      <ListSearch list={rows} />

      <QueryState
        query={chains}
        isEmpty={(data) => data.items.length === 0}
        emptyLabel={t('chains.empty')}
      >
        {() => (
          <Stack gap="md">
            {rows.items.map((chain) => (
              <Paper withBorder p="lg" key={chain.id} className="nxs-wrap-content">
                <Group justify="space-between" mb="sm">
                  <Group gap="sm">
                    <Text fw={600}>{chain.name}</Text>
                    <Badge variant="light">{t('chains.stepsCount', { count: (chain.steps ?? []).length })}</Badge>
                    <ProvisionedBadge by={chain.provisioned_by} />
                  </Group>
                  <Group gap="xs">
                    <WhoNowButton chain={chain} />
                    <Button
                      size="compact-sm"
                      variant="light"
                      disabled={!canEdit || Boolean(chain.provisioned_by)}
                      onClick={() => setSelected(chain)}
                    >
                      {t('chains.editSteps')}
                    </Button>
                    <ConfirmDeleteButton
                      label={chain.name}
                      loading={remove.isPending}
                      disabled={!canEdit || Boolean(chain.provisioned_by)}
                      disabledReason={t('common.provisionedHint', { tool: chain.provisioned_by ?? '' })}
                      onConfirm={() => remove.mutate(chain.id)}
                    />
                  </Group>
                </Group>
                <Group gap={8} wrap="wrap">
                  {(chain.steps ?? []).length === 0 && (
                    <Text size="sm" c="dimmed">
                      {t('chains.draft')}
                    </Text>
                  )}
                  {/* The chain as a sentence: what it does, to whom, in order.
                      The wire names of the step kinds are in the editor, where
                      somebody is choosing between them — not here, where
                      somebody is checking whether this chain wakes the right
                      person. */}
                  {(chain.steps ?? []).map((step, index) => (
                    <Group gap={8} key={step.id ?? index} wrap="nowrap">
                      {index > 0 && (
                        <Text size="sm" c="dimmed" aria-hidden>
                          →
                        </Text>
                      )}
                      <Tooltip label={stepHint(step.kind)} withArrow>
                        <Text
                          size="sm"
                          c={stepReachesNobody(step) ? 'orange' : undefined}
                          fw={stepReachesNobody(step) ? 500 : 400}
                        >
                          {stepSentence(step, names, t)}
                        </Text>
                      </Tooltip>
                    </Group>
                  ))}
                </Group>
                {chainPagesNobody(chain.steps) && (chain.steps ?? []).length > 0 && (
                  <Group gap={8} mt="xs">
                    <IconAlertTriangle size={14} color="var(--mantine-color-orange-6)" />
                    <Text size="xs" c="orange">
                      {t('chains.pagesNobody')}
                    </Text>
                  </Group>
                )}
              </Paper>
            ))}
          </Stack>
        )}
      </QueryState>

      <ListPager list={rows} />

      <CreateChainModal opened={creating} onClose={() => setCreating(false)} />
      <StepsModal chain={selected} onClose={() => setSelected(null)} />
    </>
  );
}

/**
 * "Who does this page right now" — the question a chain exists to answer, and
 * the one nobody could ask without sending a real alert.
 *
 * It resolves the notifying steps against the current rotas and duty flags and
 * lists the people, without delivering anything. The class of error it catches
 * is the expensive one: a chain that looks configured, is configured, and
 * reaches nobody tonight because the rota it names has a hole.
 */
function WhoNowButton({ chain }: { chain: EscalationChain }) {
  const { t } = useI18n();
  const [opened, setOpened] = useState(false);
  const steps = chain.steps ?? [];
  const teams = useReferences('teams', referenceIds(steps.filter((step) => step.kind === 'NOTIFY_TEAM'), ['team_id']));
  const onCall = useOnCall({ refetchInterval: opened ? 30_000 : undefined });

  const users = useReferences('users', [...referenceIds(chain, ['user_ids']), ...referenceIds(teams.data, ['member_ids']), ...referenceIds(onCall.data, ['user_id'])]);
  const userName = new Map((users.data ?? []).map((user) => [user.id, user.name]));
  const teamById = new Map((teams.data ?? []).map((team) => [team.id, team]));
  const dutyRoles = new Map((onCall.data?.items ?? []).map((item) => [item.schedule_id, item.duty_role || 'primary']));
  const onCallBySchedule = new Map<string, string[]>();
  for (const entry of onCall.data?.items ?? []) {
    const list = onCallBySchedule.get(entry.schedule_id) ?? [];
    list.push(entry.name || entry.username || entry.user_id);
    onCallBySchedule.set(entry.schedule_id, list);
  }

  const reached: string[] = [];
  for (const step of steps) {
    if (step.kind === 'NOTIFY_USER') {
      for (const id of (step.user_ids ?? []) as string[]) reached.push(userName.get(id) ?? id);
    } else if (step.kind === 'NOTIFY_TEAM' && step.team_id) {
      const team = teamById.get(step.team_id);
      for (const member of team?.member_ids ?? []) {
        reached.push(userName.get(member) ?? member);
      }
    } else if (step.kind === 'NOTIFY_SCHEDULE' && step.schedule_id) {
      const id = currentSchedule(step, onCall.data?.at);
      if (id && (!step.duty_role || dutyRoles.get(id) === step.duty_role)) reached.push(...(onCallBySchedule.get(id) ?? []));
    } else if (step.kind === 'NOTIFY_DUTY_USERS') {
      for (const user of users.data ?? []) {
        if (user.on_duty) reached.push(user.name);
      }
    }
  }
  const unique = Array.from(new Set(reached));

  return (
    <>
      <Button
        size="compact-sm"
        variant="subtle"
        leftSection={<IconUserSearch size={14} />}
        onClick={() => { setOpened(true); void onCall.refetch(); }}
      >
        {t('chains.whoNow')}
      </Button>
      <Modal opened={opened} onClose={() => setOpened(false)} title={t('chains.whoNow')} centered>
        <Stack gap="sm">
          {onCall.isFetching ? <Text size="sm">{t('common.loading')}</Text> : unique.length === 0 ? (
            <Text size="sm" c="orange">
              {t('chains.whoNowEmpty')}
            </Text>
          ) : (
            <Group gap="xs" wrap="wrap">
              {unique.map((name) => (
                <Badge key={name} variant="light">
                  {name}
                </Badge>
              ))}
            </Group>
          )}
          <Text size="xs" c="dimmed">
            {t('chains.whoNowHint')}
          </Text>
        </Stack>
      </Modal>
    </>
  );
}

function CreateChainModal({ opened, onClose }: { opened: boolean; onClose: () => void }) {
  const create = useCreate('escalation-chains');
  const [name, setName] = useState('');
  const { t } = useI18n();

  const submit = () => {
    if (!name.trim()) return;
    create.mutate(
      { name, steps: [] },
      {
        onSuccess: () => {
          setName('');
          onClose();
        },
      },
    );
  };
  useSubmitShortcut(opened, submit);

  return (
    <Modal opened={opened} onClose={onClose} title={t('chains.add')} centered>
      <Stack>
        <TextInput
          label={t('common.name')}
          required
          value={name}
          onChange={(event) => setName(event.currentTarget.value)}
        />
        <Group justify="flex-end" gap="xs">
          <Button variant="default" onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button
            loading={create.isPending}
            disabled={!name.trim()}
            onClick={submit}
          >
            {t('common.create')}
          </Button>
        </Group>
      </Stack>
    </Modal>
  );
}

function StepsModal({ chain, onClose }: { chain: EscalationChain | null; onClose: () => void }) {
  const update = useUpdate('escalation-chains');
  const [steps, setSteps] = useState<EscalationStep[]>([]);
  const { t } = useI18n();
  const stepHint = useStepHint();

  useEffect(() => setSteps(chain?.steps ?? []), [chain]);

  const admin = useCan('admin');
  const routed = steps.filter((s) => s.kind === 'NOTIFY_SCHEDULE' && s.time_window);
  const schedules = useReferences('schedules', referenceIds(routed, ['schedule_id', 'outside_schedule_id']));
  const owners = new Map((schedules.data ?? []).map((s) => [s.id, s.team_id]));
  const invalid = routed.some((s) => {
    const w = s.time_window!;
    return !s.schedule_id || !w.outside_schedule_id || s.schedule_id === w.outside_schedule_id ||
      !w.start || !w.end || w.start === w.end || !w.timezone.trim();
  });
  const denied = !admin && routed.some((s) => {
    const id = s.time_window!.outside_schedule_id;
    return !owners.has(s.schedule_id!) || !owners.has(id) || owners.get(s.schedule_id!) !== owners.get(id);
  });
  const save = () => {
    if (chain && !invalid && !denied) update.mutate({ id: chain.id, body: { steps } }, { onSuccess: onClose });
  };
  useSubmitShortcut(chain !== null, save);

  const patch = (index: number, changes: Partial<EscalationStep>) =>
    setSteps(steps.map((step, i) => (i === index ? { ...step, ...changes } : step)));

  const move = (index: number, delta: number) => {
    const target = index + delta;
    if (target < 0 || target >= steps.length) return;
    const next = [...steps];
    [next[index], next[target]] = [next[target], next[index]];
    setSteps(next);
  };

  return (
    <Modal
      opened={chain !== null}
      onClose={onClose}
      title={chain ? t('chains.stepsOf', { name: chain.name }) : ''}
      size="xl"
      centered
    >
      <Stack>
        {steps.length === 0 && (
          <Text size="sm" c="dimmed">
            {t('chains.noSteps')}
          </Text>
        )}

        {steps.map((step, index) => (
          <Card withBorder key={index} p="md">
            <Stack gap="sm">
              <Group gap="sm" className="nxs-form-row">
                <Badge variant="light">{index + 1}</Badge>
                <Select
                  data={STEP_KINDS}
                  value={step.kind}
                  onChange={(value) => patch(index, { kind: (value ?? 'WAIT') as StepKind })}
                  allowDeselect={false}
                  w={220}
                />
                <Text size="xs" c="dimmed">
                  {stepHint(step.kind)}
                </Text>
                <Group gap={4} ml="auto" wrap="nowrap">
                  <ActionIcon
                    variant="subtle"
                    onClick={() => move(index, -1)}
                    disabled={index === 0}
                    aria-label={t('chains.moveUp')}
                  >
                    <IconArrowUp size={16} />
                  </ActionIcon>
                  <ActionIcon
                    variant="subtle"
                    onClick={() => move(index, 1)}
                    disabled={index === steps.length - 1}
                    aria-label={t('chains.moveDown')}
                  >
                    <IconArrowDown size={16} />
                  </ActionIcon>
                  <ActionIcon
                    color="red"
                    variant="subtle"
                    onClick={() => setSteps(steps.filter((_, i) => i !== index))}
                    aria-label={t('chains.removeStep')}
                  >
                    <IconTrash size={16} />
                  </ActionIcon>
                </Group>
              </Group>
              <StepFields step={step} onChange={(changes) => patch(index, changes)} />
            </Stack>
          </Card>
        ))}

        {invalid && <Text c="red" role="alert">{t('chains.invalidWindow')}</Text>}
        {!invalid && denied && !schedules.isLoading && <Text c="red" role="alert">{t('chains.adminOnly')}</Text>}
        <Group justify="space-between">
          <Button
            variant="light"
            leftSection={<IconPlus size={16} />}
            onClick={() => setSteps([...steps, { kind: 'WAIT', delay_minutes: 5 }])}
          >
            {t('chains.addStep')}
          </Button>
          <Group justify="flex-end" gap="xs">
            <Button variant="default" onClick={onClose}>
              {t('common.cancel')}
            </Button>
            <Button
              leftSection={<IconDeviceFloppy size={16} />}
              loading={update.isPending}
              disabled={invalid || denied}
              onClick={save}
            >
              {t('chains.save')}
            </Button>
          </Group>
        </Group>
      </Stack>
    </Modal>
  );
}

function StepFields({
  step,
  onChange,
}: {
  step: EscalationStep;
  onChange: (changes: Partial<EscalationStep>) => void;
}) {
  const { t, timeZone } = useI18n();

  switch (step.kind) {
    case 'WAIT':
      return (
        <NumberInput
          label={t('chains.delay')}
          min={0}
          value={step.delay_minutes ?? 0}
          onChange={(value) => onChange({ delay_minutes: Number(value) || 0 })}
          w={200}
        />
      );

    case 'NOTIFY_USER':
      return (
        <ReferenceMultiSelect
          label={t('common.users')}
          searchable
          resource="users"
          value={step.user_ids ?? []}
          onChange={(value) => onChange({ user_ids: value })}
        />
      );

    case 'NOTIFY_SCHEDULE': {
      const w = step.time_window;
      return (
        <Stack gap="xs">
          <Switch
            label={t('chains.timeRouting')}
            checked={!!w}
            onChange={(event) => onChange({
              time_window: event.currentTarget.checked ? {
                timezone: timeZone, days: ['mon', 'tue', 'wed', 'thu', 'fri'],
                start: '09:00', end: '18:00', outside_schedule_id: '',
              } : undefined,
            })}
          />
          {w && (
            <>
              <SimpleGrid className="nxs-field-grid" type="container" cols={{ base: 1, '32rem': 2 }}>
                <MultiSelect
                  label={t('schedule.days')}
                  data={RESTRICTION_DAYS.map((d) => ({ value: d, label: t(`chains.day.${d}`) }))}
                  value={w.days}
                  onChange={(values) => onChange({ time_window: { ...w, days: RESTRICTION_DAYS.filter((d) => values.includes(d)) } })}
                />
                <TextInput
                  label={t('common.timezone')}
                  placeholder="Asia/Novosibirsk"
                  value={w.timezone}
                  onChange={(e) => onChange({ time_window: { ...w, timezone: e.currentTarget.value } })}
                />
                {(['start', 'end'] as const).map((key) => (
                  <TextInput key={key} type="time" label={t(key === 'start' ? 'maintenance.from' : 'schedule.to')}
                    value={w[key]} onChange={(e) => onChange({ time_window: { ...w, [key]: e.currentTarget.value } })} />
                ))}
              </SimpleGrid>
              <Text size="xs" c="dimmed">{t('chains.windowHint')}</Text>
            </>
          )}
          <TextInput label={t('schedule.requiredRole')} description={t('schedule.roleHint')}
            value={step.duty_role ?? ''} onChange={(event) => onChange({ duty_role: event.currentTarget.value || undefined })} />
          <ReferenceSelect
            label={t(w ? 'chains.inside' : 'chains.schedule')}
            resource="schedules"
            value={step.schedule_id ?? null}
            onChange={(value) => onChange({ schedule_id: value ?? '' })}
          />
          {w && (
            <ReferenceSelect
              label={t('chains.outside')}
              resource="schedules"
              description={t('chains.adminOnly')}
              value={w.outside_schedule_id || null}
              onChange={(value) => onChange({ time_window: { ...w, outside_schedule_id: value ?? '' } })}
            />
          )}
          {/* Saving is refused when the schedule has gaps in the next week; this
              is how an operator accepts them deliberately. */}
          <Checkbox
            label={t(w ? 'chains.acceptWindowGaps' : 'chains.acceptGaps')}
            checked={step.allow_uncovered ?? false}
            onChange={(event) => onChange({ allow_uncovered: event.currentTarget.checked })}
          />
        </Stack>
      );
    }

    case 'NOTIFY_TEAM':
      return (
        <ReferenceSelect
          label={t('common.team')}
          searchable
          resource="teams"
          value={step.team_id ?? null}
          onChange={(value) => onChange({ team_id: value })}
        />
      );

    case 'NOTIFY_DUTY_USERS':
      return (
        <Group align="flex-end">
          <ReferenceSelect
            label={t('common.team')}
            placeholder={t('chains.anyTeam')}
            clearable
            searchable
            resource="teams"
            value={step.team_id ?? null}
            onChange={(value) => onChange({ team_id: value })}
            w={260}
          />
          <Switch
            label={t('chains.fallbackAll')}
            checked={step.fallback_to_all ?? true}
            onChange={(event) => onChange({ fallback_to_all: event.currentTarget.checked })}
          />
        </Group>
      );

    case 'NOTIFY_EMERGENCY':
      return (
        <ReferenceSelect
          label={t('chains.emergencyUser')}
          placeholder={t('chains.useIntegrationPolicy')}
          clearable
          searchable
          resource="users"
          value={step.user_id ?? null}
          onChange={(value) => onChange({ user_id: value })}
          w={280}
        />
      );

    case 'TRIGGER_WEBHOOK':
      return (
        <TextInput
          label={t('chains.webhookUrl')}
          placeholder="https://example.com/hook"
          value={step.webhook_url ?? ''}
          onChange={(event) => onChange({ webhook_url: event.currentTarget.value })}
        />
      );

    case 'CREATE_ISSUE': {
      const tracker = step.tracker_type || 'redmine';
      const native = ['jira', 'gitlab', 'yandex_tracker', 'youtrack'].includes(tracker);
      return (
        <Stack gap="xs">
          <SimpleGrid className="nxs-field-grid" type="container" cols={{ base: 1, '32rem': 3 }}>
            <Select
              label={t('chains.trackerType')}
              allowDeselect={false}
              value={tracker}
              data={[
                { value: 'redmine', label: 'Redmine' },
                { value: 'jira', label: 'Jira Cloud' },
                { value: 'gitlab', label: 'GitLab Issues' },
                { value: 'yandex_tracker', label: 'Yandex Tracker' },
                { value: 'youtrack', label: 'YouTrack' },
                { value: 'generic', label: 'Generic HTTP' },
              ]}
              onChange={(value) => {
                if (value && value !== tracker) onChange({ tracker_type: value, token: '', token_env: '', url: '', project: '' });
              }}
            />
            <TextInput
              label={t('chains.url')}
              required
              value={step.url ?? ''}
              onChange={(event) => onChange({ url: event.currentTarget.value })}
            />
            <TextInput
              label={t('chains.project')}
              required={native}
              placeholder={{ jira: 'OPS', gitlab: 'team/project', yandex_tracker: 'QUEUE', youtrack: '0-42' }[tracker]}
              value={step.project ?? ''}
              onChange={(event) => onChange({ project: event.currentTarget.value })}
            />
          </SimpleGrid>
          {tracker === 'yandex_tracker' && (
            <SimpleGrid className="nxs-field-grid" type="container" cols={{ base: 1, '28rem': 2 }}>
              <TextInput
                label={t('chains.yandexOrg')}
                disabled={Boolean(step.yandex_cloud_org_id)}
                required={!step.yandex_cloud_org_id}
                value={step.yandex_org_id ?? ''}
                onChange={(event) => onChange({ yandex_org_id: event.currentTarget.value })}
              />
              <TextInput
                label={t('chains.yandexCloudOrg')}
                disabled={Boolean(step.yandex_org_id)}
                required={!step.yandex_org_id}
                value={step.yandex_cloud_org_id ?? ''}
                onChange={(event) => onChange({ yandex_cloud_org_id: event.currentTarget.value })}
              />
            </SimpleGrid>
          )}
          <SimpleGrid className="nxs-field-grid" type="container" cols={{ base: 1, '28rem': 2 }}>
            {tracker === 'jira' && (
              <TextInput
                label={t('chains.jiraIssueType')}
                placeholder="Task"
                value={step.jira_issue_type ?? ''}
                onChange={(event) => onChange({ jira_issue_type: event.currentTarget.value })}
              />
            )}
            {!native && (
              <TextInput
                label={t('chains.token')}
                value={step.token ?? ''}
                onChange={(event) => onChange({ token: event.currentTarget.value })}
              />
            )}
            <TextInput
              label={t('chains.tokenEnv')}
              required={native}
              description={tracker === 'jira' ? t('chains.jiraTokenEnv') : t('chains.tokenEnvDescription')}
              value={step.token_env ?? ''}
              onChange={(event) => onChange({ token_env: event.currentTarget.value })}
            />
          </SimpleGrid>
          <TextInput
            classNames={{ input: 'nxs-code-input' }}
            label={t('chains.subjectTemplate')}
            value={step.subject_template ?? ''}
            onChange={(event) => onChange({ subject_template: event.currentTarget.value })}
          />
          <Textarea
            classNames={{ input: 'nxs-code-input' }}
            label={t('chains.bodyTemplate')}
            autosize
            minRows={3}
            value={step.body_template ?? ''}
            onChange={(event) => onChange({ body_template: event.currentTarget.value })}
          />
        </Stack>
      );
    }

    case 'REPEAT':
      return (
        <Group>
          <NumberInput
            label={t('chains.fromPosition')}
            min={0}
            value={step.from_position ?? 0}
            onChange={(value) => onChange({ from_position: Number(value) || 0 })}
            w={160}
          />
          <NumberInput
            label={t('chains.maxRepeats')}
            min={1}
            value={step.max_repeat_count ?? 50}
            onChange={(value) => onChange({ max_repeat_count: Number(value) || 1 })}
            w={160}
          />
          <NumberInput
            label={t('chains.cooldown')}
            min={0}
            value={step.cooldown_minutes ?? 60}
            onChange={(value) => onChange({ cooldown_minutes: Number(value) || 0 })}
            w={180}
          />
        </Group>
      );

    case 'RESOLVE':
      return (
        <Text size="sm" c="dimmed">
          {t('chains.noConfig')}
        </Text>
      );
  }
}

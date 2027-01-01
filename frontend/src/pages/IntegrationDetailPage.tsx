import {GrafanaEditor} from '../components/Grafana';
import { ReferenceMultiSelect, ReferenceSelect } from '../components/ReferenceSelect';
import { useEffect, useState } from 'react';
import {
  ActionIcon,
  Button,
  Card,
  Checkbox,
  Group,
  JsonInput,
  MultiSelect,
  NumberInput,
  Paper,
  Radio,
  Select,
  SimpleGrid,
  Stack,
  Tabs,
  TagsInput,
  Text,
  TextInput,
  Textarea,
  Title,
} from '@mantine/core';
import { IconArrowLeft, IconDeviceFloppy, IconPlus, IconRefresh, IconTrash } from '@tabler/icons-react';
import { Link, useParams } from 'react-router';
import { useRouteSimulation, useDebugRoute, useItem, useRotateKey, useUpdate } from '../api/hooks';
import {
  NOTIFICATION_TARGET_TYPES,
  type Integration,
  type IntegrationRoute,
  type NotificationPolicy,
  type NotificationTargetType,
  type RouteMatchType,
} from '../api/types';
import { JsonBlock, PageHeader, ProvisionedNotice, QueryState } from '../components/common';
import { CopyField, ingestUrl } from './IntegrationsPage';
import { RoleNotice, useTeamPermission, useCan } from '../auth/permissions';
import { useI18n } from '../i18n/I18nProvider';
import { useChannelLabel } from '../i18n/domain';

export function IntegrationDetailPage() {
  const { t } = useI18n();
  const { id } = useParams<{ id: string }>();
  const integration = useItem('integrations', id);
  const canEdit = useTeamPermission('edit').forTeam(integration.data?.team_id);

  return (
    <>
      <PageHeader
        title={integration.data?.name ?? t('integration.title')}
        description={id}
        actions={
          <Button
            component={Link}
            to="/integrations"
            variant="default"
            leftSection={<IconArrowLeft size={16} />}
          >
            {t('common.back')}
          </Button>
        }
      />
      {!canEdit && <RoleNotice need="edit" />}
      <QueryState query={integration}>
        {(data) => (
          <>
            <ProvisionedNotice by={data.provisioned_by} />
            <Tabs defaultValue="overview">
            <Tabs.List mb="md">
              <Tabs.Tab value="overview">{t('integration.overview')}</Tabs.Tab>
              <Tabs.Tab value="routes">{t('integration.routesTab', { count: (data.routes ?? []).length })}</Tabs.Tab>
              <Tabs.Tab value="policy">{t('integration.policy')}</Tabs.Tab>
              <Tabs.Tab value="templates">{t('integration.templates')}</Tabs.Tab>
              <Tabs.Tab value="grafana">Grafana</Tabs.Tab>
              <Tabs.Tab value="debug">{t('integration.debugger')}</Tabs.Tab>
            </Tabs.List>
            <Tabs.Panel value="overview">
              <OverviewTab integration={data} />
            </Tabs.Panel>
            <Tabs.Panel value="routes">
              <RoutesTab integration={data} />
            </Tabs.Panel>
            <Tabs.Panel value="policy">
              <PolicyTab integration={data} />
            </Tabs.Panel>
            <Tabs.Panel value="templates">
              <TemplatesTab integration={data} />
            </Tabs.Panel>
            <Tabs.Panel value="grafana"><GrafanaEditor key={data.id} integration={data} editable={canEdit && !data.provisioned_by} /></Tabs.Panel>
            <Tabs.Panel value="debug">
              <DebugTab integration={data} />
            </Tabs.Panel>
            </Tabs>
          </>
        )}
      </QueryState>
    </>
  );
}

function OverviewTab({ integration }: { integration: Integration }) {
  const update = useUpdate('integrations');
  const rotate = useRotateKey();
  const [name, setName] = useState(integration.name);
  const [service, setService] = useState(integration.technical_service);
  const [groupBy, setGroupBy] = useState((integration.group_by ?? []).join(', '));
  // The API never returns the secret, only whether one is set. The field holds
  // a replacement: left empty it changes nothing, so saving the name cannot
  // wipe a secret the form was never shown.
  const [secret, setSecret] = useState('');
  const secretSet = Boolean(integration.webhook_secret_set);
  const { t } = useI18n();
  const edit = useTeamPermission('edit');
  const canEdit = edit.forTeam(integration.team_id);
  const [team, setTeam] = useState<string | null>(integration.team_id || null);

  useEffect(() => {
    setTeam(integration.team_id || null);
    setName(integration.name);
    setService(integration.technical_service);
    setGroupBy((integration.group_by ?? []).join(', '));
    setSecret('');
  }, [integration]);

  const save = () =>
    update.mutate({
      id: integration.id,
      body: {
        name,
        ...(team !== (integration.team_id || null) ? { team_id: team ?? '' } : {}),
        ...(service !== integration.technical_service ? { technical_service: service ?? null } : {}),
        group_by: groupBy
          .split(',')
          .map((part) => part.trim())
          .filter(Boolean),
        ...(secret !== '' ? { webhook_secret: secret } : {}),
      },
    });
  const removeSecret = () => update.mutate({ id: integration.id, body: { webhook_secret: null } });

  return (
    <Stack gap="md">
      <Paper withBorder p="lg">
        <Stack>
          <TextInput
            label={t('common.name')}
            value={name}
            onChange={(event) => setName(event.currentTarget.value)}
          />
          <ReferenceSelect
            resource="teams"
            label={t('integrations.owningTeam')}
            description={t('integration.teamChange')}
            placeholder={t('ops.noTeam')}
            clearable={edit.forTeam(null)}
            allowDeselect={edit.forTeam(null)}
            value={team}
            onChange={setTeam}
            disabled={!canEdit || Boolean(integration.provisioned_by)}
            error={!edit.forTeam(team) && canEdit ? t('integration.teamDenied') : undefined}
          />
          <TextInput
            label={t('integrations.groupBy')}
            description={t('integrations.groupByDescription')}
            value={groupBy}
            onChange={(event) => setGroupBy(event.currentTarget.value)}
          />
          <Checkbox
            label={t('integration.serviceCard')}
            description={t('integration.serviceHelp')}
            checked={Boolean(service)}
            disabled={!canEdit || Boolean(integration.provisioned_by)}
            onChange={(event) => setService(event.currentTarget.checked
              ? integration.technical_service ?? { name, criticality: 'P3' }
              : null)}
          />
          {service && (
            <SimpleGrid cols={{ base: 1, sm: 2 }}>
              <TextInput label={t('integration.serviceName')} required value={service.name}
                onChange={(event) => setService({ ...service, name: event.currentTarget.value })} />
              <Select label={t('integration.serviceTier')} data={['P1', 'P2', 'P3', 'P4']}
                allowDeselect={false} value={service.criticality}
                onChange={(value) => {
                  if (value) setService({ ...service, criticality: value as typeof service.criticality });
                }} />
              <TagsInput
                label={t('map.depends')}
                description={t('map.dependencyHelp')}
                disabled={!canEdit || Boolean(integration.provisioned_by)}
                maxTags={32}
                value={service.depends_on ?? []}
                isDuplicate={(value, items) => items.includes(value.trim())}
                onChange={(depends_on) => setService({ ...service, depends_on })}
              />
              <TextInput label={t('group.coordRole')} placeholder="coordinator"
                value={service.coordinator_role ?? ''}
                onChange={(event) => setService({ ...service, coordinator_role: event.currentTarget.value })} />
              {!!integration.incident_rule_history?.length && <Select label={t('jobs.restore')} clearable
                data={integration.incident_rule_history.map(r=>({value:r.version!,label:r.mode+' · '+r.version}))}
                value={service.restore_rule_version ?? null}
                onChange={v=>setService({...service,restore_rule_version:v ?? undefined})}/>}
              <Select disabled={!!service.restore_rule_version} label={t('jobs.mode')} value={service.incident_rule?.mode ?? 'off'} allowDeselect={false}
                data={(['off','preview','draft'] as const).map(value=>({value,label:t(`jobs.${value}`)}))}
                onChange={mode=>setService({...service,incident_rule:mode==='draft'||mode==='preview'
                  ? {...(service.incident_rule ?? {after_seconds:300}),mode,declare_for_team_id:undefined} : null})}/>
              {!service.restore_rule_version && service.incident_rule && <>
                {team && team===integration.team_id && integration.technical_service?.incident_rule?.mode==='draft' && service.incident_rule.mode==='draft' &&
                  <Checkbox label={t('jobs.declare')} checked={service.incident_rule.declare_for_team_id===team}
                    onChange={ev=>setService({...service,incident_rule:{...service.incident_rule!,declare_for_team_id:ev.currentTarget.checked ? team : undefined}})}/>}
                <Checkbox label={t('jobs.attach')} checked={!!service.incident_rule.attach_if_unique}
                  onChange={ev=>setService({...service,incident_rule:{...service.incident_rule!,attach_if_unique:ev.currentTarget.checked}})}/>
                <ReferenceMultiSelect resource="users" maxValues={20} label={t('jobs.invite')} value={service.incident_rule.invite_user_ids ?? []}
                  onChange={ids=>setService({...service,incident_rule:{...service.incident_rule!,invite_user_ids:ids}})}/>
                <Select label={t('jobs.suggestion')} clearable value={service.incident_rule.suggest_category ?? null}
                  data={(['unknown','action','warning','false_positive','duplicate'] as const).map(value=>({value,label:t(`quality.${value}`)}))}
                  onChange={v=>setService({...service,incident_rule:{...service.incident_rule!,
                    suggest_category:(v ?? undefined) as typeof service.incident_rule.suggest_category}})}/>
                <Select label={t('jobs.when')} value={service.incident_rule.step ? 'step':'time'} allowDeselect={false}
                  data={['step','time'].map(value=>({value,label:t(value==='time'?'jobs.time':'jobs.step')}))}
                  onChange={v=>setService({...service,incident_rule:{...service.incident_rule!,
                    ...(v==='step'?{step:1,after_seconds:undefined}:{after_seconds:300,step:undefined})}})}/>
                {service.incident_rule.step
                  ? <NumberInput label={t('jobs.step')} min={1} max={1000} allowDecimal={false} value={service.incident_rule.step}
                      onChange={v=>setService({...service,incident_rule:{...service.incident_rule!,step:Number(v)||1}})}/>
                  : <NumberInput label={t('jobs.time')} min={0} max={2592000} allowDecimal={false} value={service.incident_rule.after_seconds}
                      onChange={v=>setService({...service,incident_rule:{...service.incident_rule!,after_seconds:Number(v)}})}/>}
              </>}
              <TextInput label={t('integration.runbookTemplate')}
                description="https://git.example/projects/{project}/diagnostics/{alertname}.md"
                value={service.runbook_url_template ?? ''}
                onChange={(event) => setService({ ...service, runbook_url_template: event.currentTarget.value })} />
              <TextInput label={t('integration.redmineProfile')} description={t('integration.redmineHint')}
                value={service.redmine_profile ?? ''}
                onChange={(event) => setService({ ...service, redmine_profile: event.currentTarget.value })} />
              <TextInput label={t('integration.runbook')} type="url" value={service.runbook_url ?? ''}
                onChange={(event) => setService({ ...service, runbook_url: event.currentTarget.value })} />
              <TextInput label={t('integration.dashboard')} type="url" value={service.dashboard_url ?? ''}
                onChange={(event) => setService({ ...service, dashboard_url: event.currentTarget.value })} />
            </SimpleGrid>
          )}
          <TextInput
            label={t('integration.webhookSecret')}
            description={
              secretSet
                ? t('integration.webhookSecretConfigured')
                : t('integration.webhookSecretDescription')
            }
            placeholder={secretSet ? t('integration.webhookSecretKeep') : undefined}
            value={secret}
            onChange={(event) => setSecret(event.currentTarget.value)}
          />
          {secretSet && (
            <Group>
              <Button
                variant="subtle"
                color="red"
                size="xs"
                leftSection={<IconTrash size={14} />}
                onClick={removeSecret}
                loading={update.isPending}
                disabled={!canEdit || Boolean(integration.provisioned_by)}
              >
                {t('integration.webhookSecretRemove')}
              </Button>
            </Group>
          )}
          <Group justify="flex-end">
            <Button
              leftSection={<IconDeviceFloppy size={16} />}
              onClick={save}
              loading={update.isPending}
              disabled={!canEdit || !edit.forTeam(team) || Boolean(integration.provisioned_by)}
            >
              {t('common.save')}
            </Button>
          </Group>
        </Stack>
      </Paper>

      <Paper withBorder p="lg">
        <Stack gap="sm">
          <Title order={5}>{t('integration.ingestion')}</Title>
          <SimpleGrid cols={{ base: 1, md: 2 }}>
            <div>
              <Text size="xs" c="dimmed" tt="uppercase" fw={600} mb={4}>
                {t('integration.endpoint')}
              </Text>
              <CopyField value={ingestUrl(integration)} />
            </div>
            <div>
              <Text size="xs" c="dimmed" tt="uppercase" fw={600} mb={4}>
                {t('integration.routingKey')}
              </Text>
              <CopyField value={integration.key} />
            </div>
          </SimpleGrid>
          <Group>
            <Button
              variant="light"
              color="orange"
              leftSection={<IconRefresh size={16} />}
              loading={rotate.isPending}
              disabled={!canEdit}
              onClick={() => rotate.mutate(integration.id)}
            >
              {t('integration.rotateKey')}
            </Button>
            <Text size="xs" c="dimmed">
              {t('integration.rotateWarning')}
            </Text>
          </Group>
        </Stack>
      </Paper>
    </Stack>
  );
}

/**
 * A route being edited. Saved routes always carry an `id` — the contract
 * guarantees it on read — but one added here has none until the server assigns
 * it on save, so the editor works with a draft type rather than pretending an
 * unsaved route is a complete one.
 */
type RouteDraft = Omit<IntegrationRoute, 'id'> & { id?: string };

const EMPTY_ROUTE: RouteDraft = {
  name: '',
  match_type: 'labels',
  is_default: false,
  labels: {},
  pattern: '',
  escalation_chain_id: null,
};

function RoutesTab({ integration }: { integration: Integration }) {
  const update = useUpdate('integrations');

  const [routes, setRoutes] = useState<RouteDraft[]>(integration.routes ?? []);
  const { t } = useI18n();
  const canEdit = useTeamPermission('edit').forTeam(integration.team_id);

  useEffect(() => setRoutes(integration.routes ?? []), [integration]);

  const patch = (index: number, changes: Partial<RouteDraft>) =>
    setRoutes(routes.map((route, i) => (i === index ? { ...route, ...changes } : route)));

  const setDefault = (index: number) =>
    setRoutes(routes.map((route, i) => ({ ...route, is_default: i === index })));

  const defaultCount = routes.filter((route) => route.is_default).length;

  const save = () => update.mutate({ id: integration.id, body: { routes } });

  return (
    <Stack gap="md">
      <Group justify="space-between">
        <Text size="sm" c="dimmed">
          {t('integration.routesHelp')}
        </Text>
        <Group>
          <Button
            variant="light"
            leftSection={<IconPlus size={16} />}
            onClick={() => setRoutes([...routes, { ...EMPTY_ROUTE, name: `route-${routes.length + 1}` }])}
          >
            {t('integration.addRoute')}
          </Button>
          <Button
            leftSection={<IconDeviceFloppy size={16} />}
            onClick={save}
            loading={update.isPending}
            disabled={defaultCount !== 1 || !canEdit || Boolean(integration.provisioned_by)}
          >
            {t('integration.saveRoutes')}
          </Button>
        </Group>
      </Group>

      {defaultCount !== 1 && (
        <Text size="sm" c="red">
          {t('integration.defaultCount', { count: defaultCount })}
        </Text>
      )}

      {routes.map((route, index) => (
        <Card withBorder key={index} p="lg">
          <Stack>
            <Group align="flex-end" wrap="wrap">
              <TextInput
                label={t('common.name')}
                value={route.name}
                onChange={(event) => patch(index, { name: event.currentTarget.value })}
                w={200}
              />
              <TextInput label={t('group.coordRole')} value={route.coordinator_role ?? ''}
                onChange={(event) => patch(index, { coordinator_role: event.currentTarget.value })} />
              <Select
                label={t('integration.matchType')}
                data={['all', 'labels', 'regex']}
                value={route.match_type}
                onChange={(value) => patch(index, { match_type: (value ?? 'all') as RouteMatchType })}
                allowDeselect={false}
                w={140}
              />
              <ReferenceSelect
                label={t('integration.chain')}
                placeholder={t('common.none')}
                clearable
                searchable
                resource="escalation-chains"
                value={route.escalation_chain_id}
                onChange={(value) => patch(index, { escalation_chain_id: value })}
                w={240}
              />
              <Radio
                label={t('integration.defaultRoute')}
                checked={route.is_default}
                onChange={() => setDefault(index)}
              />
              <ActionIcon
                color="red"
                variant="subtle"
                ml="auto"
                onClick={() => setRoutes(routes.filter((_, i) => i !== index))}
                aria-label={t('integration.removeRoute')}
              >
                <IconTrash size={16} />
              </ActionIcon>
            </Group>

            {route.match_type === 'labels' && (
              <LabelsEditor
                labels={route.labels ?? {}}
                onChange={(labels) => patch(index, { labels })}
              />
            )}
            {route.match_type === 'regex' && (
              <TextInput
                classNames={{ input: 'nxs-code-input' }}
                label={t('integration.pattern')}
                description={t('integration.patternDescription')}
                value={route.pattern}
                onChange={(event) => patch(index, { pattern: event.currentTarget.value })}
              />
            )}
          </Stack>
        </Card>
      ))}
    </Stack>
  );
}

function LabelsEditor({
  labels,
  onChange,
}: {
  labels: Record<string, string>;
  onChange: (labels: Record<string, string>) => void;
}) {
  const { t } = useI18n();
  const entries = Object.entries(labels);
  const setEntry = (index: number, key: string, value: string) => {
    const next = entries.map((entry, i) => (i === index ? [key, value] : entry));
    onChange(Object.fromEntries(next));
  };

  return (
    <Stack gap="xs">
      <Group justify="space-between">
        <Text size="sm" fw={500}>
          {t('integration.labelsToMatch')}
        </Text>
        <Button
          size="compact-sm"
          variant="light"
          leftSection={<IconPlus size={14} />}
          onClick={() => onChange({ ...labels, '': '' })}
        >
          {t('integration.addLabel')}
        </Button>
      </Group>
      {entries.length === 0 && (
        <Text size="xs" c="dimmed">
          {t('integration.labelsRequired')}
        </Text>
      )}
      {entries.map(([key, value], index) => (
        <Group key={index} gap="xs" wrap="nowrap">
          <TextInput
            placeholder={t('integration.label')}
            value={key}
            onChange={(event) => setEntry(index, event.currentTarget.value, value)}
            w={220}
          />
          <TextInput
            placeholder={t('integration.value')}
            value={value}
            onChange={(event) => setEntry(index, key, event.currentTarget.value)}
            style={{ flex: 1 }}
          />
          <ActionIcon
            color="red"
            variant="subtle"
            onClick={() => onChange(Object.fromEntries(entries.filter((_, i) => i !== index)))}
            aria-label={t('integration.removeLabel')}
          >
            <IconTrash size={16} />
          </ActionIcon>
        </Group>
      ))}
    </Stack>
  );
}

function PolicyTab({ integration }: { integration: Integration }) {
  const update = useUpdate('integrations');

  const [policy, setPolicy] = useState<NotificationPolicy>(
    integration.notification_policy ?? {
      channels: [],
      batch_timeout_seconds: 0,
      batch_deadline_seconds: 0,
      emergency_user_id: null,
      epic_user_id: null,
      epic_threshold_count: 0,
      epic_threshold_seconds: 0,
    },
  );
  const { t } = useI18n();
  const canEdit = useTeamPermission('edit').forTeam(integration.team_id);
  const channelLabel = useChannelLabel();

  useEffect(() => {
    if (integration.notification_policy) setPolicy(integration.notification_policy);
  }, [integration]);



  return (
    <Paper withBorder p="lg">
      <Stack>
        <MultiSelect
          label={t('integration.deliveryChannels')}
          description={t('integration.deliveryChannelsDescription')}
          data={NOTIFICATION_TARGET_TYPES.map((value) => ({ value, label: channelLabel(value) }))}
          value={policy.channels ?? []}
          onChange={(value) =>
            setPolicy({ ...policy, channels: value as NotificationTargetType[] })
          }
        />
        <SimpleGrid className="nxs-field-grid" type="container" cols={{ base: 1, '32rem': 2 }}>
          <NumberInput
            label={t('integration.batchTimeout')}
            description={t('integration.batchDisabled')}
            min={0}
            value={policy.batch_timeout_seconds}
            onChange={(value) => setPolicy({ ...policy, batch_timeout_seconds: Number(value) || 0 })}
          />
          <NumberInput
            label={t('integration.batchDeadline')}
            min={0}
            value={policy.batch_deadline_seconds}
            onChange={(value) =>
              setPolicy({ ...policy, batch_deadline_seconds: Number(value) || 0 })
            }
          />
          <ReferenceSelect
            label={t('integration.emergencyUser')}
            placeholder={t('common.none')}
            clearable
            searchable
            resource="users"
            value={policy.emergency_user_id}
            onChange={(value) => setPolicy({ ...policy, emergency_user_id: value })}
          />
          <ReferenceSelect
            label={t('integration.epicUser')}
            placeholder={t('common.none')}
            clearable
            searchable
            resource="users"
            value={policy.epic_user_id}
            onChange={(value) => setPolicy({ ...policy, epic_user_id: value })}
          />
          <NumberInput
            label={t('integration.epicCount')}
            min={0}
            value={policy.epic_threshold_count}
            onChange={(value) => setPolicy({ ...policy, epic_threshold_count: Number(value) || 0 })}
          />
          <NumberInput
            label={t('integration.epicSeconds')}
            min={0}
            value={policy.epic_threshold_seconds}
            onChange={(value) =>
              setPolicy({ ...policy, epic_threshold_seconds: Number(value) || 0 })
            }
          />
        </SimpleGrid>
        <Group justify="flex-end">
          <Button
            leftSection={<IconDeviceFloppy size={16} />}
            loading={update.isPending}
            disabled={!canEdit || Boolean(integration.provisioned_by)}
            onClick={() =>
              update.mutate({ id: integration.id, body: { notification_policy: policy } })
            }
          >
            {t('integration.savePolicy')}
          </Button>
        </Group>
      </Stack>
    </Paper>
  );
}

function TemplatesTab({ integration }: { integration: Integration }) {
  const update = useUpdate('integrations');
  const [templates, setTemplates] = useState<Record<string, string>>(integration.templates ?? {});
  const { t } = useI18n();
  const canEdit = useTeamPermission('edit').forTeam(integration.team_id);

  useEffect(() => setTemplates(integration.templates ?? {}), [integration]);

  const entries = Object.entries(templates);
  const rename = (index: number, name: string) =>
    setTemplates(
      Object.fromEntries(entries.map((entry, i) => (i === index ? [name, entry[1]] : entry))),
    );

  return (
    <Paper withBorder p="lg">
      <Stack>
        <Group justify="space-between">
          <Text size="sm" c="dimmed">
            {t('integration.templatesHelp')}
          </Text>
          <Button
            variant="light"
            leftSection={<IconPlus size={16} />}
            onClick={() => setTemplates({ ...templates, '': '' })}
          >
            {t('integration.addTemplate')}
          </Button>
        </Group>
        {entries.length === 0 && (
          <Text size="sm" c="dimmed">
            {t('integration.noTemplates')}
          </Text>
        )}
        {entries.map(([name, body], index) => (
          <Card withBorder key={index} p="md">
            <Stack gap="xs">
              <Group>
                <TextInput
                  placeholder={t('integration.templateChannel')}
                  value={name}
                  onChange={(event) => rename(index, event.currentTarget.value)}
                  w={260}
                />
                <ActionIcon
                  color="red"
                  variant="subtle"
                  ml="auto"
                  onClick={() =>
                    setTemplates(Object.fromEntries(entries.filter((_, i) => i !== index)))
                  }
                  aria-label={t('integration.removeTemplate')}
                >
                  <IconTrash size={16} />
                </ActionIcon>
              </Group>
              <Textarea
                autosize
                minRows={3}
                classNames={{ input: 'nxs-code-input' }}
                value={body}
                onChange={(event) =>
                  setTemplates({ ...templates, [name]: event.currentTarget.value })
                }
              />
            </Stack>
          </Card>
        ))}
        <Group justify="flex-end">
          <Button
            leftSection={<IconDeviceFloppy size={16} />}
            loading={update.isPending}
            disabled={!canEdit || Boolean(integration.provisioned_by)}
            onClick={() => update.mutate({ id: integration.id, body: { templates } })}
          >
            {t('integration.saveTemplates')}
          </Button>
        </Group>
      </Stack>
    </Paper>
  );
}

const SAMPLE_PAYLOAD = JSON.stringify(
  {
    title: 'Disk almost full',
    severity: 'critical',
    labels: { alertname: 'DiskFull', service: 'api' },
  },
  null,
  2,
);

function DebugTab({ integration }: { integration: Integration }) {
  const { t } = useI18n();
  const canAdmin = useCan('admin');
  const debug = useDebugRoute();
  const [payload, setPayload] = useState(SAMPLE_PAYLOAD);
  const [parseError, setParseError] = useState<string | null>(null);

  const run = () => {
    if (!canAdmin) return;
    try {
      const parsed = JSON.parse(payload);
      setParseError(null);
      debug.mutate({ key: integration.key, payload: parsed });
    } catch (error) {
      setParseError(error instanceof Error ? error.message : String(error));
    }
  };

  return (
    <Stack gap="md">
      <Paper withBorder p="lg">
        <Stack>
          <Text size="sm" c="dimmed">
            {t('integration.debugHelp')}
          </Text>
          <JsonInput
            classNames={{ input: 'nxs-code-input' }}
            label={t('integration.payload')}
            autosize
            minRows={10}
            formatOnBlur
            value={payload}
            onChange={setPayload}
            error={parseError}
          />
          <Group justify="flex-end">
            <Button onClick={run} disabled={!canAdmin} loading={debug.isPending}>
              {t('integration.evaluate')}
            </Button>
          </Group>
        </Stack>
      </Paper>
      {canAdmin && <RouteComparison key={integration.id} id={integration.id} payload={payload} />}
      {debug.data && (
        <Paper withBorder p="lg">
          <Title order={5} mb="sm">
            {t('integration.result')}
          </Title>
          <JsonBlock value={debug.data} />
        </Paper>
      )}
    </Stack>
  );
}

function RouteComparison({ id, payload }: { id: string; payload: string }) {
  const { t } = useI18n();
  const simulation = useRouteSimulation(id);
  const [start, setStart] = useState(() => new Date().toISOString().slice(0, 16));
  const [end, setEnd] = useState('');
  const [chain, setChain] = useState<string | null>(null);
  const [failFirst, setFailFirst] = useState(false);
  const [training, setTraining] = useState(false);
  const [coord, setCoord] = useState<string | null>(null);
  const [executor, setExecutor] = useState<string | null>(null);
  const [coordAck, setCoordAck] = useState('');
  const [executorAck, setExecutorAck] = useState('');
  const [stop, setStop] = useState('');
  const [onlyChanges, setOnlyChanges] = useState(false);
  const [invalid, setInvalid] = useState(false);
  const [submitted, setSubmitted] = useState('');
  const inputs = JSON.stringify([payload, start, end, chain, failFirst, training, coord, executor, coordAck, executorAck, stop]);
  const result = submitted === inputs ? simulation.data : undefined;

  function compare() {
    try {
      const event = JSON.parse(payload);
      if (!event || Array.isArray(event) || typeof event !== 'object' || !start) {
        setInvalid(true);
        return;
      }
      setInvalid(false);
      setSubmitted(inputs);
      simulation.mutate({
        at: new Date(start + 'Z').toISOString(),
        until: !training && end ? new Date(end + 'Z').toISOString() : undefined,
        event,
        candidate_chain_id: training ? undefined : chain || undefined,
        fail_first: !training && failFirst,
        training: training ? {
          confirm: true,
          coordinator: coord || '',
          executor: executor || '',
          coordinator_ack_at: coordAck ? new Date(coordAck + 'Z').toISOString() : undefined,
          executor_ack_at: executorAck ? new Date(executorAck + 'Z').toISOString() : undefined,
          stop_at: stop ? new Date(stop + 'Z').toISOString() : undefined,
        } : undefined,
      });
    } catch {
      setInvalid(true);
    }
  }

  return (
    <Paper withBorder p="lg">
      <Stack>
        <Title order={5}>{t('simulation.heading')}</Title>
        <Text size="sm">{t('simulation.hint')}</Text>
        <SimpleGrid cols={{ base: 1, md: 3 }}>
          <TextInput type="datetime-local" label={t('simulation.start')} value={start}
            onChange={(e) => setStart(e.currentTarget.value)} />
          {!training && <>
          <TextInput type="datetime-local" label={t('simulation.end')} value={end}
            onChange={(e) => setEnd(e.currentTarget.value)} />
          <ReferenceSelect resource="escalation-chains" label={t('simulation.alternative')}
            clearable searchable value={chain} onChange={setChain} />
          </>}
          {training && <>
            <ReferenceSelect resource="users" label={t('simulation.coord')} value={coord} onChange={setCoord} searchable />
            <ReferenceSelect resource="users" label={t('simulation.executor')} value={executor} onChange={setExecutor} searchable />
            <TextInput type="datetime-local" label={t('simulation.coordAck')} value={coordAck} onChange={(e) => setCoordAck(e.currentTarget.value)} />
            <TextInput type="datetime-local" label={t('simulation.executorAck')} value={executorAck} onChange={(e) => setExecutorAck(e.currentTarget.value)} />
            <TextInput type="datetime-local" label={t('simulation.stop')} value={stop} onChange={(e) => setStop(e.currentTarget.value)} />
          </>}
        </SimpleGrid>
        <Checkbox label={t('simulation.training')} checked={training} onChange={(e) => {
          setTraining(e.currentTarget.checked);
          setOnlyChanges(false);
        }} />
        {!training && <Checkbox label={t('simulation.fail')} checked={failFirst} onChange={(e) => setFailFirst(e.currentTarget.checked)} />}
        <Group>
          <Button disabled={training && (!coord || !executor || coord === executor)} loading={simulation.isPending} onClick={compare}>
            {training ? t('simulation.drill') : t('simulation.run')}
          </Button>
          {!training && (chain || failFirst) && <Checkbox label={t('simulation.differences')} checked={onlyChanges}
            onChange={(e) => setOnlyChanges(e.currentTarget.checked)} />}
        </Group>
        {invalid && <Text role="alert">{t('simulation.invalid')}</Text>}
        {simulation.error && submitted === inputs && <Text role="alert">{simulation.error.message}</Text>}
        {result && (
          <>
            <Text size="sm">{[result.route_reason, result.route_id, result.chain_id].filter(Boolean).join(' · ')}</Text>
            {!training && (['current', 'candidate'] as const).map((side) => {
              const traces = result.samples.flatMap((sample) => sample[side] ? [sample[side]] : []);
              if (!traces.length) return null;
              const planned = traces.filter((events) => events.some((event) =>
                ['channel_selected', 'policy_fallback'].includes(event.code))).length;
              const gaps = traces.filter((events) => events.some((event) =>
                ['unknown_user', 'channel_no_target', 'policy_step_no_target'].includes(event.code))).length;
              return (
                <Group key={side} gap="sm">
                  <Text size="sm" fw={600}>{t(`simulation.${side}`)}</Text>
                  <Text size="sm">{t('simulation.planned', { count: planned, total: traces.length })}</Text>
                  {gaps > 0 && <Text size="sm" c="orange">{t('simulation.gaps', { count: gaps })}</Text>}
                </Group>
              );
            })}
            <details><summary>{t('simulation.versions')}</summary><JsonBlock value={result.versions} /></details>
            {onlyChanges && (chain || failFirst) && !result.samples.some((s) => s.changed) && <Text>{t('simulation.same')}</Text>}
            {result.samples.filter((s) => !onlyChanges || !s.candidate || s.changed).map((sample) => (
              <details key={sample.at} open={result.samples.length === 1}>
                <summary>{sample.at} {sample.candidate && (sample.changed ? t('simulation.changed') : t('simulation.same'))}</summary>
                <SimpleGrid cols={{ base: 1, md: sample.candidate ? 2 : 1 }}>
                  {(['current', 'candidate'] as const).map((side) => sample[side] && (
                    <div key={side}>
                      <Text fw={600}>{t(`simulation.${side}`)}</Text>
                      <ol>
                        {sample[side].map((event, index) => (
                          <li key={index}>
                            <Text size="sm" style={{ overflowWrap: 'anywhere' }}
                              fw={sample.changed && JSON.stringify(event) !== JSON.stringify(sample[side === 'current' ? 'candidate' : 'current']?.[index]) ? 700 : 400}>
                              {[event.at, event.due, event.step, event.code, event.schedule_id, event.role, event.user_id, event.channel].filter(Boolean).join(' · ')}
                            </Text>
                          </li>
                        ))}
                      </ol>
                    </div>
                  ))}
                </SimpleGrid>
              </details>
            ))}
          </>
        )}
      </Stack>
    </Paper>
  );
}

import {
  Alert,
  Anchor,
  Badge,
  Button,
  Group,
  Paper,
  SimpleGrid,
  Stack,
  Table,
  Text,
  Title,
} from '@mantine/core';
import { IconArrowRight, IconUserCheck } from '@tabler/icons-react';
import { Link } from 'react-router';
import { useOverview, useReferences, referenceIds } from '../api/hooks';
import {
  Labels,
  PageHeader,
  QueryState,
  RelativeTime,
  SeverityBadge,
  StatusBadge,
} from '../components/common';
import { StatTile } from '../components/StatTile';
import { useI18n } from '../i18n/I18nProvider';
import { EMPTY_VALUE } from '../i18n/format';

export function HomePage() {
  const { t } = useI18n();
  const overview = useOverview();
  const open = { ...overview, data: overview.data?.open };
  const acknowledged = { ...overview, data: overview.data?.acknowledged };
  const failed = { ...overview, data: overview.data?.failed };
  const retrying = { ...overview, data: overview.data?.retrying };
  const integrations = { ...overview, data: overview.data?.integrations.items };
  const onCall = { ...overview, data: overview.data?.on_call };
  const groupIntegrations = useReferences('integrations', referenceIds(open.data, ['integration_id']));

  const onCallEntries = onCall.data?.items ?? [];
  const integrationName = new Map([...(integrations.data ?? []), ...(groupIntegrations.data ?? [])].map((i) => [i.id, i.name]));

  return (
    <>
      <PageHeader
        title={t('home.title')}
        description={t('home.description')}
        actions={
          <Button
            component={Link}
            to="/alert-groups"
            rightSection={<IconArrowRight size={16} />}
            variant="light"
          >
            {t('home.allGroups')}
          </Button>
        }
      />

      {overview.isError && <Alert color="red" mb="md" title={t('common.loadFailed')}>
        {overview.data ? t('overview.stale') : t('overview.unavailable')}
        <Button variant="subtle" size="xs" ml="sm" loading={overview.isFetching} onClick={() => void overview.refetch()}>{t('overview.retry')}</Button>
      </Alert>}
      <SimpleGrid type="container" cols={{ base: 1, '20rem': 2, '46rem': 4 }} mb="lg">
        <StatTile
          label={t('home.openTile')}
          value={open.data?.total}
          color="red"
          loading={open.isPending}
          hint={t('home.openHint')}
        />
        <StatTile
          label={t('home.acknowledgedTile')}
          value={acknowledged.data?.total}
          color="yellow"
          loading={acknowledged.isPending}
        />
        <StatTile
          label={t('home.retryingTile')}
          value={retrying.data?.total}
          color="orange"
          loading={retrying.isPending}
          hint={t('home.retryingHint')}
        />
        <StatTile
          label={t('home.failedTile')}
          value={failed.data?.total}
          color="red"
          loading={failed.isPending}
          hint={t('home.failedHint')}
        />
      </SimpleGrid>

      <SimpleGrid cols={{ base: 1, lg: 3 }} spacing="lg">
        <Paper withBorder p="lg" className="nxs-overview-incidents">
          <Group justify="space-between" mb="md">
            <Title order={5}>{t('home.openGroups')}</Title>
            <Anchor component={Link} to="/alert-groups" size="sm">
              {t('common.viewAll')}
            </Anchor>
          </Group>
          <QueryState
            query={{ ...open, isError: open.isError && !open.data }}
            isEmpty={(data) => data.items.length === 0}
            emptyLabel={t('home.nothingFiring')}
          >
            {(data) => (
              <div className="nxs-overview-table">
                <Table highlightOnHover verticalSpacing="sm">
                  <Table.Thead>
                    <Table.Tr>
                      <Table.Th>{t('common.title')}</Table.Th>
                      <Table.Th w={110}>{t('common.severity')}</Table.Th>
                      <Table.Th w={150}>{t('common.integration')}</Table.Th>
                      <Table.Th w={130}>{t('home.lastAlert')}</Table.Th>
                    </Table.Tr>
                  </Table.Thead>
                  <Table.Tbody>
                    {data.items.map((group) => (
                      <Table.Tr key={group.id}>
                        <Table.Td data-label={t('common.title')}>
                          <Stack gap={4}>
                            <Anchor
                              component={Link}
                              to={`/alert-groups/${group.id}`}
                              size="sm"
                              fw={500}
                            >
                              {group.title || group.dedupe_key || group.id}
                            </Anchor>
                            <Labels labels={group.labels} />
                          </Stack>
                        </Table.Td>
                        <Table.Td data-label={t('common.severity')}>
                          <SeverityBadge severity={group.severity} />
                        </Table.Td>
                        <Table.Td data-label={t('common.integration')}>
                          <Text size="sm">
                            {/* A directly-paged group belongs to no integration. */}
                            {group.integration_id
                              ? (integrationName.get(group.integration_id) ?? group.integration_id)
                              : EMPTY_VALUE}
                          </Text>
                        </Table.Td>
                        <Table.Td data-label={t('home.lastAlert')}>
                          <RelativeTime value={group.last_received_at ?? group.created_at} />
                        </Table.Td>
                      </Table.Tr>
                    ))}
                  </Table.Tbody>
                </Table>
              </div>
            )}
          </QueryState>
        </Paper>

        <Stack gap="lg" className="nxs-wrap-content">
          <Paper withBorder p="lg">
            <Group justify="space-between" mb="md">
              <Title order={5}>{t('home.onCallNow')}</Title>
              <Anchor component={Link} to="/schedules" size="sm">
                {t('nav.schedules')}
              </Anchor>
            </Group>
            {onCall.isPending ? (
              <Text size="sm" c="dimmed">
                {t('common.resolving')}
              </Text>
            ) : onCall.isError && !onCall.data ? (
              <Text size="sm" c="red">
                {t('schedule.onCallUnavailable')}
              </Text>
            ) : onCallEntries.length === 0 ? (
              <Text size="sm" c="dimmed">
                {t('home.nobodyOnCall')}
              </Text>
            ) : (
              <Group gap={8}>
                {onCallEntries.map((entry) => (
                  <Badge
                    key={`${entry.schedule_id}:${entry.user_id}`}
                    variant="light"
                    color={entry.exists ? undefined : 'red'}
                    leftSection={<IconUserCheck size={12} />}
                    title={t('home.onCallTooltip', {
                      schedule: entry.schedule_name,
                      source: entry.source,
                    })}
                  >
                    {entry.exists ? entry.name : t('home.onCallRemoved', { name: entry.name })}
                  </Badge>
                ))}
              </Group>
            )}
          </Paper>

          <Paper withBorder p="lg">
            <Group justify="space-between" mb="md">
              <Title order={5}>{t('nav.integrations')}</Title>
              <Anchor component={Link} to="/integrations" size="sm">
                {t('common.manage')}
              </Anchor>
            </Group>
            {integrations.isPending ? <Text size="sm" c="dimmed">{t('common.loading')}</Text> : integrations.isError && !integrations.data ? <Text size="sm" c="red">{t('common.loadFailed')}</Text> : (integrations.data ?? []).length === 0 ? (
              <Text size="sm" c="dimmed">
                {t('home.noIntegrations')}
              </Text>
            ) : (
              <Stack gap={8}>
                {(integrations.data ?? []).slice(0, 8).map((integration) => (
                  <Group key={integration.id} justify="space-between">
                    <Anchor component={Link} to={`/integrations/${integration.id}`} size="sm">
                      {integration.name}
                    </Anchor>
                    <StatusBadge status={integration.type} />
                  </Group>
                ))}
              </Stack>
            )}
          </Paper>
        </Stack>
      </SimpleGrid>
    </>
  );
}

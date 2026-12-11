import { useReferences, referenceIds } from '../api/hooks';
import { ReferenceMultiSelect } from '../components/ReferenceSelect';
import { useState } from 'react';
import {
  ActionIcon,
  Avatar,
  Button,
  Group,
  Modal,
  Paper,
  Stack,
  Select,
  Table,
  Text,
  TextInput,
  Tooltip,
} from '@mantine/core';
import { IconEye, IconPencil, IconUsersPlus } from '@tabler/icons-react';
import { useCreate, useDelete, useUpdate } from '../api/hooks';
import type { Team } from '../api/types';
import { ConfirmDeleteButton, PageHeader, ProvisionedBadge, ProvisionedNotice, QueryState } from '../components/common';
import { ListPager, ListSearch, useReferencePage } from '../components/PagedList';
import { EMPTY_VALUE } from '../i18n/format';
import { RoleNotice, useTeamPermission, useCan } from '../auth/permissions';
import { useI18n } from '../i18n/I18nProvider';

export function TeamsPage() {
  const { t } = useI18n();
  const canEdit = useCan('edit');
  const edit = useTeamPermission('edit');
  const teams = useReferencePage('teams');
  const rows = teams.rows;
  const users = useReferences('users', referenceIds(teams.data, ['member_ids']));
  const remove = useDelete('teams');
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const selected = rows.items.find((team) => team.id === selectedId);
  const canEditTeam = (team: Team) => edit.forTeam(team.id) && !team.provisioned_by;
  const [creating, setCreating] = useState(false);

  const userName = new Map((users.data ?? []).map((user) => [user.id, user.name]));

  return (
    <>
      <PageHeader
        title={t('teams.title')}
        description={t('teams.description')}
        actions={
          <Button leftSection={<IconUsersPlus size={16} />} disabled={!canEdit} onClick={() => setCreating(true)}>
            {t('teams.add')}
          </Button>
        }
      />
      {!edit.any && <RoleNotice need="edit" />}

      <Paper withBorder>
        <ListSearch list={rows} />
        <QueryState
          query={teams}
          isEmpty={(data) => data.items.length === 0}
          emptyLabel={t('teams.empty')}
        >
          {() => (
            <Table.ScrollContainer type="native" minWidth={440}>
              <Table highlightOnHover verticalSpacing="sm">
                <Table.Thead>
                  <Table.Tr>
                    <Table.Th>{t('common.name')}</Table.Th>
                    <Table.Th>{t('teams.members')}</Table.Th>
                    <Table.Th>{t('teams.teamlead')}</Table.Th>
                    <Table.Th w={90} />
                  </Table.Tr>
                </Table.Thead>
                <Table.Tbody>
                  {rows.items.map((team) => (
                    <Table.Tr key={team.id}>
                      <Table.Td>
                        <Group gap={8}>
                          <Text size="sm" fw={500}>
                            {team.name}
                          </Text>
                          <ProvisionedBadge by={team.provisioned_by} />
                        </Group>
                      </Table.Td>
                      <Table.Td>
                        <Group gap={8}>
                          {(team.member_ids ?? []).length === 0 && <Text c="dimmed">{EMPTY_VALUE}</Text>}
                          {(team.member_ids ?? []).map((memberId) => (
                            <Tooltip key={memberId} label={userName.get(memberId) ?? memberId} withArrow>
                              <Avatar size="sm" radius="xl" color="blue">
                                {(userName.get(memberId) ?? '?').slice(0, 2).toUpperCase()}
                              </Avatar>
                            </Tooltip>
                          ))}
                        </Group>
                      </Table.Td>
                      <Table.Td>{team.teamlead_id ? userName.get(team.teamlead_id) ?? team.teamlead_id : EMPTY_VALUE}</Table.Td>
                      <Table.Td>
                        <Group gap={4} wrap="nowrap">
                          <ActionIcon
                            variant="subtle"
                            onClick={() => setSelectedId(team.id)}
                            aria-label={t(canEditTeam(team) ? 'teams.edit' : 'teams.view', { name: team.name })}
                          >
                            {canEditTeam(team) ? <IconPencil size={16} /> : <IconEye size={16} />}
                          </ActionIcon>
                          <ConfirmDeleteButton
                            label={team.name}
                            loading={remove.isPending}
                            disabled={!canEdit || Boolean(team.provisioned_by)}
                            disabledReason={t('common.provisionedHint', { tool: team.provisioned_by ?? '' })}
                            onConfirm={() => remove.mutate(team.id)}
                          />
                        </Group>
                      </Table.Td>
                    </Table.Tr>
                  ))}
                </Table.Tbody>
              </Table>
            </Table.ScrollContainer>
          )}
        </QueryState>
        <ListPager list={rows} />
      </Paper>

      <TeamModal opened={creating} onClose={() => setCreating(false)} />
      {selected && (canEditTeam(selected) ? (
        <TeamModal opened team={selected} onClose={() => setSelectedId(null)} />
      ) : (
        <Modal opened onClose={() => setSelectedId(null)} title={t('teams.view', { name: selected.name })} centered>
          <ProvisionedNotice by={selected.provisioned_by} />
          <Stack>
            <Stack gap={4}>
              <Text size="sm" c="dimmed">{t('common.name')}</Text>
              <Text>{selected.name}</Text>
            </Stack>
            <Stack gap={4}>
              <Text size="sm" c="dimmed">{t('teams.members')}</Text>
              {(selected.member_ids ?? []).map((id) => <Text key={id}>{userName.get(id) ?? id}</Text>)}
              {!selected.member_ids?.length && <Text>{EMPTY_VALUE}</Text>}
            </Stack>
            <Button variant="default" ml="auto" onClick={() => setSelectedId(null)}>{t('common.close')}</Button>
          </Stack>
        </Modal>
      ))}
    </>
  );
}

function TeamModal({
  opened,
  team,
  onClose,
}: {
  opened: boolean;
  team?: Team | null;
  onClose: () => void;
}) {

  const create = useCreate('teams');
  const update = useUpdate('teams');
  const { t } = useI18n();

  const [name, setName] = useState(team?.name ?? '');
  const [memberIds, setMemberIds] = useState<string[]>(team?.member_ids ?? []);
  const canAssign = useCan('admin');
  const [lead, setLead] = useState<string | null>(team?.teamlead_id ?? null);
  const members = useReferences('users', memberIds);
  const [key, setKey] = useState(team?.id ?? 'new');

  if (opened && (team?.id ?? 'new') !== key) {
    setKey(team?.id ?? 'new');
    setName(team?.name ?? '');
    setMemberIds(team?.member_ids ?? []);
    setLead(team?.teamlead_id ?? null);
  }

  const submit = () => {
    const body = { name, member_ids: memberIds, ...(canAssign ? { teamlead_id: lead && memberIds.includes(lead) ? lead : '' } : {}) };
    const options = { onSuccess: onClose };
    if (team) update.mutate({ id: team.id, body }, options);
    else create.mutate(body, options);
  };

  return (
    <Modal
      opened={opened}
      onClose={onClose}
      title={team ? t('teams.edit', { name: team.name }) : t('teams.add')}
      centered
    >
      <Stack>
        <TextInput
          label={t('common.name')}
          required
          value={name}
          onChange={(event) => setName(event.currentTarget.value)}
        />
        <ReferenceMultiSelect
          label={t('teams.members')}
          searchable
          resource="users"
          value={memberIds}
          onChange={setMemberIds}
        />
        <Select label={t('teams.teamlead')} clearable searchable disabled={!canAssign}
          data={memberIds.map(id => ({value: id, label: members.data?.find(user => user.id === id)?.name ?? id}))}
          value={lead && memberIds.includes(lead) ? lead : null} onChange={setLead} />
        <Group justify="flex-end" gap="xs">
          <Button variant="default" onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button
            onClick={submit}
            loading={create.isPending || update.isPending}
            disabled={!name.trim()}
          >
            {team ? t('common.save') : t('common.create')}
          </Button>
        </Group>
      </Stack>
    </Modal>
  );
}

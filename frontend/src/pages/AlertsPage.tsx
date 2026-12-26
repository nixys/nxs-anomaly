import { AlertTimeZone, useAlertTimeZone } from '../components/AlertTimeZone';
import {Handover} from './Handover';
import { useReferences, referenceIds } from '../api/hooks';
import { ReferenceSelect } from '../components/ReferenceSelect';
import { api } from '../api/client';
import type { Alert, Page } from '../api/types';
import { csvRow, downloadCSV } from '../ui/csv';
import { toIso, toLocalInput } from './schedule-utils';
import { useMemo, useState } from 'react';
import {
  Anchor,
  Button,
  Modal,
  TextInput,
  Group,
  Pagination,
  Paper,
  Select,
  Stack,
  Table,
  Text,
} from '@mantine/core';
import { Link } from 'react-router';
import { useList } from '../api/hooks';
import {
  AbsoluteTime,
  Labels,
  MonoId,
  PageHeader,
  QueryState,
  SeverityBadge,
  SortControl,
  StatusBadge,
} from '../components/common';
import { useI18n } from '../i18n/I18nProvider';
import { useListParams } from '../ui/useListParams';
import { useSeverityLabel, useStatusLabel } from '../i18n/domain';
import { EMPTY_VALUE } from '../i18n/format';
import type { StringKey } from '../i18n/I18nProvider';
import { pageTotalLabel } from '../api/pageTotal';

const PAGE_SIZE = 50;

/** Columns an alert listing may be ordered by — typed columns on the table. */
const SORT_OPTIONS: Array<{ value: string; labelKey: StringKey }> = [
  { value: 'received_at', labelKey: 'sort.receivedAt' },
  { value: 'severity', labelKey: 'sort.severity' },
];

export function AlertsPage() {
  const { formats, picker } = useAlertTimeZone();
  const { t, plural } = useI18n();
  const statusLabel = useStatusLabel();
  const severityLabel = useSeverityLabel();
  // Same rule as the incident queue: the filtered list is a link, not a state
  // that dies with the tab.
  const { get, patch, page, filtered } = useListParams();
  const status = get('status');
  const severity = get('severity');
  const integrationId = get('integration');
  const sort = { field: get('sort') ?? 'received_at', desc: (get('order') ?? 'desc') !== 'asc' };

  const { locale } = useI18n();
  const ru = locale === 'ru-RU';
  const [key, setKey] = useState(get('label') ?? get('group_by') ?? 'project');
  const [value, setValue] = useState(get('value') ?? '');
  const [hours, setHours] = useState(get('hours') ?? '12');
  const labelFilters = {label:get('label') ?? undefined, value:get('value') ?? undefined};
  const alerts = useList('alerts', {
    ...labelFilters,
    hours: get('from') || get('to') ? undefined : get('hours') ?? undefined,
    from:get('from') ?? undefined, to:get('to') ?? undefined, group_by:get('group_by') ?? undefined,
    limit: PAGE_SIZE,
    offset: (page - 1) * PAGE_SIZE,
    status: status ?? undefined,
    severity: severity ?? undefined,
    integration_id: integrationId ?? undefined,
    sort: sort.field,
    order: sort.desc ? 'desc' : 'asc',
  });

  const integrations = useReferences('integrations', referenceIds(alerts.data, ['integration_id']));

  const integrationName = useMemo(() => {
    const map = new Map<string, string>();
    for (const integration of integrations.data ?? []) map.set(integration.id, integration.name);
    return map;
  }, [integrations.data]);

  const total = alerts.data?.total ?? 0;

  // Select options carry the wire value and a translated label: the filter is
  // sent to the API as `critical`, but nobody has to read it that way.
  const statusOptions = ['firing', 'resolved'].map((value) => ({
    value,
    label: statusLabel(value),
  }));
  const severityOptions = ['critical', 'error', 'warning', 'info', 'debug'].map((value) => ({
    value,
    label: severityLabel(value),
  }));

  return (
    <AlertTimeZone formats={formats}>
      <PageHeader
        title={t('alerts.title')}
        description={t('alerts.description')}
        actions={<>{picker}<Handover/><ShiftReport filters={{ status, severity, integration_id: integrationId, label:get("label"),value:get("value") }} /></>}
      />

      <Paper withBorder p="md" mb="md">
        <Group align="end" mb="sm">
          <TextInput label={ru?'Метка':'Label'} value={key} onChange={e=>setKey(e.currentTarget.value)} />
          <TextInput label={ru?'Значение (все, если пусто)':'Value (empty for all)'} value={value} onChange={e=>setValue(e.currentTarget.value)} />
          <Select label={ru?'Последние часы':'Last hours'} data={['1','6','12','24','48','168']} value={hours} onChange={v=>setHours(v??'12')} allowDeselect={false}/>
          <Button disabled={!key.trim() || !['1','6','12','24','48','168'].includes(hours)} onClick={()=>{
            patch({group_by:key.trim(),label:value?key.trim():null,value,hours,from:null,to:null});
          }}>{ru?'Сгруппировать':'Group by label'}</Button>
          {get('group_by') && <Button variant="subtle" onClick={()=>{setValue('');patch({group_by:null,label:null,value:null,hours:null,from:null,to:null})}}>{ru?'Снять группировку':'Clear grouping'}</Button>}
        </Group>
        {get('group_by') && <Text size="sm">{get('group_by')} · {get('from') ? <>{get('from')} — {get('to')}</> : <>{ru ? 'Последние часы' : 'Last hours'}: {get('hours')}</>} · Top 100</Text>}
        <Group gap="xs" mb="sm">
          {(alerts.data as {groups?:{value:string|null,count:number}[]}|undefined)?.groups?.map(g=><Button variant="light" size="xs" key={JSON.stringify(g.value)} disabled={!g.value} onClick={()=>{setKey(get('group_by')!);setValue(g.value??'');patch({label:get('group_by'),value:g.value})}}>{g.value??'∅'} · {g.count}</Button>)}
        </Group>
        <Group align="flex-end" gap="sm" wrap="wrap">
          <Select
            label={t('common.status')}
            placeholder={t('common.any')}
            clearable
            data={statusOptions}
            value={status}
            onChange={(value) => patch({ status: value })}
            w={160}
          />
          <Select
            label={t('common.severity')}
            placeholder={t('common.any')}
            clearable
            data={severityOptions}
            value={severity}
            onChange={(value) => patch({ severity: value })}
            w={160}
          />
          <ReferenceSelect
            label={t('common.integration')}
            placeholder={t('common.any')}
            clearable
            searchable
            resource="integrations"
            value={integrationId}
            onChange={(value) => patch({ integration: value })}
            w={220}
          />
          <SortControl
            options={SORT_OPTIONS}
            field={sort.field}
            desc={sort.desc}
            onChange={(next) => patch({ sort: next.field, order: next.desc ? 'desc' : 'asc' })}
          />
          <Text size="sm" c="dimmed" ml="auto">
            {pageTotalLabel(plural, 'alerts.total', alerts.data)}
          </Text>
        </Group>
      </Paper>

      <Paper withBorder>
        <QueryState
          query={alerts}
          isEmpty={(data) => data.items.length === 0}
          emptyLabel={filtered ? t('alerts.empty') : t('alerts.emptyUnfiltered')}
          skeleton={{ rows: 8 }}
        >
          {(data) => (
            <Table.ScrollContainer minWidth={1000}>
              <Table highlightOnHover verticalSpacing="sm">
                <Table.Thead>
                  <Table.Tr>
                    <Table.Th>{t('common.title')}</Table.Th>
                    <Table.Th w={110}>{t('common.status')}</Table.Th>
                    <Table.Th w={110}>{t('common.severity')}</Table.Th>
                    <Table.Th w={170}>{t('common.integration')}</Table.Th>
                    <Table.Th w={140}>{t('alerts.group')}</Table.Th>
                    <Table.Th w={180}>{t('common.received')}</Table.Th>
                  </Table.Tr>
                </Table.Thead>
                <Table.Tbody>
                  {data.items.map((alert) => (
                    <Table.Tr key={alert.id}>
                      <Table.Td>
                        <Stack gap={4}>
                          <Text size="sm" fw={500}>
                            {alert.title || alert.id}
                          </Text>
                          {alert.message && (
                            <Text size="xs" c="dimmed" lineClamp={2}>
                              {alert.message}
                            </Text>
                          )}
                          <Labels labels={alert.labels} />
                        </Stack>
                      </Table.Td>
                      <Table.Td>
                        <StatusBadge status={alert.status} />
                      </Table.Td>
                      <Table.Td>
                        <SeverityBadge severity={alert.severity} />
                      </Table.Td>
                      <Table.Td>
                        <Text size="sm">
                          {integrationName.get(alert.integration_id) ?? (
                            <MonoId id={alert.integration_id} />
                          )}
                        </Text>
                      </Table.Td>
                      <Table.Td>
                        {alert.alert_group_id ? (
                          <Anchor component={Link} to={`/alert-groups/${alert.alert_group_id}`} size="sm">
                            {t('common.open')}
                          </Anchor>
                        ) : (
                          <Text c="dimmed">{EMPTY_VALUE}</Text>
                        )}
                      </Table.Td>
                      <Table.Td>
                        <AbsoluteTime value={alert.received_at} />
                      </Table.Td>
                    </Table.Tr>
                  ))}
                </Table.Tbody>
              </Table>
            </Table.ScrollContainer>
          )}
        </QueryState>
      </Paper>

      {total > PAGE_SIZE && (
        <Group justify="center" mt="md">
          <Pagination
            value={page}
            onChange={(next) => patch({ page: String(next) }, { keepPage: true })}
            total={Math.ceil(total / PAGE_SIZE)}
          />
        </Group>
      )}
    </AlertTimeZone>
  );
}

function ShiftReport({ filters }: { filters: Record<string, string | null> }) {
  const { t, timeZone } = useI18n();
  const statusLabel = useStatusLabel();
  const severityLabel = useSeverityLabel();
  const [opened, setOpened] = useState(false);
  const [start, setStart] = useState('');
  const [end, setEnd] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const from = toIso(start, timeZone);
  const to = toIso(end, timeZone);
  const valid = Date.parse(from) < Date.parse(to);

  function open() {
    const now = Math.ceil(Date.now() / 60000) * 60000;
    setStart(toLocalInput(new Date(now - 12 * 3600000).toISOString(), timeZone));
    setEnd(toLocalInput(new Date(now).toISOString(), timeZone));
    setError('');
    setOpened(true);
  }

  async function download() {
    setBusy(true);
    setError('');
    try {
      const header = [
        t('common.received'),
        t('common.title'),
        t('common.status'),
        t('common.severity'),
        t('alerts.message'),
        t('common.source'),
        t('common.integration') + ' ID',
        t('alerts.group'),
        t('alerts.labels'),
        'ID',
        t('alerts.begin'),
        t('alerts.end'),
      ];
      const parts = ['\uFEFF' + csvRow(header)];
      // Counts can be estimates. Stop only when a page is short.
      for (let offset = 0; ;) {
        const page = await api.get<Page<Alert>>('/api/v1/alerts', {
          ...filters,
          from,
          to,
          limit: 1000,
          offset,
          sort: 'received_at',
          order: 'asc',
        });
        if (!offset && !page.items.length) {
          setError(t('alerts.empty'));
          return;
        }
        for (const a of page.items) {
          parts.push(
            '\r\n' +
              csvRow([
                a.received_at,
                a.title || '',
                statusLabel(a.status),
                severityLabel(a.severity),
                a.message || '',
                a.source || '',
                a.integration_id,
                a.alert_group_id ? window.location.origin + '/alert-groups/' + encodeURIComponent(a.alert_group_id) : '',
                JSON.stringify(a.labels ?? {}),
                a.id,
                from,
                to,
              ]),
          );
        }
        offset += page.items.length;
        if (page.items.length < page.limit) break;
      }
      downloadCSV('alerts-' + start.replace(':', '-') + '_' + end.replace(':', '-') + '.csv', parts);
      setOpened(false);
    } catch {
      setError(t('alerts.exportError'));
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      <Button variant="light" onClick={open}>
        {t('alerts.shift')}
      </Button>
      <Modal opened={opened} onClose={() => !busy && setOpened(false)} title={t('alerts.shift')}>
        <Stack>
          <Text size="sm">
            {t('alerts.hint')} · {timeZone}
          </Text>
          <TextInput
            type="datetime-local"
            label={t('alerts.begin')}
            disabled={busy}
            value={start}
            onChange={(e) => { setStart(e.currentTarget.value); setError(''); }}
          />
          <TextInput
            type="datetime-local"
            label={t('alerts.end')}
            disabled={busy}
            value={end}
            onChange={(e) => { setEnd(e.currentTarget.value); setError(''); }}
          />
          {(!valid || error) && (
            <Text role="alert" c="red">
              {valid ? error : t('alerts.invalidRange')}
            </Text>
          )}
          <Button loading={busy} disabled={!valid} onClick={download}>
            {t('impact.export')}
          </Button>
        </Stack>
      </Modal>
    </>
  );
}

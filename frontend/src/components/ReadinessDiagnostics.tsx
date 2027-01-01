import { Badge, Card, Group, SimpleGrid, Stack, Table, Text } from '@mantine/core';
import type { Readiness } from '../api/types';
import { useI18n } from '../i18n/I18nProvider';

export function ReadinessDiagnostics({ report }: { report: Readiness }) {
  const { t, locale } = useI18n();
  const ha = report.replication;
  const available = report.attempts_available;
  const number = new Intl.NumberFormat(locale, { maximumFractionDigits: 2 });
  const metric = (n?: number | null) => n == null ? '—' : number.format(n);
  const counters = available ? metric : () => '—';
  return (
    <Stack gap="md">
      <Card withBorder>
        <Text fw={600}>{t('readiness.replication')}</Text>
        {!ha ? <Text c="orange">{t('readiness.unavailable')}</Text> : (
          <>
            {!ha.full_visibility && <Text c="orange" size="sm">{t('readiness.partial')}</Text>}
            <SimpleGrid type="container" cols={{ base: 2, '42rem': 3 }} mt="sm">
              {([
                [t('readiness.connected'), ha.connected],
                [t('readiness.streaming'), ha.full_visibility ? ha.streaming : null],
                [t('readiness.synchronous'), ha.full_visibility ? ha.synchronous : null],
                [t('readiness.replayBytes'), ha.full_visibility ? ha.replay_bytes : null],
                [t('readiness.flushMS'), ha.full_visibility ? ha.flush_ms : null],
                [t('readiness.syncWaiters'), ha.full_visibility ? ha.sync_waiters : null],
              ] as const).map(([label, value]) => (
                <div key={label}>
                  <Text size="sm" c="dimmed">{label}</Text>
                  <Text fw={600}>{metric(value)}</Text>
                </div>
              ))}
            </SimpleGrid>
          </>
        )}
      </Card>
      <Card withBorder>
        <Text fw={600}>{t('readiness.delivery')}</Text>
        <Text size="sm" c="dimmed">{t('readiness.deliveryHint')}</Text>
        {!available && <Text c="orange" size="sm">{t('readiness.unavailable')}</Text>}
        <Table.ScrollContainer minWidth={900} mt="sm">
          <Table highlightOnHover>
            <Table.Thead>
              <Table.Tr>
                {(['channel', 'transport', 'delivered', 'failed', 'skipped', 'retries', 'success', 'p95'] as const)
                  .map((key) => <Table.Th key={key}>{t(`readiness.${key}`)}</Table.Th>)}
                <Table.Th>401/403</Table.Th>
                <Table.Th>429</Table.Th>
              </Table.Tr>
            </Table.Thead>
            <Table.Tbody>
              {report.channel_diagnostics?.map((row) => {
                const total = row.delivered + row.failed;
                const color = { configured: 'teal', per_target: 'gray', blocked: 'yellow', invalid_proxy: 'red', missing: 'gray' }[row.transport];
                return (
                  <Table.Tr key={row.channel}>
                    <Table.Td>{row.channel}</Table.Td>
                    <Table.Td>
                      <Group gap="xs">
                        <Badge color={color} variant="light">{t(`readiness.transport.${row.transport}`)}</Badge>
                      </Group>
                      {row.reason && <Text size="xs" c="dimmed" style={{ overflowWrap: 'anywhere' }}>{row.reason}</Text>}
                    </Table.Td>
                    <Table.Td>{counters(row.delivered)}</Table.Td>
                    <Table.Td c={available && row.failed ? 'red' : undefined}>{counters(row.failed)}</Table.Td>
                    <Table.Td>{counters(row.skipped)}</Table.Td>
                    <Table.Td>{counters(row.retries)}</Table.Td>
                    <Table.Td>{available && total ? metric(100 * row.delivered / total) + '%' : '—'}</Table.Td>
                    <Table.Td>{counters(row.p95_ms)}</Table.Td>
                    <Table.Td>{counters(row.denied)}</Table.Td>
                    <Table.Td>{counters(row.rate_limited)}</Table.Td>
                  </Table.Tr>
                );
              })}
            </Table.Tbody>
          </Table>
        </Table.ScrollContainer>
      </Card>
    </Stack>
  );
}

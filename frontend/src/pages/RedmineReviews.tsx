import { useState } from 'react';
import { Alert, Anchor, Button, Group, Paper, Stack, Text } from '@mantine/core';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Link } from 'react-router';
import { api } from '../api/client';
import type { paths } from '../api/schema';
import { AbsoluteTime } from '../components/common';
import { useI18n } from '../i18n/I18nProvider';
import { useStatusLabel } from '../i18n/domain';
import { useVisibleInterval } from '../ui/useVisibleInterval';

const endpoint = '/api/v1/redmine/reviews';
type Reviews = paths[typeof endpoint]['get']['responses'][200]['content']['application/json'];
const limit = 10;

export function RedmineReviews() {
  const { t } = useI18n();
  const statusLabel = useStatusLabel();
  const client = useQueryClient();
  const [offset, setOffset] = useState(0);
  const [open, setOpen] = useState(false);
  const reviews = useQuery({
    queryKey: ['redmine-reviews', offset],
    queryFn: ({ signal }) => api.get<Reviews>(endpoint, { offset, limit }, signal),
    refetchInterval: useVisibleInterval(15_000),
    enabled: open,
  });
  const queue = useMutation({
    mutationFn: (marker: string) => api.post(endpoint + '/' + encodeURIComponent(marker)),
    onSettled: () => client.invalidateQueries({ queryKey: ['redmine-reviews'] }),
  });
  return (
    <Paper withBorder p="md" mb="md">
      <details onToggle={(event) => setOpen(event.currentTarget.open)}>
        <summary style={{ cursor: 'pointer' }}>{t('redmine.reviews')}</summary>
        <Stack mt="sm" gap="sm">
          <Text size="sm">{t('redmine.hint')}</Text>
          {reviews.isLoading && <Text>{t('common.loading')}</Text>}
          {reviews.error && <Alert color="red">{reviews.error.message}</Alert>}
          {queue.error && <Alert color="red">{queue.error.message}</Alert>}
          {queue.isSuccess && <Alert color="teal">{t('redmine.queued')}</Alert>}
          {reviews.data?.items.length === 0 && <Text>{t('redmine.empty')}</Text>}
          {reviews.data?.items.map((item) => (
            <Paper key={item.marker} p="sm" withBorder>
              <Group justify="space-between">
                <Anchor component={Link} to={'/alert-groups/' + encodeURIComponent(item.group_id)}>
                  {item.group_id}
                </Anchor>
                <AbsoluteTime value={item.updated} />
              </Group>
              <Text size="sm">{t('chains.project')} {item.project} · {t('ledger.episode')} {item.episode}</Text>
              <Text size="xs" ff="monospace" style={{ overflowWrap: 'anywhere' }}>{item.marker}</Text>
              <Group mt="xs">
                <Text size="sm">{item.delivery === 'missing' ? t('redmine.missing') : statusLabel(item.delivery)}</Text>
                {['failed', 'skipped'].includes(item.delivery) && (
                  <Button size="xs" variant="light" disabled={queue.isPending}
                    loading={queue.isPending && queue.variables === item.marker}
                    onClick={() => queue.mutate(item.marker)}>
                    {t('redmine.check')}
                  </Button>
                )}
              </Group>
            </Paper>
          ))}
          <Group>
            <Button variant="default" size="xs" loading={reviews.isFetching} onClick={() => void reviews.refetch()}>
              {t('common.refresh')}
            </Button>
            {offset > 0 && <Button size="xs" onClick={() => setOffset(offset - limit)}>{t('common.back')}</Button>}
            {reviews.data?.more && <Button size="xs" onClick={() => setOffset(offset + limit)}>{t('schedule.next')}</Button>}
          </Group>
        </Stack>
      </details>
    </Paper>
  );
}

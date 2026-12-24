import { useState } from 'react';
import { Alert, Button, Checkbox, Group, Select, Stack, Text } from '@mantine/core';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '../api/client';
import type { components } from '../api/schema';
import { useI18n } from '../i18n/I18nProvider';

type Review = components['schemas']['EpisodeQuality'];
const categories = ['unknown', 'action', 'warning', 'false_positive', 'duplicate'] as const;
const checks = ['flapping', 'configuration_error', 'first_useful'] as const;
export function QualityPanel({ group, episode }: { group: string; episode: string }) {
  const { t, locale } = useI18n();
  const client = useQueryClient();
  const path = '/api/v1/alert-groups/' + encodeURIComponent(group) + '/quality';
  const queryKey = ['episode-quality', group, episode];
  const q = useQuery({
    queryKey,
    queryFn: () => api.get<{ items: Review[] }>(path, { episode_id: episode }),
    retry: false,
  });
  const [draft, setDraft] = useState<Partial<Review>>();
  const mutation = useMutation({
    mutationFn: () => api.post(path, { ...draft, episode_id: episode }),
    onSuccess: async () => {
      await Promise.all([
        client.invalidateQueries({ queryKey }),
        client.invalidateQueries({ queryKey: ['work'] }),
      ]);
      setDraft(undefined);
    },
  });
  const v = draft ?? q.data?.items[0] ?? ({ category: 'unknown', revision: 0 } as Partial<Review>);
  const useful = v.category === 'action' || v.category === 'warning';
  if (q.isError) return <Alert color="red">{t('quality.error')}</Alert>;
  if (!q.data) return null;
  return (
    <Stack gap="xs">
      <Group>
        <Select
          label={t('quality.title')}
          data={categories.map((c) => ({ value: c, label: t(`quality.${c}`) }))}
          value={v.category}
          allowDeselect={false}
          onChange={(value) => {
            const category = categories.find((c) => c === value);
            if (category) setDraft({ ...v, category, first_useful: false });
          }}
        />
        {checks.map((k) => (
          <Checkbox
            key={k}
            label={t(`quality.${k}`)}
            checked={!!v[k]}
            disabled={k === 'first_useful' && !useful}
            onChange={(ev) => setDraft({ ...v, [k]: ev.currentTarget.checked })}
          />
        ))}
        <Button loading={mutation.isPending} disabled={!draft} onClick={() => mutation.mutate()}>
          {t('work.save')}
        </Button>
      </Group>
      {mutation.isError && (
        <Alert
          color="red"
          onClose={() => {
            mutation.reset();
            setDraft(undefined);
            void q.refetch();
          }}
          withCloseButton
        >
          {t('quality.error')}
        </Alert>
      )}
      {q.data.items.map((r) => (
        <Text key={r.revision} size="xs">
          {new Date(r.at).toLocaleString(locale)} · {r.author} · {t(`quality.${r.category}`)}
          {checks.filter((k) => r[k]).map((k) => ' · ' + t(`quality.${k}`))}
        </Text>
      ))}
    </Stack>
  );
}

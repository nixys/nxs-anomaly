import { useState } from 'react';
import { Button, Card, Group, Stack, Text, TextInput, Textarea } from '@mantine/core';
import { useUpdate, useDebugRoute } from '../api/hooks';
import type { Integration } from '../api/types';
import { useI18n } from '../i18n/I18nProvider';
import { useCan } from '../auth/permissions';

type Links = {
  dashboard_url?: string;
  panel_url?: string;
  dashboard_source?: string;
  dashboard_rule?: string;
  runbook_url?: string;
  service_links?: string;
};
export function safeGraphURL(raw?: string) {
  if (!raw || new TextEncoder().encode(raw).length > 2048 || /[\s\\<>]/.test(raw)) return;
  try {
    const u = new URL(raw);
    if (['http:', 'https:'].includes(u.protocol) && !u.username && !u.password) return u;
  } catch {
    return;
  }
}
export function DashboardLinks({ links, active = false }: { links: Links; active?: boolean }) {
  const ru = useI18n().locale === 'ru-RU';
  const panel = safeGraphURL(links.panel_url),
    dashboard = safeGraphURL(links.dashboard_url);
  const now =
    active && links.dashboard_source === 'rule'
      ? safeGraphURL(links.panel_url || links.dashboard_url)
      : undefined;
  now?.searchParams.set('to', 'now');
  const entries: [string, URL | undefined][] = [
    [ru ? 'Панель' : 'Panel', panel],
    [ru ? 'Дашборд' : 'Dashboard', dashboard],
    ['Runbook', safeGraphURL(links.runbook_url)],
    [ru ? 'До текущего момента' : 'Until now', now],
  ];
  if (!entries.some(([, u]) => u))
    return links.service_links ? (
      <Text style={{ whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>{links.service_links}</Text>
    ) : null;
  return (
    <Group mt="xs">
      {entries.map(
        ([label, u]) =>
          u && (
            <Button
              key={label}
              component="a"
              variant="light"
              href={u.href}
              target="_blank"
              rel="noopener noreferrer"
            >
              {label}
            </Button>
          ),
      )}
    </Group>
  );
}

type Settings = NonNullable<Integration['grafana']>;
type Rule = NonNullable<Settings['dashboards']>[number];
type Draft = Omit<Rule, 'match' | 'variables'> & { match: string; variables: string };
function draft(r: Rule): Draft {
  return { ...r, match: JSON.stringify(r.match), variables: JSON.stringify(r.variables ?? {}) };
}
export function GrafanaEditor({ integration, editable }: { integration: Integration; editable: boolean }) {
  const ru = useI18n().locale === 'ru-RU';
  const t = (r: string, en: string) => (ru ? r : en);
  const [url, setURL] = useState(integration.grafana?.base_url ?? '');
  const [org, setOrg] = useState(String(integration.grafana?.org_id ?? ''));
  const [rules, setRules] = useState<Draft[]>((integration.grafana?.dashboards ?? []).map(draft));
  const [sample, setSample] = useState('{"labels":{"alertname":"HighLatency"}}');
  const [error, setError] = useState('');
  const update = useUpdate('integrations'),
    debug = useDebugRoute(),
    admin = useCan('admin');
  const change = (i: number, patch: Partial<Draft>) =>
    setRules(rules.map((r, j) => (i === j ? { ...r, ...patch } : r)));
  const move = (i: number, delta: number) => {
    const a = [...rules];
    a.splice(i + delta, 0, ...a.splice(i, 1));
    setRules(a);
  };
  let catalogEditor: React.ReactNode = null;
  let chooseRecord = (_r: Draft, _i: number): React.ReactNode => null;
  let localRule = (r: Draft) => Boolean(r);
  function submit(preview: boolean) {
    setError('');
    debug.reset();
    update.reset();
    let field = 'grafana';
    try {
      const grafana = {
        base_url: url,
        org_id: org ? Number(org) : undefined,
        dashboards: rules.map((r, i) => {
          field = 'grafana.dashboards[' + i + '].match';
          const match = JSON.parse(r.match);
          field = 'grafana.dashboards[' + i + '].variables';
          return { ...r, match, variables: JSON.parse(r.variables) };
        }),
      };
      if (preview) {
        field = t('Событие', 'Event');
        debug.mutate({ key: integration.key, payload: { ...JSON.parse(sample), grafana_preview: url || rules.length ? grafana : null } });
      } else update.mutate({ id: integration.id, body: { grafana } });
    } catch {
      setError(field + t(' — проверьте JSON', ' — invalid JSON'));
    }
  }
  return (
    <Stack>
      <Text size="sm">
        {t(
          'Доверенная установка Grafana. Сопоставление выполняется после pipeline, сверху вниз.',
          'Trusted Grafana installation. Rules run after the pipeline, top to bottom.',
        )}
      </Text>
      <Group grow>
        <TextInput
          label="Grafana URL"
          value={url}
          readOnly={!editable}
          onChange={(e) => setURL(e.currentTarget.value)}
        />
        <TextInput
          label="orgId"
          type="number"
          min={1}
          value={org}
          readOnly={!editable}
          onChange={(e) => setOrg(e.currentTarget.value)}
        />
      </Group>
      {catalogEditor}
      {rules.map((r, i) => (
        <Card key={i} withBorder>
          <Stack gap="xs">
            <Group>
              <Text fw={600}>#{i + 1}</Text>
              <Button
                disabled={!editable || i === 0}
                aria-label={t('Выше', 'Move up')}
                onClick={() => move(i, -1)}
              >
                ↑
              </Button>
              <Button
                disabled={!editable || i === rules.length - 1}
                aria-label={t('Ниже', 'Move down')}
                onClick={() => move(i, 1)}
              >
                ↓
              </Button>
              <Button
                disabled={!editable}
                color="red"
                variant="subtle"
                onClick={() => setRules(rules.filter((_, j) => i !== j))}
              >
                {t('Удалить правило', 'Remove rule')}
              </Button>
            </Group>
            <Group grow>
              <TextInput
                label={t('Название правила', 'Rule name')}
                value={r.name}
                readOnly={!editable}
                onChange={(e) => change(i, { name: e.currentTarget.value })}
              />
              {chooseRecord?.(r, i)}
              {localRule(r) && (
                <>
                  {' '}
                  <TextInput
                    label="UID"
                    value={r.dashboard_uid}
                    readOnly={!editable}
                    onChange={(e) => change(i, { dashboard_uid: e.currentTarget.value })}
                  />
                  <TextInput
                    label="Slug"
                    value={r.slug}
                    readOnly={!editable}
                    onChange={(e) => change(i, { slug: e.currentTarget.value })}
                  />
                  <TextInput
                    label="Panel ID"
                    type="number"
                    min={1}
                    value={r.panel_id ?? ''}
                    readOnly={!editable}
                    onChange={(e) =>
                      change(i, {
                        panel_id: e.currentTarget.value ? Number(e.currentTarget.value) : undefined,
                      })
                    }
                  />
                </>
              )}{' '}
            </Group>
            <Group grow>
              <Textarea
                label={t('Метки для совпадения (JSON)', 'Match labels (JSON)')}
                value={r.match}
                readOnly={!editable}
                onChange={(e) => change(i, { match: e.currentTarget.value })}
              />
              <Textarea
                label={t('Переменная → метка (JSON)', 'Variable → label (JSON)')}
                value={r.variables}
                readOnly={!editable}
                onChange={(e) => change(i, { variables: e.currentTarget.value })}
              />
            </Group>
            <Group grow>
              {(['time_before', 'time_after'] as const).map((key, j) => (
                <TextInput
                  key={key}
                  label={j ? t('После', 'After') : t('До', 'Before')}
                  value={r[key] ?? ''}
                  placeholder={j ? '10m' : '30m'}
                  readOnly={!editable}
                  onChange={(e) => change(i, { [key]: e.currentTarget.value || undefined })}
                />
              ))}
            </Group>
          </Stack>
        </Card>
      ))}
      {editable && (
        <Group>
          <Button
            variant="light"
            disabled={rules.length >= 32}
            onClick={() => setRules([...rules, draft({ name: '', dashboard_uid: '', slug: '', match: {} })])}
          >
            {t('Добавить правило', 'Add rule')}
          </Button>
          <Button loading={update.isPending} onClick={() => submit(false)}>
            {t('Сохранить Grafana', 'Save Grafana')}
          </Button>
          <Button
            variant="subtle"
            color="red"
            disabled={!integration.grafana}
            onClick={() => {
              if (window.confirm(t('Очистить настройки Grafana?', 'Clear Grafana configuration?')))
                update.mutate(
                  { id: integration.id, body: { grafana: null } },
                  {
                    onSuccess: () => {
                      setRules([]);
                      setURL('');
                      setOrg('');
                      debug.reset();
                      setError('');
                    },
                  },
                );
            }}
          >
            {t('Очистить', 'Clear')}
          </Button>
        </Group>
      )}
      {(error || update.error || debug.error) && (
        <Text role="alert" c="red">
          {error || update.error?.message || debug.error?.message}
        </Text>
      )}
      {admin && (
        <>
          <Textarea
            label={t('Нормализованное событие', 'Normalized event')}
            value={sample}
            onChange={(e) => setSample(e.currentTarget.value)}
            autosize
          />
          <Button onClick={() => submit(true)} loading={debug.isPending}>
            {t('Проверить ссылки', 'Preview links')}
          </Button>
          {debug.data && (
            <Card withBorder>
              <Text>
                {debug.data.result || debug.data.dashboard_source || t('Нет совпадения', 'No match')}{' '}
                {debug.data.dashboard_rule}
              </Text>
              {debug.data.runbook_reason && (
                <Text>{debug.data.runbook_url ? t('Резервная ссылка', 'Fallback URL') : t('Инструкция скрыта', 'Runbook hidden')} — {debug.data.runbook_reason}</Text>
              )}
              {debug.data.dashboard_skips?.map((x) => (
                <Text key={x}>{x}</Text>
              ))}
              <DashboardLinks links={debug.data} />
            </Card>
          )}
        </>
      )}
    </Stack>
  );
}

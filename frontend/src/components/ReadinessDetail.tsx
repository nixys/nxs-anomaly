import { Text } from '@mantine/core';
import type { ReadinessCheck } from '../api/types';
import { useI18n } from '../i18n/I18nProvider';
import { en } from '../i18n/messages/en';

// Unknown codes from a newer server keep their exact diagnostic text.
export function ReadinessDetail({ check }: { check: ReadinessCheck }) {
  const { t } = useI18n();
  const key = `readiness.finding.${check.code}`;
  const known = Object.prototype.hasOwnProperty.call(en, key);
  return <>
    <Text size="sm" c="dimmed" mt={4}>{known ? t(key as Extract<keyof typeof en, `readiness.finding.${string}`>) : check.detail}</Text>
    {known && <details>
      <summary>{t('readiness.diagnostics')}</summary>
      <Text size="sm">{check.detail}</Text>
    </details>}
  </>;
}

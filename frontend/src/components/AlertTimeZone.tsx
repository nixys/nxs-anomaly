import { Select } from '@mantine/core';
import { createContext, useContext, useMemo, useState, type ReactNode } from 'react';
import { useOptionalAuth } from '../auth/AuthProvider';
import { useI18n } from '../i18n/I18nProvider';
import { browserTimeZone, createFormats, type DateFormats } from '../i18n/format';

const DisplayFormats = createContext<DateFormats | null>(null);
const listZones = (Intl as typeof Intl & { supportedValuesOf?: (key: 'timeZone') => string[] }).supportedValuesOf;
const zones = listZones?.('timeZone') ?? ['Europe/Moscow', 'Asia/Novosibirsk'];

export function useDisplayFormats() {
  const { fmt } = useI18n();
  return useContext(DisplayFormats) ?? fmt;
}

// Only timestamp rendering changes. Shift inputs and schedule editors keep their own zones.
export function useAlertTimeZone() {
  const { locale, timeZone, t } = useI18n();
  const identity = useOptionalAuth()?.identity;
  const key = identity?.id ? 'nxs-anomaly.alert-zone.' + identity.kind + '.' + identity.id : null;
  const options = useMemo(() => [...new Set(['UTC', browserTimeZone(), timeZone, ...zones])], [timeZone]);
  const [selection, setSelection] = useState<{key: string | null; zone: string}>();
  let zone = '';
  if (selection?.key === key) zone = selection.zone;
  else if (key) {
    try { zone = localStorage.getItem(key) ?? ''; } catch { /* Storage is optional. */ }
  }
  if (!options.includes(zone)) zone = '';
  const formats = useMemo(() => createFormats(locale, zone || timeZone), [locale, zone, timeZone]);
  const picker = (
    <Select
      size="xs"
      w={230}
      searchable
      limit={40}
      allowDeselect={false}
      label={t('alerts.timezone')}
      value={zone || 'profile'}
      data={[{ value: 'profile', label: t('alerts.defaultZone', { zone: timeZone }) }, ...options]}
      onChange={(value) => {
        const next = value === 'profile' ? '' : value ?? '';
        setSelection({ key, zone: next });
        if (!key) return;
        try {
          if (next) localStorage.setItem(key, next);
          else localStorage.removeItem(key);
        } catch { /* Keep the page selection in memory. */ }
      }}
    />
  );
  return { formats, picker };
}

export function AlertTimeZone({ formats, children }: { formats: DateFormats; children: ReactNode }) {
  return <DisplayFormats.Provider value={formats}>{children}</DisplayFormats.Provider>;
}

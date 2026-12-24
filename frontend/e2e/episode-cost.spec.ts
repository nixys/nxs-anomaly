import { test, expect } from '@playwright/test';
import { readFile } from 'node:fs/promises';
import { adminApi, signIn, uniqueSuffix } from './helpers';

test('synthetic pilot reconciles ten source episodes, financial report and CSV', async ({ page }) => {
  test.setTimeout(150000);
  await page.addInitScript(() => localStorage.setItem('nxs-anomaly.locale', 'en-US'));
  await signIn(page);
  const api = await adminApi();
  const post = async (path: string, data: object) => {
    const res = await page.request.post('/api/v1/' + path, { data });
    expect(res.ok(), await res.text()).toBeTruthy();
    return res.json();
  };
  const suffix = uniqueSuffix();
  const team = await post('teams', { name: 'Pilot-' + suffix });
  const source = await post('integrations', {
    team_id: team.id,
    name: 'Checkout-' + suffix,
    group_by: ['alertname', 'instance'],
    technical_service: { name: 'Checkout', criticality: 'P1' },
  });
  for (let i = 0; i < 10; i++) {
    const res = await api.post('/integrations/v1/webhook/' + source.key, {
      data: { status: 'firing', title: 'CPU-' + i, labels: { alertname: 'HighCPU', instance: 'pod-' + i } },
    });
    expect(res.ok()).toBeTruthy();
  }
  await api.dispose();
  const groups = await (await page.request.get('/api/v1/alert-groups?integration_id=' + source.id)).json();
  expect(groups.items).toHaveLength(10);
  const start = new Date(Date.now() - 1000).toISOString();
  for (const [i, g] of groups.items.entries()) {
    if (i < 6)
      await post('alert-groups/' + g.id + '/quality', {
        episode_id: g.episode_id,
        category: i < 3 ? 'false_positive' : 'action',
      });
    await post('business-impact/work', {
      id: 'sms-' + i,
      source: 'pilot',
      team_id: team.id,
      group_id: g.id,
      episode_id: g.episode_id,
      currency: 'RUB',
      channel: 6000,
      start,
    });
  }
  await page.goto('/business-impact?team_id=' + team.id);
  const result = page.waitForResponse((r) => r.url().includes('/business-impact/work?'));
  await page.getByRole('tab', { name: 'Episode costs' }).click();
  expect((await (await result).json()).total).toBe(60000);
  await expect(page.getByText('60%', { exact: true })).toBeVisible();
  await expect(page.getByText('50%', { exact: true })).toBeVisible();
  const download = page.waitForEvent('download');
  await page.getByRole('button', { name: 'CSV', exact: true }).click();
  const rows = (await readFile(await (await download).path(), 'utf8')).split('\r\n').slice(1);
  expect(rows).toHaveLength(10);
  expect(
    rows
      .filter((r) => r.includes('false_positive'))
      .reduce((n, r) => n + Number(r.split(';')[9].slice(1, -1)), 0)
  ).toBe(18000);

  await page.getByRole('button', { name: 'Compare with preceding period' }).click();
  const versions = page.getByLabel(/Rule version/);
  await versions.nth(0).fill('control');
  await versions.nth(1).fill('candidate');
  const templateDownload = page.waitForEvent('download');
  await page.getByRole('button', { name: /Download check template|Скачать шаблон сверки/ }).click();
  const audit = JSON.parse(await readFile(await (await templateDownload).path(), 'utf8'));
  expect(audit.team).toEqual(team.id);
  for (const [i, check] of audit.checks.entries()) {
    Object.assign(check, {
      source: 'synthetic', expected: ['critical-1', 'critical-2'], received: i ? ['critical-1'] : ['critical-1', 'critical-2'],
      shifts: { day: 6, night: 4 }, incidents: 10, matured: 10, breaches: 0, merges: 10, wrong: 0,
      p95_ms: 100, undelivered: 0,
    });
  }
  const upload = page.getByLabel(/Load checks|Загрузить сверку/);
  const input = { name: 'checks.json', mimeType: 'application/json' };
  await upload.setInputFiles({ ...input, buffer: Buffer.from(JSON.stringify({ ...audit, team: 'other' })) });
  await expect(page.getByRole('button', { name: 'JSON', exact: true })).toBeDisabled();
  await upload.setInputFiles({ ...input, buffer: Buffer.from(JSON.stringify(audit)) });
  await expect(page.getByText(/Missed critical events|Пропуски критических событий/)).toContainText('50.00%');
  const exported = page.waitForEvent('download');
  await page.getByRole('button', { name: 'JSON', exact: true }).click();
  const report = JSON.parse(await readFile(await (await exported).path(), 'utf8'));
  expect(report.warning).toBe('history.regression');
  expect(report.evidence.regressions).toEqual(['missed']);
  expect(JSON.stringify(report.evidence)).not.toContain('critical-1');
});

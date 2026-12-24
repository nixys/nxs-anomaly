import { test, expect } from '@playwright/test';
import { readFile } from 'node:fs/promises';
import { adminApi, signIn, uniqueSuffix } from './helpers';

test('closed P1 supports a versioned review without resolving the signal', async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem('nxs-anomaly.locale', 'en-US'));
  await signIn(page);
  const api = await adminApi();
  const post = async (path: string, data: object) => {
    const res = await page.request.post('/api/v1/' + path, { data });
    expect(res.ok(), await res.text()).toBeTruthy();
    return res.json();
  };
  const suffix = uniqueSuffix();
  const team = await post('teams', { name: 'Review-' + suffix });
  const source = await post('integrations', { name: 'Review-' + suffix, team_id: team.id,
    technical_service: { name: 'Checkout', criticality: 'P1' } });
  const alert = await api.post('/integrations/v1/webhook/' + source.key, {
    data: { title: 'Checkout', severity: 'critical', labels: { alertname: suffix } },
  });
  const { group } = await alert.json();
  await api.dispose();
  await page.goto('/alert-groups/' + group.id);
  await page.getByLabel('Incident title').fill('Review-' + suffix);
  await page.getByRole('button', { name: 'Create draft', exact: true }).click();
  await page.getByRole('button', { name: 'Close', exact: true }).click();
  await expect(page.getByRole('button', { name: 'Declare', exact: true })).toHaveCount(0);
  await page.getByLabel('Cause', { exact: true }).fill('Regression');
  await page.getByLabel('Impact', { exact: true }).fill('Checkout unavailable');
  await page.getByLabel('Response assessment').fill('Rollback');
  await page.getByLabel('Manual notes').fill('<img src="https://invalid.example/">');
  await page.getByRole('button', { name: 'Save draft and rebuild timeline' }).click();
  await expect(page.getByText(/missing_acknowledged/)).toBeVisible();
  await page.getByRole('button', { name: 'Request review' }).click();
  await expect(page.getByText(/Incident review · Awaiting review/)).toBeVisible();
  await page.getByRole('combobox', { name: 'Review revision' }).click();
  const download = page.waitForEvent('download');
  await page.getByRole('option', { name: '1', exact: true }).click();
  const md = await readFile(await (await download).path(), 'utf8');
  expect(md.split('\n').every((line) => line.startsWith('    '))).toBe(true);
  expect(JSON.parse(md)).toMatchObject({ status: 'draft', cause: 'Regression', revision: 1 });
  const current = await page.request.get('/api/v1/alert-groups/' + group.id);
  expect((await current.json()).status).toBe('open');
});

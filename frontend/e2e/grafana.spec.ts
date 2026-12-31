import { test, expect } from '@playwright/test';
import { signIn, uniqueSuffix, field, adminApi } from './helpers';
import { readFileSync } from 'node:fs';
const fixture = JSON.parse(readFileSync('e2e/fixtures/grafana.json', 'utf8'));

test('Grafana editor, dry run and episode links', async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem('nxs-anomaly.locale', 'en-US'));
  await signIn(page);
  const resp = await page.request.post('/api/v1/integrations', {
    data: { name: 'Grafana-' + uniqueSuffix(), ...fixture },
  });
  expect(resp.ok()).toBeTruthy();
  const integration = await resp.json();
  await page.goto('/integrations/' + integration.id);
  await page.getByRole('tab', { name: 'Grafana' }).click();
  const base = field(page, 'Grafana URL');
  await expect(base).toHaveValue(fixture.grafana.base_url);
  await base.fill('javascript:bad');
  await page.getByRole('button', { name: 'Save Grafana' }).click();
  await expect(page.getByText(/grafana.base_url/).first()).toBeVisible();
  await base.fill(fixture.grafana.base_url);
  await page.getByRole('button', { name: 'Add rule' }).click();
  await field(page, 'Rule name').last().fill('Another');
  await page.getByRole('button', { name: 'Move up' }).last().click();
  await expect(field(page, 'Rule name').first()).toHaveValue('Another');
  await page.getByRole('button', { name: 'Remove rule' }).first().click();
  const event = {
    labels: { alertname: 'KubePodCrashLooping', namespace: 'payments', pod: 'api-1', instance: 'node-1' },
    starts_at: '2026-12-26T10:15:00Z',
  };
  await field(page, 'Normalized event').fill(JSON.stringify(event));
  await page.getByRole('button', { name: 'Preview links' }).click();
  const panel = page.getByRole('link', { name: 'Panel', exact: true });
  await expect(panel).toHaveAttribute('href', /viewPanel=12/);
  const url = await panel.getAttribute('href');
  const admin = await adminApi();
  const ingest = await admin.post('/integrations/v1/webhook/' + integration.key, { data: event });
  expect(ingest.status()).toBe(202);
  const data = await ingest.json();
  await admin.dispose();
  await page.goto('/alert-groups/' + data.group.id);
  await expect(panel).toHaveAttribute('href', url!);
  await expect(page.getByRole('link', { name: 'Until now' })).toHaveAttribute('href', /to=now/);
});


test('service diagnostics and manual issue profile survive save, edit and clear', async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem('nxs-anomaly.locale', 'en-US'));
  await signIn(page);
  const resp = await page.request.post('/api/v1/integrations', {
    data: {
      name: 'Diagnostics-' + uniqueSuffix(),
      technical_service: { name: 'Monitoring', criticality: 'P2', runbook_url: 'https://git.example/index' },
    },
  });
  expect(resp.ok()).toBeTruthy();
  const { id } = await resp.json();
  await page.goto('/integrations/' + id);
  const pattern = field(page, 'Runbook URL template');
  const profile = field(page, 'Telegram Redmine profile');
  for (const prefix of ['projects', 'rules', '']) {
    const template = prefix ? 'https://git.example/' + prefix + '/{project}/{alertname}.md' : '';
    await pattern.fill(template);
    await profile.fill(prefix.toUpperCase());
    const saved = page.waitForResponse(r => r.url().endsWith('/integrations/' + id) && ['PUT', 'PATCH'].includes(r.request().method()));
    await page.getByRole('button', { name: 'Save', exact: true }).first().click();
    expect((await saved).ok()).toBeTruthy();
    await page.reload();
    await expect(pattern).toHaveValue(template);
    await expect(profile).toHaveValue(prefix.toUpperCase());
    if (prefix !== 'projects') continue;
    await page.getByRole('tab', { name: 'Grafana' }).click();
    await field(page, 'Normalized event').fill(JSON.stringify({ labels: { project: 'Ops', alertname: 'Disk' } }));
    await page.getByRole('button', { name: 'Preview links' }).click();
    await expect(page.locator('a[href="https://git.example/projects/Ops/Disk.md"]').first()).toBeVisible();
    await field(page, 'Normalized event').fill(JSON.stringify({ labels: { alertname: 'Disk' } }));
    await page.getByRole('button', { name: 'Preview links' }).click();
    await expect(page.getByText(/Fallback URL/)).toBeVisible();
    await page.reload();
  }
});

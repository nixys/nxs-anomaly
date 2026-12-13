import { test, expect } from '@playwright/test';
import { readFile } from 'node:fs/promises';
import { ADMIN_PASSWORD, ADMIN_USER, adminApi, field, signIn, submitModal, uniqueSuffix } from './helpers';

test('a delegated viewer manages costs, exports a scoped outage and loses access on revocation', async ({
  page,
  request,
}) => {
  const suffix = uniqueSuffix();
  const api = await adminApi();
  expect((await api.get('/api/v1/business-impact')).status()).toBe(403);
  const login = await request.post('/api/v1/auth/login', {
    data: { login: ADMIN_USER, password: ADMIN_PASSWORD },
  });
  expect(login.ok()).toBeTruthy();
  const post = async (path: string, data: object) => {
    const res = await request.post('/api/v1/' + path, { data });
    expect(res.ok(), await res.text()).toBeTruthy();
    return res.json();
  };
  const username = 'manager-' + suffix;
  const password = 'manager-pass-1234';
  const user = await post('users', { username, name: username, role: 'viewer' });
  expect((await api.put('/api/v1/users/' + user.id + '/password', { data: { password } })).ok()).toBeTruthy();
  const team = await post('teams', { name: 'DBA-' + suffix, member_ids: [user.id] });
  const source = await post('integrations', { team_id: team.id, name: 'Production-' + suffix });
  const grant = { user_id: user.id, team_id: team.id };
  await post('business-impact/managers', { ...grant, enabled: true });
  await page.addInitScript(() => localStorage.setItem('nxs-anomaly.locale', 'en-US'));
  await signIn(page, username, password);
  await page.getByRole('link', { name: 'Business impact' }).click();
  await expect(page.getByRole('tab', { name: 'Financial managers' })).toHaveCount(0);
  const report = await (await page.request.get('/api/v1/business-impact')).json();
  const advanced = !!report.previous;
  if (advanced) {
    await expect(page.getByText('Comparison with the preceding interval of equal length')).toBeVisible();
  }
  await page.getByRole('tab', { name: 'Business services' }).click();
  await page.getByRole('button', { name: 'Add service' }).click();
  const dialog = page.getByRole('dialog');
  await field(dialog, 'Service').fill('DB-' + suffix);
  await field(dialog, 'RUB/min during business hours').fill('500');
  const limits = field(dialog, 'Loss thresholds, RUB');
  const shared = field(dialog, 'Shared revenue group');
  const dependencies = field(dialog, 'Depends on services');
  if (advanced) {
    await limits.fill('10000; 5000');
    await shared.fill('Sales');
  } else {
    await expect(limits).toHaveCount(0);
    await expect(shared).toHaveCount(0);
    await expect(dependencies).toHaveCount(0);
  }
  await field(dialog, 'Integration').click();
  await page.getByRole('option', { name: source.name }).click();
  await dialog.locator('textarea').fill('alertname=DatabaseDown');
  await submitModal(page, 'Save');
  await expect(page.getByText('DB-' + suffix, { exact: true })).toBeVisible();
  const now = Date.now() - 1000;
  for (const status of ['firing', 'resolved']) {
    const resp = await api.post('/integrations/v1/webhook/' + source.key, {
      data: {
        status,
        title: 'DB',
        labels: { alertname: 'DatabaseDown' },
        starts_at: new Date(now - 600000).toISOString(),
        ...(status === 'resolved' ? { ends_at: new Date(now).toISOString() } : {}),
      },
    });
    expect(resp.ok()).toBeTruthy();
    if (advanced && status === 'firing') {
      await page.reload();
      await expect(page.getByRole('alert').filter({ hasText: 'Threshold reached' })).toContainText(
        'DB-' + suffix,
      );
    }
  }
  await page.reload();
  await expect(page.getByRole('cell', { name: 'DB-' + suffix })).toBeVisible();
  const event = page.waitForEvent('download');
  await page.getByRole('button', { name: 'Export CSV' }).click();
  const csv = await readFile(await (await event).path(), 'utf8');
  expect(csv).toContain('"5000.00"');
  if (advanced) {
    expect(csv).toContain('"Without ACK"');
    expect(csv).toContain('"5000.00";"5000.00";"5000.00";"10000.00"');
    await expect(page.getByText('Next threshold', { exact: false }).first()).toBeVisible();
    await page.getByRole('tab', { name: 'Business services' }).click();
    await page.getByRole('button', { name: 'Add service' }).click();
    await field(dialog, 'Service').fill('Store-' + suffix);
    await field(dialog, 'RUB/min during business hours').fill('2000');
    await dependencies.click();
    await page.getByRole('option', { name: 'DB-' + suffix }).click();
    await dependencies.press('Escape');
    await shared.click();
    await page.getByRole('option', { name: 'Sales' }).click();
    await expect(dialog.getByText('Other services in this group', { exact: false })).toContainText(
      'DB-' + suffix,
    );
    await field(dialog, 'Integration').click();
    await page.getByRole('option', { name: source.name }).click();
    await dialog.locator('textarea').fill('alertname=StoreDown');
    await submitModal(page, 'Save');
    for (const status of ['firing', 'resolved']) {
      const response = await api.post('/integrations/v1/webhook/' + source.key, {
        data: {
          title: 'Store',
          status,
          labels: { alertname: 'StoreDown' },
          starts_at: new Date(now - 300000).toISOString(),
          ...(status === 'resolved' ? { ends_at: new Date(now).toISOString() } : {}),
        },
      });
      expect(response.ok()).toBeTruthy();
    }
    await page.reload();
    await expect(page.getByText('Overlapping losses excluded', { exact: false }).first()).toBeVisible();
    const result = await (await page.request.get('/api/v1/business-impact')).json();
    expect(result.total).toBe(1250000);
    expect(result.excluded_cost).toBe(250000);
    expect(result.trend.reduce((sum: number, d: { cost: number }) => sum + d.cost, 0)).toBe(result.total);
  } else expect(csv).not.toContain('"Without ACK"');
  await page.setViewportSize({ width: 360, height: 800 });
  await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth)).toBe(360);
  await post('business-impact/managers', { ...grant, enabled: false });
  expect((await page.request.get('/api/v1/business-impact')).status()).toBe(403);
  await page.reload();
  await expect(page.getByText('Only administrators and assigned managers have access.')).toBeVisible();
  await api.dispose();
});

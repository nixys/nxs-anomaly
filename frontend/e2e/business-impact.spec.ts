import { test, expect } from '@playwright/test';
import { readFile } from 'node:fs/promises';
import { ADMIN_PASSWORD, ADMIN_USER, adminApi, field, signIn, submitModal, uniqueSuffix } from './helpers';

test('an administrator configures services and exports a scoped outage', async ({ page, request }) => {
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
  const team = await post('teams', { name: 'DBA-' + suffix });
  const source = await post('integrations', { team_id: team.id, name: 'Production-' + suffix });
  await page.addInitScript(() => localStorage.setItem('nxs-anomaly.locale', 'en-US'));
  await signIn(page);
  await page.getByRole('link', { name: 'Business impact' }).click();
  await expect(page.getByRole('tab', { name: 'Financial managers' })).toHaveCount(0);
  const report = await (await page.request.get('/api/v1/business-impact')).json();
  const advanced = !!report.previous;
  await page.getByRole('combobox', { name: 'Team', exact: true }).click();
  await page.getByRole('option', { name: team.name }).click();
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
      await page.goto('/business-impact?team_id=' + team.id);
      await expect(page.getByRole('alert').filter({ hasText: 'Threshold reached' })).toContainText(
        'DB-' + suffix,
      );
    }
  }
  await page.goto('/business-impact?team_id=' + team.id);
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
    await page.goto('/business-impact?team_id=' + team.id);
    await expect(page.getByText('Overlapping losses excluded', { exact: false }).first()).toBeVisible();
    const result = await (await page.request.get('/api/v1/business-impact?team_id=' + team.id)).json();
    expect(result.total).toBe(1250000);
    expect(result.excluded_cost).toBe(250000);
    expect(result.trend.reduce((sum: number, d: { cost: number }) => sum + d.cost, 0)).toBe(result.total);
  } else expect(csv).not.toContain('"Without ACK"');
  await page.getByRole('button', { name: 'Confirm loss' }).first().click();
  await field(dialog, 'Confirmed loss excluding penalties and recovery').fill('15');
  await field(dialog, 'Recovery costs').fill('2');
  if (advanced) await field(dialog, 'SLA penalty').fill('1');
  await submitModal(page, 'Save');
  await expect(page.getByText(/Confirmed outages 1/).first()).toBeVisible();
  if (advanced) {
    await page.emulateMedia({ media: 'print' });
    await expect(page.locator('#impact-print')).toBeVisible();
    expect((await page.pdf()).length).toBeGreaterThan(1000);
    await page.emulateMedia({ media: 'screen' });
  }
  await page.setViewportSize({ width: 360, height: 800 });
  await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth)).toBe(360);
  await api.dispose();
});

test('manager can build a currency report, reopen the sidebar and download the shift', async ({
  page,
  request,
}) => {
  const api = await adminApi();
  const username = 'finance-' + uniqueSuffix();
  const password = 'finance-pass-1234';
  const user = await (
    await api.post('/api/v1/users', { data: { username, name: username, role: 'manager' } })
  ).json();
  expect((await api.put('/api/v1/users/' + user.id + '/password', { data: { password } })).ok()).toBeTruthy();
  const team = await (
    await api.post('/api/v1/teams', { data: { name: username, member_ids: [user.id] } })
  ).json();
  const source = await (
    await api.post('/api/v1/integrations', { data: { team_id: team.id, name: username } })
  ).json();
  expect(
    (
      await request.post('/api/v1/auth/login', {
        data: { login: ADMIN_USER, password: ADMIN_PASSWORD },
      })
    ).ok(),
  ).toBeTruthy();
  expect(
    (
      await request.post('/api/v1/business-impact', {
        data: {
          team_id: team.id,
          name: username,
          currency: 'USD',
          rate: 100,
          off_rate: 100,
          enabled: true,
          start: 0,
          end: 0,
          days: [1, 2, 3, 4, 5, 6, 7],
          timezone: 'UTC',
          rules: [{ integration_id: source.id, labels: { alertname: username }, percent: 100 }],
        },
      })
    ).ok(),
  ).toBeTruthy();
  expect(
    (
      await api.post('/integrations/v1/webhook/' + source.key, {
        data: { status: 'firing', title: '=1+2', labels: { alertname: username } },
      })
    ).ok(),
  ).toBeTruthy();
  await page.addInitScript(() => localStorage.setItem('nxs-anomaly.locale', 'en-US'));
  await signIn(page, username, password);
  await page.getByRole('button', { name: 'Collapse the menu' }).click();
  const expand = page.getByRole('button', { name: 'Expand the menu' });
  await expect(expand.locator('svg')).toBeVisible();
  await expect(expand).toBeInViewport();
  await expand.click();
  await page.getByRole('link', { name: 'Business impact' }).click();
  await expect(page.getByRole('tab', { name: 'Business services' })).toHaveCount(0);
  await page.getByRole('combobox', { name: 'Currency' }).click();
  const response = page.waitForResponse(
    (r) => r.url().includes('business-impact?') && r.url().includes('currency=USD'),
  );
  await page.getByRole('option', { name: 'USD' }).click();
  expect((await (await response).json()).currency).toBe('USD');
  await expect(page.getByRole('cell', { name: username })).toBeVisible();
  const report = page.waitForEvent('download');
  await page.getByRole('button', { name: 'Export CSV' }).click();
  expect(await readFile(await (await report).path(), 'utf8')).toContain('(USD)');
  expect((await page.request.post('/api/v1/business-impact', { data: {} })).status()).toBe(403);
  await page.getByRole('link', { name: 'Alerts', exact: true }).click();
  await page.getByRole('button', { name: 'Shift report' }).click();
  const download = page.waitForEvent('download');
  await page.getByRole('button', { name: 'Export CSV' }).click();
  const csv = await readFile(await (await download).path(), 'utf8');
  expect(csv).toContain(username);
  expect(csv).toContain("'=1+2");
  await api.dispose();
});

test('responder with finance hands over an incident, records a task and keeps operational access', async ({
  page,
  request,
}) => {
  const api = await adminApi();
  const username = 'handover-' + uniqueSuffix(),
    password = 'test-password-1234';
  const user = await (
    await api.post('/api/v1/users', { data: { username, name: username, role: 'responder', finance: true } })
  ).json();
  await api.put('/api/v1/users/' + user.id + '/password', { data: { password } });
  const team = await (
    await api.post('/api/v1/teams', { data: { name: username, member_ids: [user.id] } })
  ).json();
  const source = await (
    await api.post('/api/v1/integrations', { data: { name: username, team_id: team.id } })
  ).json();
  await request.post('/api/v1/auth/login', { data: { login: ADMIN_USER, password: ADMIN_PASSWORD } });
  const config = {
    name: username,
    team_id: team.id,
    rate: 980000,
    off_rate: 0,
    start: 0,
    end: 0,
    days: [1, 2, 3, 4, 5, 6, 7],
    timezone: 'UTC',
    enabled: true,
    priority: 'P1',
    stale_minutes: 1,
    rules: [{ integration_id: source.id, labels: { alertname: username }, percent: 100 }],
  };
  expect((await request.post('/api/v1/business-impact', { data: config })).ok()).toBeTruthy();
  const ingest = await api.post('/integrations/v1/webhook/' + source.key, {
    data: {
      status: 'firing',
      title: 'Incident ' + username,
      labels: { alertname: username },
      starts_at: new Date(Date.now() - 120000).toISOString(),
    },
  });
  expect(ingest.ok()).toBeTruthy();
  await page.addInitScript(() => localStorage.setItem('nxs-anomaly.locale', 'en-US'));
  await signIn(page, username, password);
  expect((await page.request.get('/api/v1/business-impact')).status()).toBe(200);
  expect((await page.request.post('/api/v1/business-impact', { data: config })).status()).toBe(403);
  const groups = await (await page.request.get('/api/v1/alert-groups?integration_id=' + source.id)).json();
  expect(groups.items[0].business).toMatchObject({ priority: 'P1', stale: true });
  await page.getByRole('link', { name: 'Alerts', exact: true }).click();
  const financialRequests: string[] = [];
  page.on('request', (req) => {
    if (new URL(req.url()).pathname === '/api/v1/business-impact') financialRequests.push(req.url());
  });
  await page.getByRole('button', { name: 'Shift handover' }).click();
  const dialog = page.getByRole('dialog');
  await dialog.getByRole('combobox', { name: 'Report scope' }).click();
  await page.getByRole('option', { name: 'One team' }).click();
  await dialog.getByRole('combobox', { name: 'Team' }).fill(username);
  await page.getByRole('option', { name: username }).click();
  await expect(dialog.getByRole('link', { name: 'Incident ' + username })).toBeVisible();
  await field(dialog, 'Handover notes').fill('Investigating replication');
  await field(dialog, 'Tasks, one per line').fill('Verify recovery');
  await dialog.getByRole('button', { name: 'Save handover' }).click();
  await dialog.getByRole('checkbox', { name: 'Verify recovery' }).click();
  await expect(dialog.getByRole('checkbox', { name: 'Verify recovery' })).toBeChecked();
  await expect(dialog.getByText('Currency', { exact: true })).toHaveCount(0);
  await expect(dialog.getByRole('link', { name: 'Business impact' })).toHaveCount(0);
  expect(financialRequests).toEqual([]);
  const data = await (
    await request.get(
      '/api/v1/handovers?team_id=' + team.id + '&from=2026-01-01T00:00:00Z&to=2026-01-02T00:00:00Z',
    )
  ).json();
  expect(data.history[0].tasks[0].done).toBe(true);
  expect(JSON.stringify(data)).not.toContain('980000');
  const accept = await request.post('/api/v1/handovers', { data: { ...data.history[0], accept: true } });
  expect(accept.status()).toBe(data.advanced ? 200 : 403);
  await api.dispose();
});

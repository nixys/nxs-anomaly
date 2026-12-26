import { test, expect } from '@playwright/test';
import { adminApi, signIn, uniqueSuffix, field } from './helpers';

test('operations: Grafana draft, published RSS and project drilldown', async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem('nxs-anomaly.locale', 'en-US'));
  await signIn(page);
  const post = async (path: string, data: object) => {
    const resp = await page.request.post('/api/v1/' + path, { data });
    expect(resp.ok(), await resp.text()).toBeTruthy();
    return resp.json();
  };
  const id = uniqueSuffix();
  const team = await post('teams', { name: 'operations-' + id });
  const args = new URLSearchParams({
    team_id: team.id,
    dashboard: 'https://grafana.example/d/cart?viewPanel=7&from=1&to=2',
    title: id,
    service: 'cart',
  });
  await page.goto('/operations?' + args);
  await page.getByRole('button', { name: 'Create draft' }).click();
  await expect(page.getByRole('status').filter({ hasText: 'Done' })).toBeVisible();
  const pageInfo = await post('operations', {
    team_id: team.id,
    kind: 'page',
    action: 'create',
    title: 'Service ' + id,
  });
  await post('operations', {
    team_id: team.id,
    kind: 'post',
    action: 'create',
    page: pageInfo.id,
    component: 'Cart',
    state: 'degraded',
    message: 'Investigating <script>bad()</script>',
  });
  const link = '/api/status/' + pageInfo.id;
  const rss = await page.request.get(link + '?rss=1&component=Cart');
  expect(rss.status()).toBe(200);
  expect(await rss.text()).toContain('Investigating');
  await page.goto(link);
  await expect(page.getByText('Investigating', { exact: false })).toBeVisible();
  await post('operations', { team_id: team.id, kind: 'page', action: 'disable', id: pageInfo.id });
  expect((await page.request.get(link)).status()).toBe(404);
  const src = await post('integrations', { name: 'cart-' + id, team_id: team.id });
  const admin = await adminApi();
  const event = await admin.post('/integrations/v1/webhook/' + src.key, {
    data: { title: 'alert-' + id, labels: { alertname: id, project: id } },
  });
  expect(event.status()).toBe(202);
  await admin.dispose();
  // The grouping window must not depend on the operator's workstation clock.
  await page.clock.setFixedTime(new Date(Date.now() - 60_000));
  await page.goto('/alerts');
  await field(page, 'Value (empty for all)').fill(id);
  await page.getByRole('button', { name: 'Group by label' }).click();
  await expect(page.getByRole('button', { name: id + ' · 1' })).toBeVisible();
});

test('status: email sign-in, component delivery and access revocation', async ({ page }) => {
  const { createServer } = await import('node:net');
  const messages: string[] = [];
  const smtp = createServer((socket) => {
    socket.write('220 localhost\r\n');
    let pending = '';
    let body: string[] | null = null;
    socket.on('data', (data) => {
      pending += data.toString();
      const lines = pending.split('\r\n');
      pending = lines.pop()!;
      for (const line of lines) {
        if (body && line !== '.') {
          body.push(line);
          continue;
        }
        if (body) {
          messages.push(body.join('\n').replace(/=\n/g, ''));
          body = null;
        }
        if (line === 'DATA') {
          body = [];
          socket.write('354 go\r\n');
        } else if (line === 'QUIT') socket.end('221 bye\r\n');
        else socket.write('250 localhost\r\n');
      }
    });
  });
  await new Promise<void>((resolve) => smtp.listen(18251, '127.0.0.1', resolve));
  try {
    await signIn(page);
    const post = async (path: string, data: object) => {
      const response = await page.request.post('/api/v1/' + path, { data });
      expect(response.ok(), await response.text()).toBeTruthy();
      return response.json();
    };
    const team = await post('teams', { name: 'status-' + uniqueSuffix() });
    const ee = (await (await page.request.get('/api/v1/capabilities')).json()).edition === 'enterprise';
    const email = 'reader@example.org';
    const base = { team_id: team.id, kind: 'page' };
    const info = await post('operations', {
      ...base,
      action: 'create',
      title: 'Private service',
      ...(ee ? { readers: [email] } : {}),
    });
    const link = '/api/status/' + info.id;
    await page.goto(link);
    if (ee) await expect(page.getByText('Private service')).toHaveCount(0);
    expect((await page.request.get(link + '?rss=1')).status()).toBe(ee ? 401 : 200);
    await page.locator('[name=email]').fill(email);
    await page.getByText('Получить код').click();
    await expect.poll(() => messages.length).toBe(1);
    const code = messages[0].match(/code \(10 min\): ([a-f0-9]{16})/)![1];
    await page.locator('[name=email]').fill(email);
    await page.locator('[name=code]').fill(code);
    await page.getByText('Войти').click();
    await expect(page.getByRole('heading', { name: 'Private service' })).toBeVisible();
    await page.locator('[name=component]').fill('cart');
    await page.getByRole('button', { name: 'Подписаться' }).click();
    await expect(page.getByText(/Подписка активна/)).toBeVisible();
    await post('operations', {
      ...base,
      kind: 'post',
      action: 'create',
      page: info.id,
      component: 'cart',
      state: 'degraded',
      message: 'Delivery check',
    });
    await expect.poll(() => messages.length).toBe(2);
    expect(messages[1]).toContain('Delivery check');
    const feed = await page.request.get(link + '?rss=1');
    expect(feed.status()).toBe(200);
    expect(await feed.text()).not.toContain(email);
    if (ee) {
      await post('operations', { ...base, action: 'access', id: info.id, readers: [] });
      expect((await page.request.get(link + '?rss=1')).status()).toBe(401);
    } else {
      await page.getByText('Отписаться').click();
      await expect(page.getByText('Нет активной подписки')).toBeVisible();
    }
  } finally {
    smtp.close();
  }
});

test('operations: runbook builder previews reordered steps without enabling them', async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem('nxs-anomaly.locale', 'en-US'));
  await signIn(page);
  const ee = (await (await page.request.get('/api/v1/capabilities')).json()).edition === 'enterprise';
  const team = await (
    await page.request.post('/api/v1/teams', { data: { name: 'preview-' + uniqueSuffix() } })
  ).json();
  await page.goto('/operations?team_id=' + team.id);
  await page.getByRole('combobox', { name: 'Section', exact: true }).click();
  const option = page.getByRole('option', { name: 'Runbooks' });
  if (!ee) {
    await expect(option).toHaveCount(0);
    return;
  }
  await option.click();
  await field(page, 'Runbook name').fill('Recovery');
  await field(page, 'Title contains').fill('cart');
  await field(page, 'Text').fill('Check {{title}}');
  await page.getByRole('button', { name: 'Add step' }).click();
  await field(page, 'Text').last().fill('Scope {{service}}');
  await page.getByRole('button', { name: '↑' }).last().click();
  await field(page, 'Sample title').fill('Cart unavailable');
  await field(page, 'Sample service').fill('web');
  await page.getByRole('button', { name: 'Preview runbook' }).click();
  await expect(page.getByText('1. task · Scope web', { exact: false })).toBeVisible();
  await expect(page.getByText('2. task · Check Cart unavailable', { exact: false })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Copy to builder' })).toHaveCount(0);
  await page.getByRole('button', { name: 'Enable runbook' }).click();
  await expect(page.getByRole('button', { name: 'Copy to builder' })).toBeVisible();
  await page.getByRole('button', { name: 'Disable', exact: true }).click();
  await expect(page.getByRole('button', { name: 'Copy to builder' })).toHaveCount(0);
});

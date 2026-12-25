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
  await page.goto('/alerts');
  await field(page, 'Value (empty for all)').fill(id);
  await page.getByRole('button', { name: 'Group by label' }).click();
  await expect(page.getByRole('button', { name: id + ' · 1' })).toBeVisible();
});

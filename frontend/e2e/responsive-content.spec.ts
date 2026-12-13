import { expect, test } from '@playwright/test';

test('long incident identifiers stay readable and counters align on narrow screens', async ({ page }) => {
  const name = 'monitoring_production_kubernetes_node_exporter_'.repeat(3);
  const group = { id: 'group', title: name, labels: { job: name }, status: 'open', severity: 'critical',
    logs: [{ type: 'custom', message: name }] };
  const empty = { items: [], total: 0 };
  const fixtures: Record<string, unknown> = {
    'auth/me': { id: 'me', role: 'admin', kind: 'user', team_ids: [],
      permissions: { read: true, edit: true, respond: true, admin: true } },
    overview: {
      open: { items: [group], total: 1 }, failed: { items: [], total: 14532 },
      retrying: empty, acknowledged: empty, on_call: empty,
      integrations: { items: [{ id: 'i', name, type: 'webhook' }], total: 1 },
    },
    'alert-groups/group': group,
  };
  await page.addInitScript(() => localStorage.setItem('nxs-anomaly.locale', 'ru-RU'));
  await page.route('**/api/v1/**', (route) => {
    const key = new URL(route.request().url()).pathname.slice('/api/v1/'.length);
    return route.fulfill({ json: fixtures[key] ?? empty });
  });
  await page.route('**/health', (route) => route.fulfill({ json: { status: 'ok' } }));
  await page.setViewportSize({ width: 360, height: 900 });
  await page.goto('/');
  const link = page.locator('a[href="/alert-groups/group"]');
  await expect(link).toBeVisible();
  await page.evaluate(() => document.fonts.ready);
  await expect(page.locator('.nxs-stat-value').last()).toHaveText('14532');
  const tops = await page.locator('.nxs-stat-value').evaluateAll(nodes => nodes.map(n => n.getBoundingClientRect().top));
  expect(tops[0]).toBe(tops[1]);
  expect(tops[2]).toBe(tops[3]);
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(360);
  expect(await page.locator('tbody tr').first().evaluate(row => row.getBoundingClientRect().right)).toBeLessThanOrEqual(360);
  await link.click();
  await expect(page.locator('.mantine-Timeline-itemTitle')).toHaveText(name);
  for (const width of [360, 820, 1440]) {
    await page.setViewportSize({ width, height: 900 });
    await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
    await expect.poll(() => page.locator('.nxs-labels .mantine-Badge-label').first()
      .evaluate(el => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(1);
  }
});

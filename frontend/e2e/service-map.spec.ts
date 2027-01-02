import { test, expect } from '@playwright/test';
import { adminApi, signIn, uniqueSuffix } from './helpers';

test('service map links two cases without changing either alert', async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem('nxs-anomaly.locale', 'en-US'));
  await signIn(page);
  const api = await adminApi();
  const post = async (path: string, data: object) => {
    const res = await page.request.post('/api/v1/' + path, { data });
    expect(res.ok(), await res.text()).toBeTruthy();
    return res.json();
  };
  const suffix = uniqueSuffix();
  const team = await post('teams', { name: 'Checkout ' + suffix });
  const groups = [];
  try {
    for (const [name, depends_on] of [
      ['PostgreSQL', []], ['Payments', ['PostgreSQL', 'Redis']], ['Storefront', ['Payments']],
    ] as const) {
      const source = await post('integrations', { name: name + suffix, team_id: team.id,
        technical_service: { name, depends_on, criticality: 'P1' } });
      if (name === 'Storefront') continue;
      const alert = await api.post('/integrations/v1/webhook/' + source.key, {
        data: { title: name, labels: { alertname: name, environment: 'prod', project: 'shop' } },
      });
      const { group } = await alert.json();
      groups.push(group.id);
      await post('incidents', { action: 'create', team_id: team.id, title: name + ' unavailable',
        group_id: group.id, episode_id: group.episode_id });
    }
  } finally {
    await api.dispose();
  }
  await page.goto('/service-map?team_id=' + team.id);
  const graph = page.getByRole('region', { name: 'Service dependency map' });
  await graph.getByRole('button', { name: /^Payments/ }).click();
  await expect(page.getByText('Direct dependency', { exact: true }).first()).toBeVisible();
  const act = (name: string) => page.getByRole('button', { name, exact: true });
  await expect(page.getByRole('heading', { name: 'Payments', exact: true })).toBeVisible();
  await graph.getByRole('button', { name: 'Zoom in' }).click();
  await graph.getByRole('button', { name: 'Fit map' }).click();
  await act('Link incidents').click();
  await expect(act('Unlink')).toBeVisible();
  await page.reload();
  await act('Unlink').click();
  await page.getByLabel('Reason for rejecting or undoing').fill('Different fault domains');
  await act('Unlink').click();
  await expect(act('Link incidents')).toBeVisible();
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(graph).toBeVisible();
  await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
  for (const id of groups) {
    const signal = await page.request.get('/api/v1/alert-groups/' + id);
    expect((await signal.json()).status).toBe('open');
  }
});

test('a two-column service map fits a phone without panning', async ({ page }) => {
  await signIn(page);
  const suffix = uniqueSuffix();
  const response = await page.request.post('/api/v1/teams', { data: { name: 'Map-' + suffix } });
  expect(response.ok()).toBeTruthy();
  const team = await response.json();
  for (const name of ['api', 'db', 'staging']) {
    const source = await page.request.post('/api/v1/integrations', {
      data: {
        name: name + '-' + suffix, team_id: team.id,
        technical_service: { name, criticality: 'P1', depends_on: name === 'db' ? [] : ['db'] },
      },
    });
    expect(source.ok(), await source.text()).toBeTruthy();
  }
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/service-map?team_id=' + team.id);
  const map = page.locator('.nxs-map-view');
  await expect(map.locator('.nxs-map-node')).toHaveCount(3);
  await expect.poll(() => map.evaluate(el => el.scrollWidth - el.clientWidth)).toBe(0);
});

test('a configured service links to its active alert group without an incident', async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem('nxs-anomaly.locale', 'en-US'));
  await signIn(page);
  const suffix = uniqueSuffix();
  const team = await (await page.request.post('/api/v1/teams', { data: { name: 'Team-' + suffix } })).json();
  const source = await (await page.request.post('/api/v1/integrations', { data: {
    name: 'Pool-' + suffix, team_id: team.id, technical_service: { name: 'Pool', criticality: 'P2' },
  } })).json();
  const api = await adminApi();
  try {
    const response = await api.post('/integrations/v1/webhook/' + source.key, { data: {
      title: 'Probe failed', severity: 'critical', labels: { alertname: 'ProbeFailed', cluster: 'prod', job: 'http' },
    } });
    expect(response.ok(), await response.text()).toBeTruthy();
    const { group } = await response.json();
    await page.goto('/service-map?team_id=' + team.id);
    await page.getByRole('button', { name: /^Pool.*Groups · 1 · critical/ }).click();
    await expect(page.getByText('prod · 1')).toBeVisible();
    await page.getByRole('link', { name: 'ProbeFailed' }).click();
    await expect(page).toHaveURL('/alert-groups/' + group.id);
  } finally {
    await api.dispose();
  }
});

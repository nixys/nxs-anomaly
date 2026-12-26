import { expect, test } from '@playwright/test';
import { ADMIN_PASSWORD, ADMIN_USER, adminApi, uniqueSuffix } from './helpers';

test('admin links existing schedules in a single timed step', async ({ page }) => {
  const api = await adminApi();
  const suffix = uniqueSuffix();
  const create = async (path: string, data: object) => {
    const response = await api.post('/api/v1/' + path, { data });
    expect(response.ok(), await response.text()).toBeTruthy();
    return response.json();
  };
  const username = 'editor-' + suffix;
  const password = 'team-route-' + suffix;
  const editor = await create('users', { username, name: username, role: 'editor' });
  expect((await api.put('/api/v1/users/' + editor.id + '/password', { data: { password } })).ok()).toBeTruthy();
  const makeSchedule = async (name: string) => {
    const team = await create('teams', { name: name + suffix, member_ids: [editor.id] });
    return create('schedules', { name: name + suffix, team_id: team.id });
  };
  const x = await makeSchedule('TeamX');
  const s = await makeSchedule('TeamS');
  const chain = await create('escalation-chains', {
    name: 'Timed-' + suffix, steps: [{ kind: 'NOTIFY_SCHEDULE', schedule_id: x.id, allow_uncovered: true }],
  });
  const login = await page.request.post('/api/v1/auth/login', {
    data: { login: ADMIN_USER, password: ADMIN_PASSWORD },
  });
  expect(login.ok()).toBeTruthy();
  await page.addInitScript(() => localStorage.setItem('nxs-anomaly.locale', 'en-US'));
  await page.goto('/escalation-chains');
  await page.getByRole('textbox', { name: 'Search by name' }).fill(chain.name);
  const card = page.locator('.mantine-Paper-root').filter({ hasText: chain.name }).last();
  await card.getByRole('button', { name: 'Edit steps' }).click();
  const dialog = page.getByRole('dialog');
  await dialog.getByLabel('Select schedule by time').click();
  const save = dialog.getByRole('button', { name: 'Save chain' });
  await expect(save).toBeDisabled();
  await dialog.getByLabel('Timezone', { exact: true }).fill('Asia/Novosibirsk');
  await dialog.getByRole('combobox', { name: 'All other times' }).fill(s.name);
  await page.getByRole('option', { name: s.name }).click();
  await save.click();
  await expect(dialog).toBeHidden();
  await expect(card).toContainText('09:00–18:00 Asia/Novosibirsk');
  await expect(card).toContainText(s.name);
  const stored = await (await api.get('/api/v1/escalation-chains/' + chain.id)).json();
  expect(stored.steps).toMatchObject([{
    kind: 'NOTIFY_SCHEDULE', schedule_id: x.id,
    time_window: { days: ['mon','tue','wed','thu','fri'], start: '09:00', end: '18:00',
      timezone: 'Asia/Novosibirsk', outside_schedule_id: s.id },
  }]);
  // Membership in both teams grants visibility but cannot authorize a cross-team rule.
  const loginEditor = await page.request.post('/api/v1/auth/login', { data: { login: username, password } });
  expect(loginEditor.ok()).toBeTruthy();
  const change = await page.request.put('/api/v1/escalation-chains/' + chain.id, { data: { steps: stored.steps } });
  expect(change.status()).toBe(403);
  expect((await api.delete('/api/v1/schedules/' + s.id)).status()).toBe(409);
  await api.dispose();
});

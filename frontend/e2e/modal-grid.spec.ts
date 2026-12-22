import { expect, test } from '@playwright/test';
import { ADMIN_USER, ADMIN_PASSWORD } from './helpers';

test('modal titles, controls and form columns share the same grid', async ({ page }) => {
  const login = await page.request.post('/api/v1/auth/login', {
    data: { login: ADMIN_USER, password: ADMIN_PASSWORD },
  });
  expect(login.ok()).toBeTruthy();
  await page.addInitScript(() => localStorage.setItem('nxs-anomaly.locale', 'en-US'));
  for (const [path, name] of [
    ['/alerts', 'Shift handover'],
    ['/alerts', 'Shift report'],
    ['/teams', 'Add team'],
    ['/users', 'Add user'],
    ['/integrations', 'Add integration'],
    ['/escalation-chains', 'Add chain'],
  ]) {
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto(path);
    await page.getByRole('button', { name, exact: true }).click();
    const dialog = page.getByRole('dialog');
    await expect(dialog).toBeVisible();
    await page.evaluate(() => document.fonts.ready);
    for (const width of [1280, 390]) {
      await page.setViewportSize({ width, height: 900 });
      const inset = width === 390 ? 16 : 24;
      await expect.poll(() => dialog.evaluate((el) => {
        const rect = (selector: string) => el.querySelector(selector)!.getBoundingClientRect();
        const body = el.querySelector('.mantine-Modal-body')!;
        return [
          Math.round(rect('.mantine-Modal-title').left - el.getBoundingClientRect().left),
          Math.round(el.getBoundingClientRect().right - rect('.mantine-Modal-close').right),
          parseFloat(getComputedStyle(body).paddingLeft),
          parseFloat(getComputedStyle(body).paddingRight),
          body.scrollWidth - body.clientWidth,
        ];
      }), { message: name + ' at ' + width }).toEqual([inset, inset, inset, inset, 0]);
      if (name === 'Shift handover') {
        await expect.poll(() => dialog.locator('input[type=datetime-local]').evaluateAll((fields) =>
          new Set(fields.map((el) => el.getBoundingClientRect().top)).size,
        )).toBe(width === 390 ? 2 : 1);
      }
    }
  }
});
